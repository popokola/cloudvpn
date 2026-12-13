package main

import (
	"maps"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Clients report cumulative counters for each UTC hour, never per-request deltas.
// A retry, or an older sample arriving late, must not inflate account totals.
type usageBucket struct {
	Vultr     int64 `json:"vultr,omitempty"`
	Hetzner   int64 `json:"hetzner,omitempty"`
	Linode    int64 `json:"linode,omitempty"`
	Hour      int64 `json:"hour"`
	Received  int64 `json:"received"`
	Sent      int64 `json:"sent"`
	Protected int64 `json:"protected"`
	Observed  int64 `json:"observed"`
}

var usageDevice = regexp.MustCompile("^[a-f0-9]{32}$")

const hourMS = int64(time.Hour / time.Millisecond)

func usageWindow() (int64, int64) {
	latest := time.Now().UTC().Truncate(time.Hour).UnixMilli()
	return latest - 400*24*hourMS, latest
}

func (b usageBucket) valid(first, last int64) bool {
	return b.Hour >= first && b.Hour <= last && b.Hour%hourMS == 0 &&
		b.Received >= 0 && b.Received <= 1<<46 && b.Sent >= 0 && b.Sent <= 1<<46 &&
		b.Vultr >= 0 && b.Vultr <= 1<<47 && b.Hetzner >= 0 && b.Hetzner <= 1<<47 &&
		b.Linode >= 0 && b.Linode <= 1<<47 && b.Vultr+b.Hetzner+b.Linode <= b.Received+b.Sent &&
		b.Protected >= 0 && b.Protected <= b.Observed && b.Observed <= hourMS
}

func usageStatement(user, device string, b usageBucket) tursoRequest {
	return statement(`INSERT INTO cloudvpn_usage
        (user_id,hour,device,received,sent,protected_ms,observed_ms,vultr_bytes,hetzner_bytes,linode_bytes)
        SELECT id,?,?,?,?,?,?,?,?,? FROM cloudvpn_users WHERE id=? AND disabled=0
        ON CONFLICT(user_id,hour,device) DO UPDATE SET
          received=max(received,excluded.received), sent=max(sent,excluded.sent),
          protected_ms=max(protected_ms,excluded.protected_ms),
          observed_ms=max(observed_ms,excluded.observed_ms),
          vultr_bytes=excluded.vultr_bytes,hetzner_bytes=excluded.hetzner_bytes,linode_bytes=excluded.linode_bytes
        WHERE excluded.vultr_bytes>=vultr_bytes AND excluded.hetzner_bytes>=hetzner_bytes
          AND excluded.linode_bytes>=linode_bytes`,
		b.Hour, device, b.Received, b.Sent, b.Protected, b.Observed, b.Vultr, b.Hetzner, b.Linode, user)
}

func (a *dashboard) updateUsage(w http.ResponseWriter, r *http.Request, u account) {
	var input struct {
		Device  string        `json:"device"`
		Buckets []usageBucket `json:"buckets"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	first, last := usageWindow()
	if !usageDevice.MatchString(input.Device) || len(input.Buckets) == 0 || len(input.Buckets) > 48 {
		http.Error(w, "Lot de statistiques invalide.", 400)
		return
	}
	for _, b := range input.Buckets {
		if !b.valid(first, last) {
			http.Error(w, "Mesure invalide.", 400)
			return
		}
	}
	if a.turso != nil {
		ops := []tursoRequest{statement("DELETE FROM cloudvpn_usage WHERE user_id=? AND hour<?", u.ID, first)}
		for _, b := range input.Buckets {
			ops = append(ops, usageStatement(u.ID, input.Device, b))
		}
		if _, err := a.turso.client.execute(r.Context(), ops...); err != nil {
			a.serverError(w, err)
			return
		}
	} else {
		a.mu.Lock()
		defer a.mu.Unlock()
		if _, ok := a.db.Users[u.ID]; !ok {
			http.Error(w, "Compte introuvable.", 401)
			return
		}
		if a.db.Usage == nil {
			a.db.Usage = make(map[string]map[string]usageBucket)
		}
		previous := a.db.Usage[u.ID]
		data := maps.Clone(previous)
		if data == nil {
			data = make(map[string]usageBucket)
		}
		for k, b := range data {
			if b.Hour < first {
				delete(data, k)
			}
		}
		for _, b := range input.Buckets {
			key := input.Device + "/" + strconv.FormatInt(b.Hour, 10)
			old := data[key]
			if b.Vultr < old.Vultr || b.Hetzner < old.Hetzner || b.Linode < old.Linode {
				continue
			}
			b.Received = max(old.Received, b.Received)
			b.Sent = max(old.Sent, b.Sent)
			b.Protected = max(old.Protected, b.Protected)
			b.Observed = max(old.Observed, b.Observed)
			data[key] = b
		}
		a.db.Usage[u.ID] = data
		if err := a.save(); err != nil {
			a.db.Usage[u.ID] = previous
			a.serverError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// The requesting installation merges its own newer, possibly offline, counters.
func (a *dashboard) readUsage(w http.ResponseWriter, r *http.Request, u account) {
	device := r.URL.Query().Get("except")
	if device != "" && !usageDevice.MatchString(device) {
		http.Error(w, "Appareil invalide.", 400)
		return
	}
	first, last := usageWindow()
	if a.turso != nil {
		results, err := a.turso.client.execute(r.Context(), statement(`SELECT json_object(
 'hour',hour,'received',sum(received),'sent',sum(sent),
 'protected',sum(protected_ms),'observed',sum(observed_ms))
 FROM cloudvpn_usage WHERE user_id=? AND hour BETWEEN ? AND ? AND device<>? GROUP BY hour`, u.ID, first, last, device))
		if err != nil {
			a.serverError(w, err)
			return
		}
		rows, err := decodeRows[usageBucket](results[0])
		if err != nil {
			a.serverError(w, err)
			return
		}
		reply(w, rows)
		return
	}
	totals := make(map[int64]usageBucket)
	a.mu.Lock()
	for key, b := range a.db.Usage[u.ID] {
		if b.Hour < first || b.Hour > last || strings.HasPrefix(key, device+"/") {
			continue
		}
		sum := totals[b.Hour]
		sum.Hour = b.Hour
		sum.Received += b.Received
		sum.Sent += b.Sent
		sum.Protected += b.Protected
		sum.Observed += b.Observed
		totals[b.Hour] = sum
	}
	a.mu.Unlock()
	rows := make([]usageBucket, 0, len(totals))
	for _, b := range totals {
		rows = append(rows, b)
	}
	reply(w, rows)
}
