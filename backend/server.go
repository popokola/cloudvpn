package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed wireguard-import.applescript
var wireGuardImportScript string

type auditEvent struct {
	HourlyUSD   float64   `json:"hourly_usd,omitempty"`
	MonthlyUSD  float64   `json:"monthly_usd,omitempty"`
	At          time.Time `json:"at"`
	Action      string    `json:"action"`
	Name        string    `json:"name"`
	Destination string    `json:"destination"`
	Provider    string    `json:"provider"`
	Owner       string    `json:"owner"`
	Actor       string    `json:"actor"`
}

type store struct {
	Usage    map[string]map[string]usageBucket `json:",omitempty"`
	Users    map[string]account
	Sessions map[string]Session
	History  []auditEvent
}

type dashboard struct {
	mu                         sync.Mutex
	db                         store
	dir                        string
	host                       string
	local                      bool
	trustFly                   bool
	httpsProxy                 bool
	webOrigins                 []string
	jobs                       map[string]string
	agents                     map[string]agentState
	agentOrigin                string
	login                      map[string]loginSession
	loginByIP, loginByIdentity *rateLimiter
	trustedProxies             []netip.Prefix
	hashWorkers                chan struct{}
	turso                      *tursoStore
	vultrCatalog               vultrCatalogCache
}

func openStore(dir, host string, local, trustFly bool) (*dashboard, error) {
	a := &dashboard{
		dir: dir, host: host, local: local, trustFly: trustFly,
		db:   store{Users: make(map[string]account), Sessions: make(map[string]Session)},
		jobs: make(map[string]string), agents: make(map[string]agentState), login: make(map[string]loginSession),
		loginByIP: newRateLimiter(20, 10*time.Minute), loginByIdentity: newRateLimiter(5, time.Minute),
		hashWorkers: make(chan struct{}, 2),
	}
	if raw, auth := os.Getenv("TURSO_DATABASE_URL"), os.Getenv("TURSO_AUTH_TOKEN"); raw != "" || auth != "" {
		remote, err := newTursoClient(raw, auth)
		if err != nil {
			return nil, err
		}
		a.turso = &tursoStore{client: remote}
		db, login, err := a.turso.load()
		if err != nil {
			return nil, err
		}
		if len(db.Users) > 0 {
			a.db, a.login = db, login
			return a, nil
		}
		if a.turso.revision != 0 || len(db.Sessions) > 0 || len(db.History) > 0 || len(login) > 0 {
			return nil, errors.New("Turso contient un état CloudVPN sans compte utilisateur")
		}
	}
	if err := a.loadLocal(); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *dashboard) loadLocal() error {
	dir := a.dir
	data, err := os.ReadFile(filepath.Join(dir, "dashboard.json"))
	if err == nil {
		if err := json.Unmarshal(data, &a.db); err != nil {
			return err
		}
		if len(a.db.Users) == 0 || a.db.Sessions == nil {
			return errors.New("état du tableau de bord incomplet")
		}
		if a.turso != nil {
			return a.save()
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	input := accountInput{Email: os.Getenv("CLOUDVPN_ADMIN_EMAIL"), Password: os.Getenv("CLOUDVPN_ADMIN_PASSWORD")}
	if input.Email == "" || input.Password == "" {
		return errors.New("renseigner CLOUDVPN_ADMIN_EMAIL et CLOUDVPN_ADMIN_PASSWORD au premier démarrage")
	}
	admin, err := newAccount(input, true)
	if err != nil {
		return fmt.Errorf("compte administrateur initial : %w", err)
	}
	a.db.Users[admin.ID] = admin
	data, err = os.ReadFile(filepath.Join(dir, "state.json"))
	if err == nil {
		var old *Session
		if err := json.Unmarshal(data, &old); err != nil {
			return fmt.Errorf("migration de la session locale : %w", err)
		}
		if old != nil && !(old.ID == "" && (old.Status == "create-rejected" || old.Error == "vultr API: HTTP 400")) {
			if !validSessionName(old.Name) {
				return errors.New("nom de session locale invalide")
			}
			old.OwnerID = admin.ID
			a.db.Sessions[old.Name] = *old
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return a.save()
}

// save is called with the dashboard mutex held once the server starts.
func (a *dashboard) save() error {
	if a.turso != nil {
		return a.turso.save(a.db, a.login)
	}
	tmp, err := os.CreateTemp(a.dir, ".dashboard-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := json.NewEncoder(tmp).Encode(a.db); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(a.dir, "dashboard.json"))
}

func reply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)
}

func decodeBody(w http.ResponseWriter, r *http.Request, dest any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		http.Error(w, "Données invalides.", http.StatusBadRequest)
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		http.Error(w, "Données invalides.", http.StatusBadRequest)
		return false
	}
	return true
}

func (a *dashboard) serverError(w http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(w, "Le serveur n’a pas pu enregistrer la modification.", http.StatusInternalServerError)
}

type signedInHandler func(http.ResponseWriter, *http.Request, account)

func (a *dashboard) authenticated(admin bool, next signedInHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := a.signedIn(r)
		if !ok {
			if _, err := r.Cookie(a.refreshCookieName()); err == nil {
				w.Header().Set("X-CloudVPN-Renew", "1")
				w.Header().Set("Access-Control-Expose-Headers", "X-CloudVPN-Renew")
			}
			http.Error(w, "Connexion requise.", http.StatusUnauthorized)
			return
		}
		if admin && !user.Admin {
			http.Error(w, "Accès réservé à l’administration.", http.StatusForbidden)
			return
		}
		next(w, r, user)
	}
}

func (a *dashboard) handler() http.Handler {
	mux := http.NewServeMux()
	updates := desktopUpdates(latestDesktopRelease)
	updatesByIP := newRateLimiter(10, time.Minute)
	mux.HandleFunc("GET /api/updates", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := updatesByIP.allow(w, a.sourceIP(r)); ok {
			updates(w, r)
		}
	})
	mux.HandleFunc("POST /api/login", a.signIn)
	mux.HandleFunc("POST /api/web/refresh", a.refreshWeb)
	mux.HandleFunc("GET /api/me/usage", a.authenticated(false, a.readUsage))
	mux.HandleFunc("POST /api/me/usage", a.authenticated(false, a.updateUsage))
	mux.HandleFunc("GET /api/me/devices", a.authenticated(false, a.devices))
	mux.HandleFunc("DELETE /api/me/devices/{id}", a.authenticated(false, a.revokeDevice))
	mux.HandleFunc("POST /api/refresh", a.refreshDesktop)
	mux.HandleFunc("POST /api/desktop/logout", a.logoutDesktop)
	mux.HandleFunc("POST /api/logout", a.authenticated(false, a.signOut))
	mux.HandleFunc("GET /api/me", a.authenticated(false, func(w http.ResponseWriter, r *http.Request, user account) {
		reply(w, user.view())
	}))
	mux.HandleFunc("PATCH /api/me", a.authenticated(false, a.updateAccount))
	mux.HandleFunc("PATCH /api/me/preferences", a.authenticated(false, a.updatePreferences))
	mux.HandleFunc("GET /api/platform", a.authenticated(false, func(w http.ResponseWriter, r *http.Request, user account) {
		reply(w, map[string]bool{"mac_import": a.local && runtime.GOOS == "darwin", "automatic": a.local && user.Admin && runtime.GOOS == "linux", "shared_vpn": user.Admin && a.agentOrigin != "", "linode": validateProvider("linode") == nil})
	}))
	mux.HandleFunc("GET /api/locations", a.authenticated(false, func(w http.ResponseWriter, r *http.Request, user account) {
		reply(w, locations)
	}))
	mux.HandleFunc("GET /api/linode/locations", a.authenticated(false, func(w http.ResponseWriter, r *http.Request, user account) {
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
		reply(w, catalog.locations)
	}))
	mux.HandleFunc("GET /api/sessions", a.authenticated(false, a.listSessions))
	mux.HandleFunc("GET /api/vultr/offers", a.authenticated(false, a.vultrOffers))
	mux.HandleFunc("GET /api/vpn-network", a.authenticated(true, vpnNetworkDetails))
	mux.HandleFunc("GET /api/location-prices", a.authenticated(false, a.listLocationPrices))
	mux.HandleFunc("POST /api/sessions", a.authenticated(false, a.startSession))
	mux.HandleFunc("POST /api/attachments", a.authenticated(true, a.createAttachment))
	mux.HandleFunc("GET /api/attachments/installer", serveAttachedInstaller)
	mux.HandleFunc("POST /api/attachments/{name}/enroll", a.enrollAttachment)
	mux.HandleFunc("PATCH /api/attachments/{name}/address", a.authenticated(true, a.updateAttachmentAddress))
	mux.HandleFunc("DELETE /api/sessions/{name}", a.authenticated(false, a.stopSession))
	mux.HandleFunc("PATCH /api/sessions/{name}/limits", a.authenticated(true, a.updatePublicLimits))
	mux.HandleFunc("GET /api/attachments/agent.py", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(sharedAgentScript))
	})
	mux.HandleFunc("POST /api/sessions/{name}/join", a.authenticated(false, a.joinSharedVPN))
	mux.HandleFunc("DELETE /api/sessions/{name}/peers/{slot}", a.authenticated(false, a.removeSharedPeer))
	mux.HandleFunc("GET /api/shared-agent/{name}", a.syncSharedAgent)
	mux.HandleFunc("POST /api/shared-agent/{name}", a.syncSharedAgent)
	mux.HandleFunc("GET /api/sessions/{name}/diagnostic", a.authenticated(true, a.diagnoseSharedVPN))
	mux.HandleFunc("GET /api/sessions/{name}/config", a.authenticated(false, a.downloadConfig))
	mux.HandleFunc("GET /api/sessions/{name}/qr", a.authenticated(false, a.profileQR))
	mux.HandleFunc("POST /api/sessions/{name}/open-mac", a.authenticated(false, a.openMac))
	mux.HandleFunc("GET /api/admin/usage", a.authenticated(true, a.adminUsage))
	mux.HandleFunc("GET /api/admin/users", a.authenticated(true, a.listAccounts))
	mux.HandleFunc("POST /api/admin/users", a.authenticated(true, a.addAccount))
	mux.HandleFunc("PATCH /api/admin/users/{id}", a.authenticated(true, a.changeAccountStatus))
	mux.HandleFunc("DELETE /api/admin/users/{id}", a.authenticated(true, a.deleteAccount))
	mux.HandleFunc("GET /api/admin/history", a.authenticated(true, a.history))
	mux.HandleFunc("GET /api/admin/balance", a.authenticated(true, a.balance))
	mux.HandleFunc("GET /api/admin/linode-cost", a.authenticated(true, a.linodeCost))
	mux.HandleFunc("GET /api/admin/vultr-settings", a.authenticated(true, func(w http.ResponseWriter, r *http.Request, user account) {
		policy := user.Preferences.vultrPolicy()
		reply(w, map[string]any{"budget_cents": policy.BudgetCents, "default_plan": policy.PreferredPlan})
	}))
	mux.HandleFunc("GET /api/admin/providers", a.authenticated(true, func(w http.ResponseWriter, r *http.Request, user account) {
		policy := user.Preferences.vultrPolicy()
		reply(w, map[string]any{
			"vultr":   map[string]any{"configured": validateProvider("vultr") == nil, "budget_cents": policy.BudgetCents, "default_plan": policy.PreferredPlan},
			"hetzner": map[string]any{"configured": validateProvider("hetzner") == nil, "default_plan": env("HCLOUD_SERVER_TYPE", "cx23")},
			"linode":  map[string]any{"configured": validateProvider("linode") == nil, "default_plan": linodePlan()},
		})
	}))
	var csrf http.CrossOriginProtection
	for _, origin := range a.webOrigins {
		if err := csrf.AddTrustedOrigin(origin); err != nil {
			panic(err)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !strings.EqualFold(r.Host, a.host) {
			http.Error(w, "Hôte interdit.", http.StatusForbidden)
			return
		}
		if a.httpsProxy && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			http.Error(w, "Connexion HTTPS requise.", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") && !allowAPIOrigin(w, r, a.webOrigins) {
			return
		}
		if err := csrf.Check(r); err != nil {
			http.Error(w, "Origine interdite.", http.StatusForbidden)
			return
		}
		if a.turso != nil {
			a.mu.Lock()
			blocked := a.turso.blocked != nil
			a.mu.Unlock()
			if blocked {
				http.Error(w, "État Turso à recharger. Redémarre CloudVPN.", http.StatusServiceUnavailable)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		probe := &http.Client{Timeout: 3 * time.Second}
		response, err := probe.Get("http://127.0.0.1:8080/healthz")
		if err != nil {
			log.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			log.Fatalf("/healthz : HTTP %d", response.StatusCode)
		}
		return
	}
	dir, err := filepath.Abs(env("CLOUDVPN_DIR", "./state"))
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		log.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(dir, "dashboard.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		log.Fatal("Le dossier de données est déjà utilisé par un autre processus.")
	}

	addr := env("CLOUDVPN_ADDR", "127.0.0.1:8080")
	bindHost, _, err := net.SplitHostPort(addr)
	if err != nil {
		log.Fatal(err)
	}
	local := bindHost == "127.0.0.1" || bindHost == "::1"
	cert, key := os.Getenv("CLOUDVPN_TLS_CERT"), os.Getenv("CLOUDVPN_TLS_KEY")
	flyName := os.Getenv("FLY_APP_NAME")
	fly := flyName != "" && os.Getenv("FLY_MACHINE_ID") != "" && !local
	host := os.Getenv("CLOUDVPN_HOST")
	switch {
	case host != "":
	case fly:
		host = flyName + ".fly.dev"
	case local:
		host = addr
	}
	httpsProxy := os.Getenv("CLOUDVPN_BEHIND_PROXY") == "true"
	if httpsProxy && (local || fly || cert != "" || strings.ContainsAny(host, "/?#@ \t\r\n")) {
		log.Fatal("Configurer un hôte public et une écoute interne sans TLS pour le proxy HTTPS.")
	}
	if (cert == "") != (key == "") || host == "" || (!local && !fly && !httpsProxy && cert == "") {
		log.Fatal("Configurer CLOUDVPN_HOST et HTTPS pour un accès distant.")
	}
	origins, err := parseWebOrigins(os.Getenv("CLOUDVPN_WEB_ORIGINS"))
	if err != nil {
		log.Fatal(err)
	}
	if os.Getenv("CLOUDVPN_REQUIRE_TURSO") == "true" &&
		(os.Getenv("TURSO_DATABASE_URL") == "" || os.Getenv("TURSO_AUTH_TOKEN") == "") {
		log.Fatal("Renseigner TURSO_DATABASE_URL et TURSO_AUTH_TOKEN pour démarrer l’API.")
	}
	a, err := openStore(dir, host, local && cert == "", fly)
	if err != nil {
		log.Fatal(err)
	}
	a.httpsProxy = httpsProxy
	a.trustedProxies, err = parseTrustedProxies(os.Getenv("CLOUDVPN_TRUSTED_PROXIES"))
	if err != nil {
		log.Fatal(err)
	}
	if fly || httpsProxy || cert != "" {
		if origins, err := parseWebOrigins("https://" + host); err == nil && len(origins) == 1 {
			a.agentOrigin = origins[0]
		}
	}
	a.webOrigins = origins
	os.Unsetenv("CLOUDVPN_ADMIN_PASSWORD")
	os.Unsetenv("TURSO_AUTH_TOKEN")
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go a.expireSessions(ctx)
	srv := &http.Server{Addr: addr, Handler: a.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 70 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Print(err)
		}
	}()
	log.Print("CloudVPN : ", host)
	if cert != "" {
		err = srv.ListenAndServeTLS(cert, key)
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
