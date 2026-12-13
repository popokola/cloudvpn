package main

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
)

type rankedUsage struct {
	Email    string `json:"email"`
	Received int64  `json:"received"`
	Sent     int64  `json:"sent"`
}
type usageReport struct {
	Hours []usageBucket `json:"hours"`
	Top   []rankedUsage `json:"top"`
}

// UTC millisecond boundaries supplied by the browser preserve local calendar
// periods, including daylight-saving changes. The end is exclusive.
func (a *dashboard) adminUsage(w http.ResponseWriter, r *http.Request, _ account) {
	q := r.URL.Query()
	from, e1 := strconv.ParseInt(q.Get("from"), 10, 64)
	until, e2 := strconv.ParseInt(q.Get("until"), 10, 64)
	first, latest := usageWindow()
	if e1 != nil || e2 != nil || from < 0 || until <= from || until-from > 367*24*hourMS {
		http.Error(w, "Période invalide.", http.StatusBadRequest)
		return
	}
	from = max(from, first)
	until = min(until, latest+hourMS)
	if a.turso != nil {
		report, err := a.turso.adminUsage(r.Context(), from, until)
		if err != nil {
			a.serverError(w, err)
			return
		}
		reply(w, report)
		return
	}
	reply(w, a.localAdminUsage(from, until))
}

func (t *tursoStore) adminUsage(ctx context.Context, from, until int64) (usageReport, error) {
	results, err := t.client.execute(ctx, statement("BEGIN"),
		statement(`SELECT json_object('hour',hour,'received',sum(received),'sent',sum(sent),
 'protected',sum(protected_ms),'observed',sum(observed_ms),
 'vultr',sum(vultr_bytes),'hetzner',sum(hetzner_bytes),'linode',sum(linode_bytes))
 FROM cloudvpn_usage WHERE hour>=? AND hour<? GROUP BY hour ORDER BY hour`, from, until),
		statement(`SELECT json_object('email',u.email,'received',sum(s.received),'sent',sum(s.sent))
 FROM cloudvpn_usage s JOIN cloudvpn_users u ON u.id=s.user_id
 WHERE s.hour>=? AND s.hour<? GROUP BY s.user_id
 HAVING sum(s.received+s.sent)>0 ORDER BY sum(s.received+s.sent) DESC,u.email LIMIT 10`, from, until),
		statement("COMMIT"))
	if err != nil {
		return usageReport{}, err
	}
	hours, err := decodeRows[usageBucket](results[1])
	if err != nil {
		return usageReport{}, err
	}
	top, err := decodeRows[rankedUsage](results[2])
	return usageReport{hours, top}, err
}

func (a *dashboard) localAdminUsage(from, until int64) usageReport {
	hours := map[int64]usageBucket{}
	top := []rankedUsage{}
	a.mu.Lock()
	for id, rows := range a.db.Usage {
		user, ok := a.db.Users[id]
		if !ok {
			continue
		}
		rank := rankedUsage{Email: user.Email}
		for _, b := range rows {
			if b.Hour < from || b.Hour >= until {
				continue
			}
			sum := hours[b.Hour]
			sum.Hour = b.Hour
			sum.Received += b.Received
			sum.Sent += b.Sent
			sum.Observed += b.Observed
			sum.Protected += b.Protected
			sum.Vultr += b.Vultr
			sum.Hetzner += b.Hetzner
			sum.Linode += b.Linode
			hours[b.Hour] = sum
			rank.Received += b.Received
			rank.Sent += b.Sent
		}
		if rank.Received+rank.Sent > 0 {
			top = append(top, rank)
		}
	}
	a.mu.Unlock()
	slices.SortFunc(top, func(x, y rankedUsage) int {
		return cmp.Or(cmp.Compare(y.Received+y.Sent, x.Received+x.Sent), cmp.Compare(x.Email, y.Email))
	})
	rows := make([]usageBucket, 0, len(hours))
	for _, h := range hours {
		rows = append(rows, h)
	}
	slices.SortFunc(rows, func(x, y usageBucket) int { return cmp.Compare(x.Hour, y.Hour) })
	return usageReport{rows, top[:min(len(top), 10)]}
}
