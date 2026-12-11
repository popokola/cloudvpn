package main

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

const defaultVultrBudgetCents = 95

type vultrPolicy struct {
	BudgetCents   int
	PreferredPlan string
}

func (p preferences) vultrPolicy() vultrPolicy {
	if p.VultrBudgetCents > 0 {
		return vultrPolicy{p.VultrBudgetCents, p.VultrDefaultPlan}
	}
	legacy, _, _ := strings.Cut(os.Getenv("VULTR_PLAN"), ",")
	return vultrPolicy{defaultVultrBudgetCents, strings.TrimSpace(legacy)}
}

// The dashboard has one protected administrator account.
func (a *dashboard) vultrPolicyLocked() vultrPolicy {
	for _, user := range a.db.Users {
		if user.Admin {
			return user.Preferences.vultrPolicy()
		}
	}
	return preferences{}.vultrPolicy()
}

type vultrRates struct {
	Hourly  *float64 `json:"hourly_cost"`
	Monthly *float64 `json:"monthly_cost"`
}

type vultrPlan struct {
	ID           string
	Type         string
	Storage      string                `json:"storage_type"`
	OnDemand     bool                  `json:"deploy_ondemand"`
	LocationCost map[string]vultrRates `json:"location_cost"`
	vultrRates
}

type vultrQuote struct {
	Plan        string  `json:"plan"`
	Hourly      float64 `json:"hourly_usd"`
	Monthly     float64 `json:"monthly_usd"`
	Estimate    float64 `json:"estimate_usd"`
	BudgetCents int     `json:"budget_cents"`
	Allowed     bool    `json:"allowed"`
}

func (p vultrPlan) quote(region string, hours int64, policy vultrPolicy) (vultrQuote, bool) {
	vx1 := p.ID == "vx1-c-2c-4g-120s" || p.ID == "vx1-g-2c-8g-120s"
	if !p.OnDemand || (!vx1 && p.Type != "vc2" && p.ID != policy.PreferredPlan) ||
		(p.Storage != "local_storage" && p.Storage != "local_and_block_storage") ||
		strings.Contains(p.ID, "-v6") || strings.Contains(p.ID, "-free") {
		return vultrQuote{}, false
	}
	hourly, monthly := p.Hourly, p.Monthly
	local := p.LocationCost[region]
	if local.Hourly != nil {
		hourly = local.Hourly
	}
	if local.Monthly != nil {
		monthly = local.Monthly
	}
	if hourly == nil || monthly == nil || *hourly <= 0 || *monthly <= 0 {
		return vultrQuote{}, false
	}
	estimate := math.Round(*hourly*float64(hours)*1e6) / 1e6
	return vultrQuote{p.ID, *hourly, *monthly, estimate, policy.BudgetCents, estimate*100 <= float64(policy.BudgetCents)+1e-8}, true
}

func quoteVultr(region string, hours int64, policy vultrPolicy) (vultrQuote, error) {
	var availability struct {
		Plans []string `json:"available_plans"`
	}
	if err := api("vultr", http.MethodGet, "/regions/"+url.PathEscape(region)+"/availability", nil, &availability); err != nil {
		return vultrQuote{}, err
	}
	if availability.Plans == nil {
		return vultrQuote{}, fmt.Errorf("Vultr : réponse de disponibilité sans liste de plans")
	}
	best := vultrQuote{BudgetCents: policy.BudgetCents}
	query := url.Values{"type": {"all"}, "per_page": {"500"}}
	seen := make(map[string]bool)
	for len(availability.Plans) > 0 {
		var catalog struct {
			Plans []vultrPlan
			Meta  struct{ Links struct{ Next string } }
		}
		if err := api("vultr", http.MethodGet, "/plans?"+query.Encode(), nil, &catalog); err != nil {
			return vultrQuote{}, err
		}
		for _, plan := range catalog.Plans {
			if !slices.Contains(availability.Plans, plan.ID) {
				continue
			}
			candidate, eligible := plan.quote(region, hours, policy)
			if !eligible {
				continue
			}
			if candidate.Allowed && candidate.Plan == policy.PreferredPlan {
				return candidate, nil
			}
			if best.Plan == "" || candidate.Estimate < best.Estimate ||
				(candidate.Estimate == best.Estimate && (candidate.Monthly < best.Monthly ||
					(candidate.Monthly == best.Monthly && candidate.Plan < best.Plan))) {
				best = candidate
			}
		}
		next := catalog.Meta.Links.Next
		if next == "" {
			break
		}
		if seen[next] {
			return vultrQuote{}, fmt.Errorf("Vultr : pagination du catalogue de plans invalide")
		}
		seen[next] = true
		query.Set("cursor", next)
	}
	return best, nil
}

func (a *dashboard) estimateVultr(w http.ResponseWriter, r *http.Request, u account) {
	hours, err := strconv.ParseInt(r.URL.Query().Get("hours"), 10, 64)
	if err != nil || !validHours(hours, u.Admin) {
		http.Error(w, "Durée du VPS invalide.", http.StatusBadRequest)
		return
	}
	locationID := r.URL.Query().Get("location")
	for _, location := range locations {
		if location.ID != locationID || location.Provider != "vultr" {
			continue
		}
		if err := validateProvider("vultr"); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		a.mu.Lock()
		policy := a.vultrPolicyLocked()
		a.mu.Unlock()
		quote, err := quoteVultr(location.Region, hours, policy)
		if err != nil {
			log.Print(err)
			http.Error(w, "Impossible de vérifier les offres Vultr. Réessaie dans un instant.", http.StatusServiceUnavailable)
			return
		}
		reply(w, quote)
		return
	}
	http.Error(w, "Destination Vultr inconnue.", http.StatusBadRequest)
}
