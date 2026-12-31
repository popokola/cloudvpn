package main

import (
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	enrollmentLifetime = 15 * time.Minute
	attachedIPv4Prefix = "10.78.0"
	attachedIPv6Prefix = "fd78"
)

var (
	attachedExpiry = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	carrierNAT     = netip.MustParsePrefix("100.64.0.0/10")
)

//go:embed attached-install.sh
var attachedInstaller string

func validPublicVPNSettings(slots int, rate float64) bool {
	return slots >= 1 && slots <= publicCapacity && rate >= 0.1 && rate <= publicMaxMbps && math.Round(rate*10)/10 == rate
}

func (s Session) attached() bool { return s.Shared.AttachedPort > 0 }

func shellArgument(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func attachmentCommand(origin, name, token string, port int) string {
	const command = "set -eu; f=$(mktemp); trap 'rm -f -- \"$f\"' EXIT; curl -fsS --proto =https --connect-timeout 10 --max-time 30 \"$1\" -o \"$f\" < /dev/null; test -s \"$f\"; if [ \"$(id -u)\" -eq 0 ]; then bash \"$f\"; else sudo bash \"$f\"; fi"
	return fmt.Sprintf("printf '%%s\\n' %s %s %d | bash -c %s cloudvpn %s",
		shellArgument(origin+"/api/attachments/"+name+"/enroll"), shellArgument(token), port,
		shellArgument(command), shellArgument(origin+"/api/attachments/installer"))
}

func parseAttachmentIPv4(value string) (netip.Addr, bool) {
	address, err := netip.ParseAddr(strings.TrimSpace(value))
	return address, err == nil && address.Is4() && address.IsGlobalUnicast() &&
		!address.IsPrivate() && !carrierNAT.Contains(address)
}

func (a *dashboard) updateAttachmentAddress(w http.ResponseWriter, r *http.Request, user account) {
	var input struct{ IP string }
	if !decodeBody(w, r, &input) {
		return
	}
	address, valid := parseAttachmentIPv4(input.IP)
	if !valid {
		http.Error(w, "Renseigne l’adresse IPv4 publique du VPS.", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	admin := a.db.Users[user.ID]
	if !admin.Admin || admin.Disabled {
		http.Error(w, "Accès administrateur requis.", http.StatusForbidden)
		return
	}
	name := r.PathValue("name")
	current, ok := a.db.Sessions[name]
	if !ok || !current.attached() {
		http.NotFound(w, r)
		return
	}
	now := time.Now()
	if current.DeleteBy != "" || a.jobs[name] != "" || !current.effectiveExpiry().After(now) {
		http.Error(w, "Ce rattachement ne peut plus être modifié.", http.StatusConflict)
		return
	}
	if current.IP == address.String() {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	for otherName, other := range a.db.Sessions {
		if otherName != name && other.attached() && other.IP == address.String() &&
			other.Shared.AttachedPort == current.Shared.AttachedPort && other.effectiveExpiry().After(now) {
			http.Error(w, "Un autre rattachement utilise déjà cette adresse et ce port.", http.StatusConflict)
			return
		}
	}
	updated := current
	updated.IP = address.String()
	a.db.Sessions[name] = updated
	a.record(updated, "attachment-address-updated", admin.Email)
	if err := a.save(); err != nil {
		a.db.Sessions[name] = current
		a.undoEvent()
		a.serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *dashboard) createAttachment(w http.ResponseWriter, r *http.Request, user account) {
	var input struct {
		Label, IP   string
		Port        int
		PublicSlots int     `json:"public_slots"`
		RateMbps    float64 `json:"rate_mbps"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	input.Label = strings.TrimSpace(input.Label)
	address, valid := parseAttachmentIPv4(input.IP)
	if !valid {
		http.Error(w, "Renseigne l’adresse IPv4 publique du VPS.", http.StatusBadRequest)
		return
	}
	if input.Label == "" || utf8.RuneCountInString(input.Label) > 80 || input.Port < 1 || input.Port > 65535 ||
		!validPublicVPNSettings(input.PublicSlots, input.RateMbps) {
		http.Error(w, "Vérifie le nom, le port, le nombre de connexions et le débit.", http.StatusBadRequest)
		return
	}
	if a.agentOrigin == "" {
		http.Error(w, "Le rattachement nécessite une API CloudVPN publique en HTTPS.", http.StatusServiceUnavailable)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	admin, ok := a.db.Users[user.ID]
	if !ok || admin.Disabled || !admin.Admin {
		http.Error(w, "Accès administrateur requis.", http.StatusForbidden)
		return
	}
	now := time.Now()
	for _, current := range a.db.Sessions {
		if current.attached() && current.IP == address.String() && current.Shared.AttachedPort == input.Port && current.effectiveExpiry().After(now) {
			http.Error(w, "Un rattachement utilise déjà cette adresse et ce port. Retire-le depuis VPN actifs pour générer une nouvelle commande.", http.StatusConflict)
			return
		}
	}
	token := random() + random()
	s := Session{
		Name: "cvpn-" + random()[:12], Provider: "external", DestinationName: input.Label, IP: address.String(),
		Status: "awaiting-enrollment", OwnerID: admin.ID, Created: now, Expires: now.Add(enrollmentLifetime),
		Shared: sharedVPN{AttachedPort: input.Port, EnrollmentHash: loginKey(token), PublicSlots: input.PublicSlots, RateMbps: input.RateMbps},
	}
	a.db.Sessions[s.Name] = s
	a.record(s, "attach-requested", admin.Email)
	if err := a.save(); err != nil {
		delete(a.db.Sessions, s.Name)
		a.undoEvent()
		a.serverError(w, err)
		return
	}
	reply(w, struct {
		Name    string    `json:"name"`
		Command string    `json:"command"`
		Expires time.Time `json:"expires"`
	}{s.Name, attachmentCommand(a.agentOrigin, s.Name, token, input.Port), s.Expires})
}

func serveAttachedInstaller(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, attachedInstaller)
}

func (a *dashboard) enrollAttachment(w http.ResponseWriter, r *http.Request) {
	var input struct {
		PublicKey string `json:"public_key"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	key, err := base64.StdEncoding.Strict().DecodeString(input.PublicKey)
	if err != nil || len(key) != 32 || input.PublicKey != base64.StdEncoding.EncodeToString(key) {
		http.Error(w, "Clé publique WireGuard invalide.", http.StatusBadRequest)
		return
	}
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.db.Sessions[r.PathValue("name")]
	if !ok || !s.attached() || s.Status != "awaiting-enrollment" || s.DeleteBy != "" ||
		!s.Expires.After(time.Now()) || !bearer || len(token) != 64 ||
		subtle.ConstantTimeCompare([]byte(loginKey(token)), []byte(s.Shared.EnrollmentHash)) != 1 {
		http.NotFound(w, r)
		return
	}
	previous := s
	agentToken := random() + random()
	s.Shared.EnrollmentHash = ""
	s.Shared.TokenHash = loginKey(agentToken)
	s.ServerPublic = input.PublicKey
	s.Status = "profile-ready"
	s.Expires = attachedExpiry
	a.db.Sessions[s.Name] = s
	a.record(s, "attached", a.db.Users[s.OwnerID].Email)
	if err := a.save(); err != nil {
		a.db.Sessions[s.Name] = previous
		a.undoEvent()
		a.serverError(w, err)
		return
	}
	reply(w, struct {
		Port     int    `json:"port"`
		Agent    string `json:"agent"`
		Settings any    `json:"settings"`
	}{s.Shared.AttachedPort, sharedAgentScript, map[string]any{
		"url": a.agentOrigin + "/api/shared-agent/" + s.Name, "token": agentToken,
		"rate_mbps": s.Shared.RateMbps, "public_slots": s.Shared.PublicSlots, "attached": true,
	}})
}
