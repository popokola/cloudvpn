package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxUserHours  = 4
	maxVPSHours   = 32 * 24
	billingMargin = time.Minute
)

type sessionView struct {
	Name        string         `json:"name"`
	Destination string         `json:"destination"`
	Provider    string         `json:"provider"`
	Status      string         `json:"status"`
	Error       string         `json:"error,omitempty"`
	IP          string         `json:"ip,omitempty"`
	Created     time.Time      `json:"created_at,omitzero"`
	Expires     time.Time      `json:"expires"`
	Owner       string         `json:"owner,omitempty"`
	Profile     string         `json:"profile,omitempty"`
	Busy        bool           `json:"busy"`
	PingMS      float64        `json:"ping_ms,omitempty"`
	Shared      *sharedVPNView `json:"shared,omitempty"`
	Port        int            `json:"port,omitempty"`
	Attached    bool           `json:"attached,omitempty"`
}

func validSessionName(name string) bool {
	suffix, ok := strings.CutPrefix(name, "cvpn-")
	if !ok || suffix == "" {
		return false
	}
	for _, r := range suffix {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return len(name) <= 63
}

func destination(s Session) string {
	if s.DestinationName != "" {
		return s.DestinationName
	}
	if s.Provider == "linode" {
		switch s.Region {
		case "fr-par":
			return "Paris"
		case "gb-lon":
			return "Londres"
		case "us-iad":
			return "Washington DC"
		}
	}
	for _, l := range locations {
		if l.Provider == s.Provider && l.Region == s.Region {
			return l.Name
		}
	}
	if s.Provider == "vultr" && s.Region == "par" {
		return "Paris"
	}
	return s.Region
}

func profileName(s Session) string {
	name := strings.ToLower(destination(s))
	name = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, name)
	if s.shared() {
		name += "-" + strings.TrimPrefix(s.Name, "cvpn-")
	}
	return "cloudvpn-" + strings.Trim(name, "-") + ".conf"
}

func canUseProfile(s Session, u account) bool {
	return s.OwnerID == u.ID && !s.Auto && s.Status == "profile-ready" && s.IP != "" && s.effectiveExpiry().After(time.Now())
}

func (a *dashboard) listSessions(w http.ResponseWriter, r *http.Request, u account) {
	a.mu.Lock()
	result := make([]sessionView, 0)
	includeShared := r.URL.Query().Get("shared") == "1"
	for name, session := range a.db.Sessions {
		if session.shared() && !includeShared {
			continue
		}
		if session.OwnerID != u.ID && !u.Admin && !session.shared() {
			continue
		}
		job := a.jobs[name]
		view := sessionView{
			Name: name, Destination: destination(session), Provider: session.Provider,
			Status: session.Status, Error: session.Error, IP: session.IP, Created: session.Created, Expires: session.effectiveExpiry(),
			Busy: job != "", PingMS: session.PingMS,
			Attached: session.attached(), Port: session.Shared.AttachedPort,
		}
		if job == "delete" {
			view.Status = "deleting"
		}
		if u.Admin && !session.attached() {
			view.Owner = a.db.Users[session.OwnerID].Email
		}
		if session.shared() {
			view.Shared = a.sharedView(session, u)
			if !u.Admin && view.Shared.MySlot == 0 {
				if !view.Shared.Ready || view.Shared.Used >= view.Shared.Capacity {
					continue
				}
				view.IP = ""
			}
			if _, ready := a.sharedClientProfile(session, u); ready {
				view.Profile = profileName(session)
			}
		} else if canUseProfile(session, u) && job != "delete" {
			view.Profile = profileName(session)
		}
		result = append(result, view)
	}
	a.mu.Unlock()
	sort.Slice(result, func(i, j int) bool {
		if result[i].Expires.Equal(result[j].Expires) {
			return result[i].Name < result[j].Name
		}
		return result[i].Expires.Before(result[j].Expires)
	})
	reply(w, result)
}

func maxHours(admin bool) int64 {
	if admin {
		return maxVPSHours
	}
	return maxUserHours
}

func validHours(hours int64, admin bool) bool {
	return hours >= 1 && hours <= maxHours(admin)
}

func (s Session) effectiveExpiry() time.Time {
	if s.attached() {
		return s.Expires
	}
	if !s.Created.IsZero() {
		limit := s.Created.Add(maxVPSHours * time.Hour)
		if limit.Before(s.Expires) {
			return limit
		}
	}
	return s.Expires
}

func validateProvider(provider string) error {
	switch provider {
	case "vultr":
		_, err := strconv.Atoi(os.Getenv("VULTR_OS_ID"))
		if os.Getenv("VULTR_API_KEY") == "" || err != nil {
			return errors.New("Vultr n’est pas encore configuré par l’administrateur.")
		}
	case "linode":
		if os.Getenv("LINODE_TOKEN") == "" {
			return errors.New("Linode n’est pas encore configuré par l’administrateur.")
		}
	case "hetzner":
		if os.Getenv("HCLOUD_TOKEN") == "" {
			return errors.New("Hetzner n’est pas encore configuré par l’administrateur.")
		}
	}
	return nil
}

func (a *dashboard) startSession(w http.ResponseWriter, r *http.Request, u account) {
	var input struct {
		Location    string
		Hours       int64
		Auto        bool
		Shared      bool
		RateMbps    float64 `json:"rate_mbps"`
		PublicSlots int     `json:"public_slots"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if !validHours(input.Hours, u.Admin) {
		if !u.Admin {
			http.Error(w, "La durée d’un VPS doit être comprise entre 1 et 4 heures.", http.StatusBadRequest)
		} else {
			http.Error(w, "La durée d’un VPS doit être comprise entre 1 heure et 32 jours.", http.StatusBadRequest)
		}
		return
	}
	if input.Auto && (!a.local || runtime.GOOS != "linux" || !u.Admin) {
		http.Error(w, "Le mode automatique est réservé à l’administrateur sur Linux local.", http.StatusBadRequest)
		return
	}
	if input.PublicSlots < 0 || input.PublicSlots > publicCapacity {
		http.Error(w, "Un VPN public doit avoir entre 1 et 100 places.", http.StatusBadRequest)
		return
	}
	input.Shared = input.Shared || input.PublicSlots > 0
	if input.Shared {
		if !u.Admin || input.Auto {
			http.Error(w, "Un VPN partagé doit être créé par un administrateur en mode WireGuard.", http.StatusForbidden)
			return
		}
		if a.agentOrigin == "" {
			http.Error(w, "Les VPN partagés nécessitent une API publique en HTTPS.", http.StatusServiceUnavailable)
			return
		}
		if input.PublicSlots > 0 && !validPublicVPNSettings(input.PublicSlots, input.RateMbps) {
			http.Error(w, "Le débit d’un VPN public doit être compris entre 0,1 et 1 000 Mbit/s par client, au dixième près.", http.StatusBadRequest)
			return
		}
		if input.PublicSlots == 0 && (input.RateMbps < 0 || input.RateMbps > 100 || math.Trunc(input.RateMbps) != input.RateMbps) {
			http.Error(w, "Le débit par client doit être compris entre 1 et 100 Mbit/s.", http.StatusBadRequest)
			return
		}
	}
	var location Location
	for _, option := range locations {
		if option.ID == input.Location {
			location = option
			break
		}
	}
	if city, legacy := previousLinodeCities[input.Location]; legacy {
		input.Location = city
	}
	if strings.HasPrefix(input.Location, linodeCityPrefix) {
		if err := validateProvider("linode"); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		catalog, err := linodeCatalog.get()
		if err != nil {
			log.Print(err)
			http.Error(w, "Le catalogue Linode est temporairement indisponible.", http.StatusServiceUnavailable)
			return
		}
		for _, option := range catalog.locations {
			if option.ID == input.Location {
				location = option
				break
			}
		}
		if location.ID == "" {
			http.Error(w, "Cette destination Linode est actuellement indisponible pour le plan configuré.", http.StatusConflict)
			return
		}
	}
	if location.ID == "" {
		http.Error(w, "Destination inconnue.", http.StatusBadRequest)
		return
	}
	if err := validateProvider(location.Provider); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	var offer vultrOffer
	var policy vultrPolicy
	if location.Provider == "vultr" {
		a.mu.Lock()
		policy = a.vultrPolicyLocked()
		a.mu.Unlock()
		options, err := availableVultrOptions(location.Region, policy, fetchVultrCatalog)
		if err != nil {
			log.Print(err)
			http.Error(w, "Impossible de vérifier la disponibilité des plans Vultr. Réessaie dans un instant.", http.StatusServiceUnavailable)
			return
		}
		offer = options.selectOffer(input.Hours)
		if offer.Plan == "" {
			http.Error(w, fmt.Sprintf("Aucun plan Vultr compatible et tarifé n’est disponible à %s.", location.Name), http.StatusConflict)
			return
		}
		if !offer.withinBudget(input.Hours, options.BudgetCents) {
			http.Error(w, fmt.Sprintf("Toutes les offres Vultr compatibles à %s dépassent le plafond de %.2f $ US pour %d h.", location.Name, float64(options.BudgetCents)/100, input.Hours), http.StatusConflict)
			return
		}
	}
	clientPrivate, clientPublic, err := keys()
	if err != nil {
		a.serverError(w, err)
		return
	}
	serverPrivate, serverPublic, err := keys()
	if err != nil {
		a.serverError(w, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if location.Provider == "vultr" && policy != a.vultrPolicyLocked() {
		http.Error(w, "Les réglages Vultr ont changé. Actualise l’estimation avant de réessayer.", http.StatusConflict)
		return
	}
	if current, exists := a.db.Users[u.ID]; !exists || current.Disabled || (input.Shared && !current.Admin) {
		http.Error(w, "Connexion requise.", http.StatusUnauthorized)
		return
	}
	for _, session := range a.db.Sessions {
		if session.Status == "create-rejected" {
			continue
		}
		if !u.Admin && session.OwnerID == u.ID {
			http.Error(w, "Ton compte est limité à un VPS à la fois.", http.StatusConflict)
			return
		}
		if input.Auto && session.Auto {
			http.Error(w, "Une session utilise déjà le tunnel Linux local.", http.StatusConflict)
			return
		}
	}
	now := time.Now()
	s := Session{
		Name: "cvpn-" + random()[:12], Provider: location.Provider, Region: location.Region, OwnerID: u.ID,
		Status: "creating", Created: now, Expires: now.Add(time.Duration(input.Hours)*time.Hour - billingMargin),
		ClientPrivate: clientPrivate, ClientPublic: clientPublic, ServerPublic: serverPublic, Auto: input.Auto,
	}
	if s.Provider == "linode" {
		s.DestinationName = location.Name
	}
	var userData string
	if input.Shared {
		if input.RateMbps == 0 {
			input.RateMbps = float64(a.db.Users[u.ID].Preferences.SharedRateMbps)
			if input.RateMbps == 0 {
				input.RateMbps = defaultPeerMbps
			}
		}
		token := random() + random()
		s.Shared = sharedVPN{TokenHash: loginKey(token), RateMbps: input.RateMbps, PublicSlots: input.PublicSlots}
		s.ClientPrivate, s.ClientPublic = "", ""
		userData = sharedBootstrap(serverPrivate, a.agentOrigin, s.Name, token, input.RateMbps, input.PublicSlots)
	} else {
		userData = script(serverPrivate, s.ClientPublic)
	}
	a.db.Sessions[s.Name] = s
	a.record(s, "create-requested", u.Email)
	if s.Provider == "linode" {
		event := &a.db.History[len(a.db.History)-1]
		event.HourlyUSD, event.MonthlyUSD = location.HourlyUSD, location.MonthlyUSD
	}
	if err := a.save(); err != nil {
		delete(a.db.Sessions, s.Name)
		a.undoEvent()
		a.serverError(w, err)
		return
	}
	a.jobs[s.Name] = "create"
	go a.provision(s, userData, offer.Plan)
	w.WriteHeader(http.StatusAccepted)
}

func (a *dashboard) record(s Session, action, actor string) {
	a.db.History = append(a.db.History, auditEvent{
		At: time.Now(), Action: action, Name: s.Name, Destination: destination(s),
		Provider: s.Provider, Owner: a.db.Users[s.OwnerID].Email, Actor: actor,
	})
}

func (a *dashboard) undoEvent() {
	a.db.History = a.db.History[:len(a.db.History)-1]
}

func (a *dashboard) finishJob(name string) {
	a.mu.Lock()
	delete(a.jobs, name)
	a.mu.Unlock()
}

func (a *dashboard) setSession(s Session, status string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s.Status, s.Error = status, ""
	if err != nil {
		s.Error = err.Error()
	}
	if previous := a.db.Sessions[s.Name]; previous.Status != status {
		if status == "cleanup-error" {
			a.record(s, "delete-error", s.DeleteBy)
		} else if status == "error" {
			a.record(s, "provision-error", "")
		}
	}
	a.db.Sessions[s.Name] = s
	if err := a.save(); err != nil {
		log.Print(err)
	}
}

func (a *dashboard) provision(s Session, userData, plan string) {
	defer a.finishJob(s.Name)
	id, err := create(&s, userData, plan)
	if id != "" && id != "0" {
		s.ID = id
		a.mu.Lock()
		a.db.Sessions[s.Name] = s
		a.record(s, "created", a.db.Users[s.OwnerID].Email)
		saveErr := a.save()
		a.mu.Unlock()
		if saveErr != nil {
			log.Print(saveErr)
		}
	}
	if err != nil && isRejection(err) && s.ID == "" {
		a.mu.Lock()
		s.Status, s.Error = "create-rejected", err.Error()
		a.db.Sessions[s.Name] = s
		a.record(s, "create-rejected", a.db.Users[s.OwnerID].Email)
		if saveErr := a.save(); saveErr != nil {
			log.Print(saveErr)
		}
		a.mu.Unlock()
		return
	}
	if err == nil && s.ID == "" {
		err = errors.New("Identifiant absent dans la réponse du fournisseur.")
	}
	if err != nil {
		s.CheckAfter = time.Now().Add(2 * time.Minute)
		a.setSession(s, "error", err)
		return
	}
	a.readySession(s)
}

func validInstanceIP(address string) bool {
	parsed := net.ParseIP(address)
	return parsed.To4() != nil && !parsed.IsUnspecified()
}

func (a *dashboard) readySession(s Session) {
	if s.shared() {
		if s.IP == "" {
			address, err := ip(&s)
			if err != nil || !validInstanceIP(address) {
				a.setSession(s, "creating", nil)
				return
			}
			s.IP = address
		}
		s.CheckAfter = time.Time{}
		a.setSession(s, "profile-ready", nil)
		return
	}
	deadline := time.Now().Add(5 * time.Minute)
	if expiry := s.effectiveExpiry(); expiry.Before(deadline) {
		deadline = expiry
	}
	for s.IP == "" && time.Now().Before(deadline) {
		addr, err := ip(&s)
		if err == nil && validInstanceIP(addr) {
			s.IP = addr
			break
		}
		time.Sleep(5 * time.Second)
	}
	if s.IP == "" {
		a.setSession(s, "error", errors.New("Adresse IP indisponible."))
		return
	}
	if !s.Auto {
		a.setSession(s, "profile-ready", nil)
		return
	}

	path := filepath.Join(a.dir, "cvpn0.conf")
	if _, err := net.InterfaceByName("cvpn0"); err != nil {
		if err := os.WriteFile(path, []byte(config(&s)), 0600); err != nil {
			a.setSession(s, "error", err)
			return
		}
		if err := command("wg-quick", "up", path); err != nil {
			log.Print(err)
			a.setSession(s, "error", errors.New("Impossible d’activer le tunnel WireGuard local."))
			return
		}
	}
	a.setSession(s, "waiting-handshake", nil)
	for time.Now().Before(deadline) {
		exec.Command("ping", "-c", "1", "-W", "1", "10.77.0.1").Run()
		data, _ := exec.Command("wg", "show", "cvpn0", "latest-handshakes").Output()
		fields := strings.Fields(string(data))
		if len(fields) == 2 && fields[1] != "0" {
			if data, err := exec.Command("ping", "-n", "-c", "3", "-W", "1", "10.77.0.1").Output(); err == nil {
				s.PingMS = parsePing(string(data))
			}
			a.setSession(s, "connected", nil)
			return
		}
		time.Sleep(3 * time.Second)
	}
	a.setSession(s, "error", errors.New("Aucun échange WireGuard."))
}

func (a *dashboard) stopSession(w http.ResponseWriter, r *http.Request, u account) {
	name := r.PathValue("name")
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.db.Sessions[name]
	if !ok || (!u.Admin && (s.attached() || s.OwnerID != u.ID)) {
		http.NotFound(w, r)
		return
	}
	if a.jobs[name] != "" {
		http.Error(w, "Une opération est déjà en cours.", http.StatusConflict)
		return
	}
	if s.ID == "" && s.CheckAfter.After(time.Now()) {
		http.Error(w, "Le fournisseur vérifie encore la création. Réessaie dans deux minutes.", http.StatusConflict)
		return
	}
	previous := s
	if s.Status != "create-rejected" {
		s.Status, s.DeleteBy = "deleting", u.Email
		a.db.Sessions[name] = s
		if err := a.save(); err != nil {
			a.db.Sessions[name] = previous
			a.serverError(w, err)
			return
		}
	}
	a.jobs[name] = "delete"
	go a.cleanSession(s, u.Email)
	w.WriteHeader(http.StatusAccepted)
}

func notFound(err error) bool {
	var response *apiError
	return errors.As(err, &response) && response.Code == http.StatusNotFound
}

func (a *dashboard) cleanSession(s Session, actor string) {
	defer a.finishJob(s.Name)
	if s.Status != "create-rejected" {
		if err := a.deleteInstance(&s, actor); err != nil {
			s.CheckAfter = time.Now().Add(time.Minute)
			if s.Provider == "linode" {
				s.CheckAfter = time.Now().Add(5 * time.Second)
				var limited *linodeRateLimitError
				if errors.As(err, &limited) && limited.until.After(s.CheckAfter) {
					s.CheckAfter = limited.until
				}
			}
			a.setSession(s, "cleanup-error", err)
			return
		}
	}

	a.mu.Lock()
	delete(a.db.Sessions, s.Name)
	action := "deleted"
	if s.attached() {
		action = "detached"
	} else if s.ID == "" {
		action = "verified-absent"
	}
	if s.Status != "create-rejected" {
		a.record(s, action, actor)
	}
	if err := a.save(); err != nil {
		log.Print(err)
		if s.Status != "create-rejected" {
			s.Status, s.Error = "cleanup-error", "Suppression à confirmer dans le journal local."
			a.undoEvent()
		}
		s.CheckAfter = time.Now().Add(time.Minute)
		a.db.Sessions[s.Name] = s
		a.mu.Unlock()
		return
	}
	delete(a.agents, s.Name)
	if s.Auto && s.Status != "create-rejected" {
		os.Remove(filepath.Join(a.dir, "cvpn0.conf"))
	}
	if validSessionName(s.Name) {
		os.RemoveAll(filepath.Join(a.dir, "profiles", s.Name))
		os.Remove(filepath.Join(a.dir, s.Name+".conf"))
	}
	a.mu.Unlock()
}

func (a *dashboard) deleteInstance(s *Session, actor string) error {
	if s.attached() {
		return nil
	}
	if s.Auto {
		if _, err := net.InterfaceByName("cvpn0"); err == nil {
			if err := command("wg-quick", "down", filepath.Join(a.dir, "cvpn0.conf")); err != nil {
				log.Print(err)
				return errors.New("Impossible de désactiver le tunnel WireGuard local.")
			}
		}
	}
	if s.ID == "" {
		find := findVultrInstance
		switch s.Provider {
		case "hetzner":
			find = findHetznerInstance
		case "linode":
			find = findLinodeInstance
		}
		id, err := find(s)
		if err != nil || id == "" {
			return err
		}
		s.ID = id
		a.mu.Lock()
		a.db.Sessions[s.Name] = *s
		a.record(*s, "recovered", actor)
		saveErr := a.save()
		a.mu.Unlock()
		if saveErr != nil {
			log.Print(saveErr)
		}
	}
	if s.Provider == "linode" {
		return deleteLinode(s)
	}
	path := instancePath(s)
	if err := api(s.Provider, "DELETE", path, nil, nil); err != nil {
		return err
	}
	if s.Provider == "hetzner" {
		err := api(s.Provider, "GET", path, nil, nil)
		if err == nil {
			return errors.New("Suppression Hetzner en cours de confirmation.")
		}
		if !notFound(err) {
			return err
		}
	}
	return nil
}

func (a *dashboard) expireSessions(ctx context.Context) {
	for {
		next := a.checkSessions(time.Now())
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (a *dashboard) checkSessions(now time.Time) time.Time {
	next := now.Add(15 * time.Second)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.turso != nil && a.turso.blocked != nil {
		return next
	}
	for key, token := range a.login {
		if !token.expires.After(now) {
			delete(a.login, key)
		}
	}
	changed := false
	for name, s := range a.db.Sessions {
		if a.jobs[name] != "" {
			continue
		}
		expiry := s.effectiveExpiry()
		if s.DeleteBy == "" && expiry.After(now) {
			next = minTime(next, expiry)
		}
		if s.CheckAfter.After(now) && (s.DeleteBy != "" || expiry.After(now)) {
			next = minTime(next, s.CheckAfter)
			continue
		}
		switch {
		case s.DeleteBy != "":
			a.jobs[name] = "delete"
			go a.cleanSession(s, s.DeleteBy)
		case !expiry.After(now):
			actor := "Expiration automatique"
			if expiry.Before(s.Expires) {
				actor = "Limite de 32 jours"
			}
			if s.Status != "create-rejected" {
				previous := s
				s.Status, s.DeleteBy = "deleting", actor
				a.db.Sessions[name] = s
				if err := a.save(); err != nil {
					a.db.Sessions[name] = previous
					log.Print(err)
					continue
				}
			}
			a.jobs[name] = "delete"
			go a.cleanSession(s, actor)
		case s.Status == "creating" || s.Status == "waiting-handshake" || (s.shared() && s.Status == "error" && s.ID != "" && s.IP == ""):
			if s.ID == "" {
				s.Status, s.Error = "error", "Création interrompue. Vérifie ou supprime la session."
				s.CheckAfter = now.Add(2 * time.Minute)
				a.db.Sessions[name] = s
				changed = true
				continue
			}
			a.jobs[name] = "create"
			go func() {
				defer a.finishJob(s.Name)
				a.readySession(s)
			}()
		case s.Status == "deleting":
			a.jobs[name] = "delete"
			go a.cleanSession(s, "Reprise automatique")
		}
	}
	if changed || a.turso != nil {
		if err := a.save(); err != nil {
			log.Print(err)
		}
	}
	return next
}

func (a *dashboard) sessionProfile(w http.ResponseWriter, r *http.Request, user account) (Session, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.db.Sessions[r.PathValue("name")]
	if ok && s.shared() {
		if profile, ready := a.sharedClientProfile(s, user); ready {
			return profile, true
		}
		for _, peer := range s.Shared.peers() {
			if peer.UserID == user.ID {
				http.Error(w, "Profil partagé en cours de synchronisation ou indisponible.", http.StatusConflict)
				return Session{}, false
			}
		}
		http.NotFound(w, r)
		return Session{}, false
	}
	if !ok || s.OwnerID != user.ID {
		http.NotFound(w, r)
		return Session{}, false
	}
	if !canUseProfile(s, user) || a.jobs[s.Name] == "delete" {
		http.Error(w, "Profil indisponible.", http.StatusConflict)
		return Session{}, false
	}
	return s, true
}

func (a *dashboard) downloadConfig(w http.ResponseWriter, r *http.Request, user account) {
	if s, ok := a.sessionProfile(w, r, user); ok {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", profileName(s)))
		fmt.Fprint(w, config(&s))
	}
}

func (a *dashboard) profileQR(w http.ResponseWriter, r *http.Request, user account) {
	if s, ok := a.sessionProfile(w, r, user); ok {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "qrencode", "-t", "PNG", "-o", "-", "-s", "6")
		cmd.Env = []string{}
		cmd.Stdin = strings.NewReader(config(&s))
		data, err := cmd.Output()
		if err != nil {
			http.Error(w, "La génération de QR est indisponible.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(data)
	}
}

func (a *dashboard) openMac(w http.ResponseWriter, r *http.Request, user account) {
	if !a.local || runtime.GOOS != "darwin" {
		http.NotFound(w, r)
		return
	}
	s, ok := a.sessionProfile(w, r, user)
	if !ok {
		return
	}
	a.mu.Lock()
	if _, ok := a.db.Sessions[s.Name]; !ok || a.jobs[s.Name] != "" || a.jobs["mac"] != "" {
		a.mu.Unlock()
		http.Error(w, "Une opération est déjà en cours.", http.StatusConflict)
		return
	}
	a.jobs["mac"], a.jobs[s.Name] = "import", "import"
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.jobs, "mac")
		delete(a.jobs, s.Name)
		a.mu.Unlock()
	}()

	folder := filepath.Join(a.dir, "profiles", s.Name)
	if err := os.MkdirAll(folder, 0700); err != nil {
		a.serverError(w, err)
		return
	}
	path := filepath.Join(folder, profileName(s))
	if err := os.WriteFile(path, []byte(config(&s)), 0600); err != nil {
		a.serverError(w, err)
		return
	}
	if err := command("open", "-b", "com.wireguard.macos"); err != nil {
		if err := command("open", "/Applications/WireGuard.app"); err != nil {
			http.Error(w, "Ouvre WireGuard depuis le dossier Applications.", http.StatusBadGateway)
			return
		}
	}
	reply(w, map[string]bool{"prepared": command("osascript", "-e", wireGuardImportScript, path) == nil})
}

func (a *dashboard) balance(w http.ResponseWriter, r *http.Request, _ account) {
	var result struct {
		Account struct {
			Balance        *json.Number `json:"balance"`
			PendingCharges *json.Number `json:"pending_charges"`
		} `json:"account"`
	}
	if err := api("vultr", "GET", "/account", nil, &result); err != nil {
		log.Printf("Solde Vultr : %v", err)
		http.Error(w, "Solde Vultr indisponible. Vérifie la clé et ses droits.", http.StatusBadGateway)
		return
	}
	if result.Account.Balance == nil || result.Account.PendingCharges == nil {
		http.Error(w, "Vultr n’a pas renvoyé les montants attendus.", http.StatusBadGateway)
		return
	}
	reply(w, map[string]any{
		"balance": result.Account.Balance, "pending_charges": result.Account.PendingCharges, "currency": "USD",
	})
}
