package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/mail"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const loginTTL = 12 * time.Hour

type account struct {
	ID, FirstName, LastName, Email string
	Admin, Disabled                bool
	Salt, PasswordHash             []byte
	Version                        int
	Preferences                    preferences
}

type accountView struct {
	ID          string      `json:"id"`
	FirstName   string      `json:"first_name"`
	LastName    string      `json:"last_name"`
	Email       string      `json:"email"`
	Admin       bool        `json:"admin"`
	Disabled    bool        `json:"disabled"`
	MaxHours    int64       `json:"max_hours"`
	Preferences preferences `json:"preferences"`
}

type accountInput struct {
	FirstName       string `json:"first_name"`
	LastName        string `json:"last_name"`
	Email           string `json:"email"`
	Password        string `json:"password"`
	CurrentPassword string `json:"current_password"`
}

type loginSession struct {
	deviceID, client string
	userID           string
	expires          time.Time
}

type loginAttempts struct {
	count int
	until time.Time
}

func (u account) view() accountView {
	return accountView{u.ID, u.FirstName, u.LastName, u.Email, u.Admin, u.Disabled, maxHours(u.Admin), u.Preferences}
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func (input *accountInput) validate() error {
	input.Email = normalizeEmail(input.Email)
	input.FirstName = strings.TrimSpace(input.FirstName)
	input.LastName = strings.TrimSpace(input.LastName)
	address, err := mail.ParseAddress(input.Email)
	if err != nil || len(input.Email) > 254 || address.Address != input.Email {
		return errors.New("Saisis une adresse e-mail valide.")
	}
	if utf8.RuneCountInString(input.FirstName) > 80 || utf8.RuneCountInString(input.LastName) > 80 {
		return errors.New("Le nom et le prénom sont limités à 80 caractères chacun.")
	}
	return nil
}

func hashPassword(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, 600_000, 32)
}

func (u *account) setPassword(password string) error {
	if utf8.RuneCountInString(password) < 12 || len(password) > 256 {
		return errors.New("Choisis un mot de passe de 12 caractères minimum et de 256 octets maximum.")
	}
	u.Salt = make([]byte, 16)
	if _, err := rand.Read(u.Salt); err != nil {
		return err
	}
	var err error
	u.PasswordHash, err = hashPassword(password, u.Salt)
	return err
}

func (u account) matchesPassword(password string) bool {
	if len(password) > 256 {
		return false
	}
	salt := u.Salt
	if len(salt) == 0 {
		// Use equivalent work for an unrecognized email.
		salt = make([]byte, 16)
	}
	digest, err := hashPassword(password, salt)
	return err == nil && subtle.ConstantTimeCompare(digest, u.PasswordHash) == 1
}

func newAccount(input accountInput, admin bool) (account, error) {
	if err := input.validate(); err != nil {
		return account{}, err
	}
	u := account{ID: random(), FirstName: input.FirstName, LastName: input.LastName, Email: input.Email, Admin: admin}
	if err := u.setPassword(input.Password); err != nil {
		return account{}, err
	}
	return u, nil
}

func (a *dashboard) byEmail(email string) account {
	for _, u := range a.db.Users {
		if u.Email == email {
			return u
		}
	}
	return account{}
}

func (a *dashboard) cookieName() string {
	if a.local {
		return "cloudvpn_session"
	}
	return "__Host-cloudvpn"
}

func loginKey(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func (a *dashboard) issueLogin(userID string) string {
	value := random() + random()
	a.login[loginKey(value)] = loginSession{userID: userID, expires: time.Now().Add(loginTTL)}
	return value
}

func (a *dashboard) recordAccount(action, subject, actor string) {
	a.db.History = append(a.db.History, auditEvent{At: time.Now(), Action: action, Owner: subject, Actor: actor})
}

func (a *dashboard) cookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: a.cookieName(), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: !a.local, SameSite: http.SameSiteStrictMode,
	})
}

func (a *dashboard) signedIn(r *http.Request) (account, bool) {
	cookie, err := r.Cookie(a.cookieName())
	if err != nil {
		return account{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	login := a.login[loginKey(cookie.Value)]
	if !login.expires.After(time.Now()) {
		return account{}, false
	}
	u, ok := a.db.Users[login.userID]
	return u, ok && !u.Disabled
}

func (a *dashboard) sourceIP(r *http.Request) string {
	if a.trustFly {
		if ip := net.ParseIP(r.Header.Get("Fly-Client-IP")); ip != nil {
			return ip.String()
		}
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	return ip
}

func (a *dashboard) claimHashWorker(w http.ResponseWriter) bool {
	select {
	case a.hashWorkers <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "2")
		http.Error(w, "Réessaie dans quelques secondes.", http.StatusTooManyRequests)
		return false
	}
}

func (a *dashboard) signIn(w http.ResponseWriter, r *http.Request) {
	var input accountInput
	if !decodeBody(w, r, &input) {
		return
	}
	email := normalizeEmail(input.Email)
	if !a.claimHashWorker(w) {
		return
	}
	defer func() { <-a.hashWorkers }()
	now := time.Now()
	source := a.sourceIP(r)
	a.mu.Lock()
	attempt := a.attempts[source]
	if now.After(attempt.until) {
		attempt = loginAttempts{until: now.Add(10 * time.Minute)}
	}
	if attempt.count >= 20 {
		a.mu.Unlock()
		w.Header().Set("Retry-After", "600")
		http.Error(w, "Trop de tentatives. Réessaie dans quelques minutes.", http.StatusTooManyRequests)
		return
	}
	attempt.count++
	a.attempts[source] = attempt
	user := a.byEmail(email)
	a.mu.Unlock()

	if !user.matchesPassword(input.Password) {
		http.Error(w, "E-mail ou mot de passe incorrect.", http.StatusUnauthorized)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	current, exists := a.db.Users[user.ID]
	if !exists || current.Version != user.Version {
		http.Error(w, "Réessaie avec tes identifiants à jour.", http.StatusConflict)
		return
	}
	if current.Disabled {
		http.Error(w, "Ce compte est désactivé.", http.StatusForbidden)
		return
	}
	previous := maps.Clone(a.login)
	if cookie, err := r.Cookie(a.cookieName()); err == nil {
		a.removeLogin(loginKey(cookie.Value))
	}
	if cookie, err := r.Cookie(a.refreshCookieName()); err == nil {
		a.removeLogin(loginKey(accessFromRefresh(cookie.Value)))
	}
	token, refresh := a.newCredentials(r, user.ID)
	a.recordAccount("login", current.Email, current.Email)
	if err := a.save(); err != nil {
		a.login = previous
		a.undoEvent()
		a.serverError(w, err)
		return
	}
	delete(a.attempts, source)
	a.sendCredentials(w, token, refresh)
	reply(w, current.view())
}

func (a *dashboard) signOut(w http.ResponseWriter, r *http.Request, user account) {
	if cookie, err := r.Cookie(a.cookieName()); err == nil {
		a.mu.Lock()
		defer a.mu.Unlock()
		key := loginKey(cookie.Value)
		if _, ok := a.login[key]; ok {
			previous := maps.Clone(a.login)
			a.removeLogin(key)
			a.recordAccount("logout", user.Email, user.Email)
			if err := a.save(); err != nil {
				a.login = previous
				a.undoEvent()
				a.serverError(w, err)
				return
			}
		}
	}
	a.cookie(w, "", -1)
	a.refreshCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (a *dashboard) updateAccount(w http.ResponseWriter, r *http.Request, current account) {
	var input accountInput
	if !decodeBody(w, r, &input) {
		return
	}
	if err := input.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	updated := current
	updated.FirstName, updated.LastName, updated.Email = input.FirstName, input.LastName, input.Email
	updated.Version++
	changeCredentials := input.Password != "" || input.Email != current.Email
	if changeCredentials {
		if !a.claimHashWorker(w) {
			return
		}
		defer func() { <-a.hashWorkers }()
		if !current.matchesPassword(input.CurrentPassword) {
			http.Error(w, "Mot de passe actuel incorrect.", http.StatusForbidden)
			return
		}
		if input.Password != "" {
			if err := updated.setPassword(input.Password); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	saved, exists := a.db.Users[current.ID]
	if !exists || saved.Disabled || saved.Version != current.Version {
		http.Error(w, "Le profil a changé. Actualise la page.", http.StatusConflict)
		return
	}
	if other := a.byEmail(input.Email); other.ID != "" && other.ID != current.ID {
		http.Error(w, "Cette adresse est déjà utilisée.", http.StatusConflict)
		return
	}
	updated.Preferences = saved.Preferences
	a.db.Users[current.ID] = updated
	var previous map[string]loginSession
	var token, refresh string
	if changeCredentials {
		previous = maps.Clone(a.login)
		a.revokeLogins(current.ID)
		token, refresh = a.newCredentials(r, current.ID)
	}
	a.recordAccount("account-updated", updated.Email, current.Email)
	if err := a.save(); err != nil {
		a.db.Users[current.ID] = saved
		if changeCredentials {
			a.login = previous
		}
		a.undoEvent()
		a.serverError(w, err)
		return
	}
	if changeCredentials {
		a.sendCredentials(w, token, refresh)
	}
	reply(w, updated.view())
}

func (a *dashboard) listAccounts(w http.ResponseWriter, r *http.Request, _ account) {
	query := r.URL.Query()
	search, status, role := query.Get("q"), query.Get("status"), query.Get("role")
	a.mu.Lock()
	users := make([]accountView, 0, len(a.db.Users))
	for _, user := range a.db.Users {
		if (status == "active" && user.Disabled) || (status == "disabled" && !user.Disabled) {
			continue
		}
		if (role == "admin" && !user.Admin) || (role == "user" && user.Admin) {
			continue
		}
		if !matchesSearch(search, user.FirstName+" "+user.LastName, user.Email) {
			continue
		}
		users = append(users, user.view())
	}
	a.mu.Unlock()
	sort.Slice(users, func(i, j int) bool { return users[i].Email < users[j].Email })
	page, users := paginate(query, users)
	reply(w, struct {
		pageInfo
		Users []accountView `json:"users"`
	}{page, users})
}

func (a *dashboard) addAccount(w http.ResponseWriter, r *http.Request, admin account) {
	var input accountInput
	if !decodeBody(w, r, &input) || !a.claimHashWorker(w) {
		return
	}
	defer func() { <-a.hashWorkers }()
	user, err := newAccount(input, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.byEmail(user.Email).ID != "" {
		http.Error(w, "Cette adresse est déjà utilisée.", http.StatusConflict)
		return
	}
	a.db.Users[user.ID] = user
	a.recordAccount("account-created", user.Email, admin.Email)
	if err := a.save(); err != nil {
		delete(a.db.Users, user.ID)
		a.undoEvent()
		a.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	reply(w, user.view())
}

func (a *dashboard) revokeLogins(userID string) {
	for key, token := range a.login {
		if token.userID == userID {
			delete(a.login, key)
		}
	}
}

func (a *dashboard) managedAccount(w http.ResponseWriter, r *http.Request, admin account) (account, bool) {
	target, exists := a.db.Users[r.PathValue("id")]
	if !exists {
		http.NotFound(w, r)
		return account{}, false
	}
	if target.ID == admin.ID || target.Admin {
		http.Error(w, "Le compte administrateur est protégé.", http.StatusForbidden)
		return account{}, false
	}
	return target, true
}

func (a *dashboard) changeAccountStatus(w http.ResponseWriter, r *http.Request, admin account) {
	var input struct {
		Disabled *bool `json:"disabled"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if input.Disabled == nil {
		http.Error(w, "Indique le statut du compte.", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	target, ok := a.managedAccount(w, r, admin)
	if !ok {
		return
	}
	if target.Disabled != *input.Disabled {
		updated := target
		updated.Disabled = *input.Disabled
		updated.Version++
		previous := maps.Clone(a.login)
		var revoked map[string]Session
		if updated.Disabled {
			a.revokeLogins(target.ID)
			revoked = a.revokeSharedPeers(target.ID)
		}
		action := "account-enabled"
		if updated.Disabled {
			action = "account-disabled"
		}
		a.db.Users[target.ID] = updated
		a.recordAccount(action, target.Email, admin.Email)
		if err := a.save(); err != nil {
			a.db.Users[target.ID] = target
			maps.Copy(a.db.Sessions, revoked)
			a.login = previous
			a.undoEvent()
			a.serverError(w, err)
			return
		}
		target = updated
	}
	reply(w, target.view())
}

func (a *dashboard) deleteAccount(w http.ResponseWriter, r *http.Request, admin account) {
	a.mu.Lock()
	defer a.mu.Unlock()
	user, ok := a.managedAccount(w, r, admin)
	if !ok {
		return
	}
	for _, s := range a.db.Sessions {
		if s.OwnerID == user.ID {
			http.Error(w, "Nettoie d’abord les sessions VPS de ce compte.", http.StatusConflict)
			return
		}
	}
	previous := maps.Clone(a.login)
	a.revokeLogins(user.ID)
	revoked := a.revokeSharedPeers(user.ID)
	usage := a.db.Usage[user.ID]
	delete(a.db.Usage, user.ID)
	delete(a.db.Users, user.ID)
	a.recordAccount("account-deleted", user.Email, admin.Email)
	if err := a.save(); err != nil {
		a.db.Users[user.ID] = user
		if usage != nil {
			a.db.Usage[user.ID] = usage
		}
		maps.Copy(a.db.Sessions, revoked)
		a.login = previous
		a.undoEvent()
		a.serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
