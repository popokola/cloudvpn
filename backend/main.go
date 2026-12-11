package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 25 * time.Second}

var locations = []Location{
	{"atl", "Atlanta", "vultr", "atl", "US"},
	{"ord", "Chicago", "vultr", "ord", "US"},
	{"ewr", "New York", "vultr", "ewr", "US"},
	{"sea", "Seattle", "vultr", "sea", "US"},
	{"ams", "Amsterdam", "vultr", "ams", "NL"},
	{"lhr", "Londres", "vultr", "lhr", "GB"},
	{"mxp", "Milan", "vultr", "mxp", "IT"},
	{"nrt", "Tokyo", "vultr", "nrt", "JP"},
	{"syd", "Sydney", "vultr", "syd", "AU"},
	{"fsn1", "Falkenstein", "hetzner", "fsn1", "DE"},
	{"hel1", "Helsinki", "hetzner", "hel1", "FI"},
	{"ash", "Ashburn", "hetzner", "ash", "US"},
}

type Location struct{ ID, Name, Provider, Region, Country string }
type Session struct {
	Name, Provider, Region, ID, IP, Status, Error, ServerPublic, ClientPrivate, ClientPublic string
	Created, Expires, CheckAfter                                                             time.Time
	OwnerID, DeleteBy                                                                        string
	Auto                                                                                     bool
	PingMS                                                                                   float64
	Shared                                                                                   sharedVPN `json:",omitzero"`
	ProfileSlot                                                                              int       `json:"-"`
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func random() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func keys() (string, string, error) {
	k, e := ecdh.X25519().GenerateKey(rand.Reader)
	if e != nil {
		return "", "", e
	}
	return base64.StdEncoding.EncodeToString(k.Bytes()), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes()), nil
}

type apiError struct {
	Provider string
	Code     int
	Detail   string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("%s API: HTTP %d - %s", e.Provider, e.Code, e.Detail)
}
func api(p, method, path string, body any, out any) error {
	base, key := "https://api.vultr.com/v2", os.Getenv("VULTR_API_KEY")
	if p == "hetzner" {
		base, key = "https://api.hetzner.cloud/v1", os.Getenv("HCLOUD_TOKEN")
	}
	if key == "" {
		return fmt.Errorf("token %s absent", p)
	}
	var r io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return e
		}
		r = bytes.NewReader(b)
	}
	req, e := http.NewRequest(method, base+path, r)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if method == "DELETE" && res.StatusCode == 404 {
		return nil
	}
	if res.StatusCode >= 300 {
		// Only expose the provider's error message, never raw request data.
		var detail struct {
			Error   json.RawMessage `json:"error"`
			Message string          `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&detail)
		msg := detail.Message
		if msg == "" {
			_ = json.Unmarshal(detail.Error, &msg)
		}
		if msg == "" {
			var nested struct{ Message string }
			_ = json.Unmarshal(detail.Error, &nested)
			msg = nested.Message
		}
		if key != "" {
			msg = strings.ReplaceAll(msg, key, "[redacted]")
		}
		return &apiError{p, res.StatusCode, msg}
	}
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}
func script(priv, pub string) string {
	return wireGuardScript(priv, pub, "")
}

func wireGuardScript(priv, pub, packages string) string {
	peer := ""
	if pub != "" {
		peer = fmt.Sprintf("[Peer]\nPublicKey = %s\nAllowedIPs = 10.77.0.2/32, fd77::2/128\n", pub)
	}
	isolation := ""
	if pub == "" {
		isolation = "PostUp = iptables -I FORWARD -i wg0 -o wg0 -j DROP; iptables -I INPUT -i wg0 -j DROP\n" +
			"PostDown = iptables -D FORWARD -i wg0 -o wg0 -j DROP; iptables -D INPUT -i wg0 -j DROP\n"
		// Shared clients can reach the public internet but not cloud metadata or private networks.
		for _, network := range []string{"169.254.0.0/16", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10"} {
			isolation += fmt.Sprintf("PostUp = iptables -I FORWARD -i wg0 -d %s -j DROP\n", network)
			isolation += fmt.Sprintf("PostDown = iptables -D FORWARD -i wg0 -d %s -j DROP\n", network)
		}
	}
	return fmt.Sprintf(`#!/bin/bash
set -eu
export DEBIAN_FRONTEND=noninteractive
apt-get -o Acquire::Retries=3 update
apt-get -o Acquire::Retries=3 -o DPkg::Lock::Timeout=60 install -y wireguard iptables%s
umask 077
mkdir -p /etc/wireguard
printf 'net.ipv4.ip_forward=1\n' >/etc/sysctl.d/90-cloudvpn.conf
sysctl -p /etc/sysctl.d/90-cloudvpn.conf
IF=$(ip -4 route show default | awk 'NR==1 {print $5}')
if command -v ufw >/dev/null 2>&1; then
    ufw allow in on "$IF" to any port 51820 proto udp
fi
cat >/etc/wireguard/wg0.conf <<CONF
[Interface]
Address = 10.77.0.1/24, fd77::1/64
ListenPort = 51820
PrivateKey = %s
PostUp = iptables -A FORWARD -i wg0 -o $IF -j ACCEPT; iptables -A FORWARD -i $IF -o wg0 -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT; iptables -t nat -A POSTROUTING -s 10.77.0.0/24 -o $IF -j MASQUERADE
PostDown = iptables -D FORWARD -i wg0 -o $IF -j ACCEPT; iptables -D FORWARD -i $IF -o wg0 -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT; iptables -t nat -D POSTROUTING -s 10.77.0.0/24 -o $IF -j MASQUERADE
%s%sCONF
sysctl -w net.ipv6.conf.all.forwarding=0
systemctl enable --now wg-quick@wg0
`, packages, priv, isolation, peer)
}

type V struct {
	ID     string
	MainIP string `json:"main_ip"`
	Label  string
	Region string
}
type H struct {
	ID        int
	Name      string
	PublicNet struct {
		IPv4 struct{ IP string } `json:"ipv4"`
	} `json:"public_net"`
}

func availableVultrPlan(region, configuredPlans string) (string, error) {
	var availability struct {
		Plans []string `json:"available_plans"`
	}
	path := "/regions/" + url.PathEscape(region) + "/availability"
	if err := api("vultr", http.MethodGet, path, nil, &availability); err != nil {
		return "", err
	}
	if availability.Plans == nil {
		return "", fmt.Errorf("Vultr : réponse de disponibilité sans liste de plans")
	}
	candidates := make([]string, 0, 3)
	for plan := range strings.SplitSeq(configuredPlans+",vx1-c-2c-4g-120s,vx1-g-2c-8g-120s", ",") {
		plan = strings.TrimSpace(plan)
		if plan != "" && slices.Contains(availability.Plans, plan) && !slices.Contains(candidates, plan) {
			candidates = append(candidates, plan)
		}
	}
	switch len(candidates) {
	case 0:
		return "", nil
	case 1:
		return candidates[0], nil
	}
	return cheapestVultrPlan(region, candidates)
}

func cheapestVultrPlan(region string, candidates []string) (string, error) {
	type cost struct {
		Hourly *float64 `json:"hourly_cost"`
	}
	prices := make(map[string]float64, len(candidates))
	query := url.Values{"type": {"all"}, "per_page": {"500"}}
	seenCursors := make(map[string]bool)
	for {
		var catalog struct {
			Plans []struct {
				ID string
				cost
				LocationCost map[string]cost `json:"location_cost"`
			}
			Meta struct{ Links struct{ Next string } }
		}
		if err := api("vultr", http.MethodGet, "/plans?"+query.Encode(), nil, &catalog); err != nil {
			return "", err
		}
		for _, plan := range catalog.Plans {
			if !slices.Contains(candidates, plan.ID) {
				continue
			}
			hourly := plan.Hourly
			if local := plan.LocationCost[region]; local.Hourly != nil {
				hourly = local.Hourly
			}
			if hourly != nil && *hourly >= 0 {
				prices[plan.ID] = *hourly
			}
		}
		next := catalog.Meta.Links.Next
		if next == "" || len(prices) == len(candidates) {
			break
		}
		if seenCursors[next] {
			return "", fmt.Errorf("Vultr : pagination du catalogue de plans invalide")
		}
		seenCursors[next] = true
		query.Set("cursor", next)
	}
	best := candidates[0]
	for _, candidate := range candidates {
		price, ok := prices[candidate]
		if !ok {
			return "", fmt.Errorf("Vultr : tarif horaire absent pour le plan %s à %s", candidate, region)
		}
		if price < prices[best] {
			best = candidate
		}
	}
	return best, nil
}

func create(s *Session, ud, plan string) (string, error) {
	if s.Provider == "vultr" {
		id, e := strconv.Atoi(os.Getenv("VULTR_OS_ID"))
		if e != nil {
			return "", fmt.Errorf("VULTR_OS_ID requis (Ubuntu 24.04)")
		}
		var v struct{ Instance V }
		e = api(s.Provider, "POST", "/instances", map[string]any{"region": s.Region, "plan": plan, "os_id": id, "label": s.Name, "hostname": s.Name, "user_data": base64.StdEncoding.EncodeToString([]byte(ud)), "enable_ipv6": false}, &v)
		return v.Instance.ID, e
	}
	var h struct{ Server H }
	e := api(s.Provider, "POST", "/servers", map[string]any{"name": s.Name, "server_type": env("HCLOUD_SERVER_TYPE", "cx23"), "image": "ubuntu-24.04", "location": s.Region, "user_data": ud, "public_net": map[string]bool{"enable_ipv4": true, "enable_ipv6": false}, "labels": map[string]string{"cloudvpn": "true"}}, &h)
	return strconv.Itoa(h.Server.ID), e
}
func ip(s *Session) (string, error) {
	if s.Provider == "vultr" {
		var v struct{ Instance V }
		e := api(s.Provider, "GET", "/instances/"+s.ID, nil, &v)
		return v.Instance.MainIP, e
	}
	var h struct{ Server H }
	e := api(s.Provider, "GET", "/servers/"+s.ID, nil, &h)
	return h.Server.PublicNet.IPv4.IP, e
}
func config(s *Session) string {
	address := 2
	if s.ProfileSlot > 0 {
		address = s.ProfileSlot + 1
	}
	return fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = 10.77.0.%d/32, fd77::%d/128\nDNS = 1.1.1.1\n\n[Peer]\nPublicKey = %s\nEndpoint = %s:51820\nAllowedIPs = 0.0.0.0/0, ::/0\nPersistentKeepalive = 25\n", s.ClientPrivate, address, address, s.ServerPublic, s.IP)
}
func command(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	if e != nil {
		return fmt.Errorf("%s: %v: %s", args[0], e, b)
	}
	return nil
}
func isRejection(e error) bool {
	a, ok := e.(*apiError)
	return ok && (a.Code == 400 || a.Code == 401 || a.Code == 403 || a.Code == 422 || a.Code == 429)
}
func findVultrInstance(s *Session) (string, error) {
	if s.Name == "" || s.Region == "" {
		return "", fmt.Errorf("nom ou région absent : vérifier la console Vultr")
	}
	query := url.Values{"label": {s.Name}, "region": {s.Region}}
	seenCursors := make(map[string]bool)
	var id string
	for {
		var result struct {
			Instances []V
			Meta      struct{ Links struct{ Next string } }
		}
		if e := api(s.Provider, "GET", "/instances?"+query.Encode(), nil, &result); e != nil {
			return "", fmt.Errorf("recherche de %s : %w", s.Name, e)
		}
		if result.Instances == nil {
			return "", fmt.Errorf("liste des instances absente dans la réponse Vultr")
		}
		for _, instance := range result.Instances {
			if instance.Label != s.Name {
				continue
			}
			if instance.Region == "" {
				return "", fmt.Errorf("région absente dans la réponse Vultr pour %s", s.Name)
			}
			if instance.Region != s.Region {
				continue
			}
			if instance.ID == "" || (id != "" && instance.ID != id) {
				return "", fmt.Errorf("identification ambiguë pour %s : vérifier la console Vultr", s.Name)
			}
			id = instance.ID
		}
		next := result.Meta.Links.Next
		if next == "" {
			return id, nil
		}
		if seenCursors[next] {
			return "", fmt.Errorf("pagination Vultr invalide pour %s", s.Name)
		}
		seenCursors[next] = true
		query.Set("cursor", next)
	}
}

func parsePing(s string) float64 {
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, "min/avg/max") {
			_, tail, ok := strings.Cut(line, "=")
			if ok {
				f := strings.Split(strings.TrimSpace(tail), "/")
				if len(f) > 1 {
					v, _ := strconv.ParseFloat(f[1], 64)
					return v
				}
			}
		}
	}
	return 0
}

func findHetznerInstance(s *Session) (string, error) {
	if s.Name == "" {
		return "", fmt.Errorf("nom absent : vérifier la console Hetzner")
	}
	query := url.Values{"name": {s.Name}}
	var result struct {
		Servers []struct {
			ID   int
			Name string
		}
	}
	if err := api("hetzner", "GET", "/servers?"+query.Encode(), nil, &result); err != nil {
		return "", err
	}
	if result.Servers == nil {
		return "", fmt.Errorf("liste des serveurs absente dans la réponse Hetzner")
	}
	var id string
	for _, server := range result.Servers {
		if server.Name != s.Name {
			continue
		}
		if server.ID <= 0 || id != "" {
			return "", fmt.Errorf("identification ambiguë pour %s : vérifier la console Hetzner", s.Name)
		}
		id = strconv.Itoa(server.ID)
	}
	return id, nil
}

func instancePath(s *Session) string {
	if s.Provider == "hetzner" {
		return "/servers/" + url.PathEscape(s.ID)
	}
	return "/instances/" + url.PathEscape(s.ID)
}
