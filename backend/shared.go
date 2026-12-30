package main

import (
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	sharedCapacity  = 5
	publicCapacity  = 100
	publicMaxMbps   = 1000
	defaultPeerMbps = 10
	agentFreshness  = 45 * time.Second
)

// The fixed array makes slot allocation, snapshots and rollback deterministic.
type sharedVPN struct {
	AttachedPort   int                        `json:"attached_port,omitempty"`
	EnrollmentHash string                     `json:"enrollment_hash,omitempty"`
	TokenHash      string                     `json:"token_hash,omitempty"`
	RateMbps       float64                    `json:"rate_mbps,omitempty"`
	Peers          [sharedCapacity]sharedPeer `json:"peers"`
	PublicSlots    int                        `json:"public_slots,omitempty"`
	PublicPeers    [publicCapacity]sharedPeer `json:"public_peers,omitzero"`
}

func (s *sharedVPN) peers() []sharedPeer {
	if s.PublicSlots > 0 {
		return s.PublicPeers[:min(s.PublicSlots, publicCapacity)]
	}
	return s.Peers[:]
}

type sharedPeer struct {
	UserID, PrivateKey, PublicKey string
}

type agentState struct {
	LastSeen time.Time
	Applied  string
}

type agentPeer struct {
	Slot      int    `json:"slot"`
	PublicKey string `json:"public_key"`
}

//go:embed shared-agent.py
var sharedAgentScript string

func (s Session) shared() bool { return s.Shared.TokenHash != "" || s.attached() }

func (a *dashboard) desiredPeers(s Session) ([]agentPeer, string) {
	slots := s.Shared.peers()
	peers := make([]agentPeer, 0, len(slots))
	for index, peer := range slots {
		if user, ok := a.db.Users[peer.UserID]; ok && !user.Disabled {
			peers = append(peers, agentPeer{Slot: index + 1, PublicKey: peer.PublicKey})
		}
	}
	encoded, _ := json.Marshal(peers)
	return peers, loginKey(string(encoded))
}

func (a *dashboard) sharedReady(s Session, now time.Time) bool {
	state := a.agents[s.Name]
	return s.Status == "profile-ready" && s.IP != "" && s.DeleteBy == "" &&
		a.jobs[s.Name] != "delete" && s.effectiveExpiry().After(now) &&
		now.Sub(state.LastSeen) <= agentFreshness &&
		(a.turso == nil || a.turso.blocked == nil)
}

func sharedBootstrap(private, origin, name, agentToken string, rate float64, publicSlots int) string {
	settings, _ := json.Marshal(map[string]any{
		"url":          origin + "/api/shared-agent/" + name,
		"token":        agentToken,
		"rate_mbps":    rate,
		"public_slots": publicSlots,
	})
	packages := " python3 iproute2 ca-certificates"
	if publicSlots > 0 {
		packages += " conntrack"
	}
	setup := wireGuardScript(private, "", packages) + `
systemctl enable cloudvpn-agent.service
systemctl --no-block start cloudvpn-agent.service
touch /etc/cloudvpn/setup.done
`
	return fmt.Sprintf(`#!/bin/bash
set -eu
umask 077
install -d -m 0700 /etc/cloudvpn
printf '%%s' '%s' | base64 -d >/etc/cloudvpn/agent.json
printf '%%s' '%s' | base64 -d >/etc/cloudvpn/setup.sh
printf '%%s' '%s' | base64 -d >/usr/local/sbin/cloudvpn-agent.py
cat >/etc/systemd/system/cloudvpn-setup.service <<'UNIT'
[Unit]
After=network-online.target
Wants=network-online.target
ConditionPathExists=!/etc/cloudvpn/setup.done

[Service]
Type=oneshot
ExecStart=/bin/bash /etc/cloudvpn/setup.sh
Restart=on-failure
RestartSec=30s
TimeoutStartSec=10min

[Install]
WantedBy=multi-user.target
UNIT
cat >/etc/systemd/system/cloudvpn-agent.service <<'UNIT'
[Unit]
After=network-online.target wg-quick@wg0.service
Wants=network-online.target
BindsTo=wg-quick@wg0.service
PartOf=wg-quick@wg0.service

[Service]
Type=simple
ExecStart=/usr/bin/python3 /usr/local/sbin/cloudvpn-agent.py
Restart=always
RestartSec=3s

[Install]
WantedBy=wg-quick@wg0.service
UNIT
systemctl daemon-reload
systemctl enable cloudvpn-setup.service
systemctl --no-block start cloudvpn-setup.service
`, base64.StdEncoding.EncodeToString(settings), base64.StdEncoding.EncodeToString([]byte(setup)),
		base64.StdEncoding.EncodeToString([]byte(sharedAgentScript)))
}

func (a *dashboard) diagnoseSharedVPN(w http.ResponseWriter, r *http.Request, _ account) {
	a.mu.Lock()
	session, exists := a.db.Sessions[r.PathValue("name")]
	a.mu.Unlock()
	if !exists || !session.shared() || session.ID == "" {
		http.NotFound(w, r)
		return
	}
	address, err := ip(&session)
	if err != nil {
		http.Error(w, "Le fournisseur n’a pas confirmé l’état du VPS.", http.StatusBadGateway)
		return
	}
	a.mu.Lock()
	current, exists := a.db.Sessions[session.Name]
	agentReady := exists && a.sharedReady(current, time.Now())
	a.mu.Unlock()
	reply(w, map[string]bool{"provider_ip_available": validInstanceIP(address), "agent_ready": agentReady})
}

func (a *dashboard) syncSharedAgent(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, exists := a.db.Sessions[r.PathValue("name")]
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !exists || !s.shared() || !ok || len(token) != 64 ||
		subtle.ConstantTimeCompare([]byte(loginKey(token)), []byte(s.Shared.TokenHash)) != 1 {
		http.NotFound(w, r)
		return
	}
	if a.turso != nil && a.turso.blocked != nil {
		http.Error(w, "État CloudVPN indisponible.", http.StatusServiceUnavailable)
		return
	}
	if s.DeleteBy != "" || a.jobs[s.Name] == "delete" || !s.effectiveExpiry().After(time.Now()) {
		http.Error(w, "VPN fermé.", http.StatusGone)
		return
	}
	if s.Shared.PublicSlots > 0 {
		var report struct {
			Expired []string `json:"expired"`
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !decodeBody(w, r, &report) {
			return
		}
		previous := s
		changed := false
		for slot, peer := range s.Shared.peers() {
			if peer.PublicKey != "" && slices.Contains(report.Expired, peer.PublicKey) {
				s.Shared.peers()[slot] = sharedPeer{}
				changed = true
			}
		}
		if changed {
			a.db.Sessions[s.Name] = s
			if err := a.save(); err != nil {
				a.db.Sessions[s.Name] = previous
				a.serverError(w, err)
				return
			}
		}
	}
	peers, revision := a.desiredPeers(s)
	applied := r.URL.Query().Get("applied")
	if applied != revision {
		applied = ""
	}
	a.agents[s.Name] = agentState{LastSeen: time.Now(), Applied: applied}
	reply(w, struct {
		Peers    []agentPeer `json:"peers"`
		Revision string      `json:"revision"`
		Expires  time.Time   `json:"expires"`
	}{peers, revision, s.effectiveExpiry()})
}

func (a *dashboard) joinSharedVPN(w http.ResponseWriter, r *http.Request, user account) {
	var input struct{ Email string }
	if r.Body != nil && r.Body != http.NoBody && !decodeBody(w, r, &input) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, exists := a.db.Sessions[r.PathValue("name")]
	current, enabled := a.db.Users[user.ID]
	if !enabled || current.Disabled {
		http.Error(w, "Connexion requise.", http.StatusUnauthorized)
		return
	}
	if !exists || !s.shared() {
		http.NotFound(w, r)
		return
	}
	target := current
	if input.Email != "" {
		if s.Shared.PublicSlots > 0 {
			http.Error(w, "Chaque client doit rejoindre lui-même ce VPN public.", http.StatusBadRequest)
			return
		}
		if !current.Admin {
			http.Error(w, "Seul un administrateur peut attribuer une place.", http.StatusForbidden)
			return
		}
		target = a.byEmail(strings.ToLower(strings.TrimSpace(input.Email)))
		if target.ID == "" || target.Disabled {
			http.Error(w, "Aucun compte actif avec cette adresse.", http.StatusNotFound)
			return
		}
	}
	free := -1
	for slot, peer := range s.Shared.peers() {
		if peer.UserID == target.ID {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if free < 0 && peer.UserID == "" {
			free = slot
		}
	}
	if free < 0 || !a.sharedReady(s, time.Now()) {
		http.Error(w, "Aucune place disponible sur ce VPN.", http.StatusConflict)
		return
	}
	private, public, err := keys()
	if err != nil {
		a.serverError(w, err)
		return
	}
	previous := s
	s.Shared.peers()[free] = sharedPeer{UserID: target.ID, PrivateKey: private, PublicKey: public}
	a.db.Sessions[s.Name] = s
	if err := a.save(); err != nil {
		a.db.Sessions[s.Name] = previous
		a.serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (a *dashboard) removeSharedPeer(w http.ResponseWriter, r *http.Request, user account) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 {
		http.NotFound(w, r)
		return
	}
	var input struct{ Ref string }
	if !decodeBody(w, r, &input) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.db.Sessions[r.PathValue("name")]
	current, enabled := a.db.Users[user.ID]
	if !enabled || current.Disabled {
		http.Error(w, "Connexion requise.", http.StatusUnauthorized)
		return
	}
	slots := s.Shared.peers()
	if !ok || !s.shared() || slot > len(slots) {
		http.NotFound(w, r)
		return
	}
	peer := slots[slot-1]
	if peer.UserID == "" || (!current.Admin && peer.UserID != user.ID) {
		http.NotFound(w, r)
		return
	}
	// The requested key prevents a stale administrator screen from removing a reused slot.
	if input.Ref != loginKey(peer.PublicKey) {
		http.Error(w, "Cette place a changé. Actualise la liste.", http.StatusPreconditionFailed)
		return
	}
	previous := s
	slots[slot-1] = sharedPeer{}
	a.db.Sessions[s.Name] = s
	if err := a.save(); err != nil {
		a.db.Sessions[s.Name] = previous
		a.serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Call under the store mutex. The caller rolls back these rows if saving fails.
func (a *dashboard) revokeSharedPeers(userID string) map[string]Session {
	previous := make(map[string]Session)
	for name, session := range a.db.Sessions {
		for slot, peer := range session.Shared.peers() {
			if peer.UserID == userID {
				previous[name] = session
				session.Shared.peers()[slot] = sharedPeer{}
				a.db.Sessions[name] = session
				break
			}
		}
	}
	return previous
}

type sharedVPNView struct {
	Public   bool             `json:"public,omitempty"`
	Capacity int              `json:"capacity"`
	Used     int              `json:"used"`
	RateMbps float64          `json:"rate_mbps"`
	Ready    bool             `json:"ready"`
	Phase    string           `json:"phase,omitempty"`
	CanCheck bool             `json:"can_check,omitempty"`
	MySlot   int              `json:"my_slot,omitempty"`
	MyRef    string           `json:"my_ref,omitempty"`
	Peers    []sharedPeerView `json:"peers,omitempty"`
}

type sharedPeerView struct {
	Slot  int    `json:"slot"`
	Email string `json:"email"`
	Ref   string `json:"ref"`
}

func (a *dashboard) sharedView(s Session, user account) *sharedVPNView {
	now := time.Now()
	view := &sharedVPNView{
		Public: s.Shared.PublicSlots > 0, Capacity: len(s.Shared.peers()), RateMbps: s.Shared.RateMbps, Ready: a.sharedReady(s, now),
		CanCheck: user.Admin && s.ID != "" && s.DeleteBy == "" && a.jobs[s.Name] != "delete" && s.effectiveExpiry().After(now),
	}
	if !view.Ready {
		switch {
		case s.IP == "":
			view.Phase = "waiting-ip"
		case !a.agents[s.Name].LastSeen.IsZero():
			view.Phase = "agent-offline"
		case now.Sub(s.Created) >= 5*time.Minute:
			view.Phase = "agent-timeout"
		default:
			view.Phase = "waiting-agent"
		}
	}
	for index, peer := range s.Shared.peers() {
		if peer.UserID == "" {
			continue
		}
		view.Used++
		ref := loginKey(peer.PublicKey)
		if peer.UserID == user.ID {
			view.MySlot, view.MyRef = index+1, ref
		}
		if user.Admin {
			view.Peers = append(view.Peers, sharedPeerView{Slot: index + 1, Email: a.db.Users[peer.UserID].Email, Ref: ref})
		}
	}
	return view
}

func (a *dashboard) sharedClientProfile(s Session, user account) (Session, bool) {
	current, enabled := a.db.Users[user.ID]
	if !enabled || current.Disabled || !a.sharedReady(s, time.Now()) {
		return Session{}, false
	}
	_, desired := a.desiredPeers(s)
	if a.agents[s.Name].Applied != desired {
		return Session{}, false
	}
	for index, peer := range s.Shared.peers() {
		if peer.UserID == user.ID {
			s.ProfileSlot, s.ClientPrivate, s.ClientPublic = index+1, peer.PrivateKey, peer.PublicKey
			return s, true
		}
	}
	return Session{}, false
}
