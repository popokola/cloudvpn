package main

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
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
	Bandwidth    float64
	Storage      string `json:"storage_type"`
	OnDemand     bool   `json:"deploy_ondemand"`
	Locations    []string
	LocationCost map[string]vultrRates `json:"location_cost"`
	vultrRates
}

type vultrOffer struct {
	Plan       string  `json:"plan"`
	Hourly     float64 `json:"hourly_usd"`
	Monthly    float64 `json:"monthly_usd"`
	TransferGB float64 `json:"transfer_gb,omitempty"`
}

type vultrOptions struct {
	BudgetCents int        `json:"budget_cents"`
	Preferred   vultrOffer `json:"preferred,omitzero"`
	Cheapest    vultrOffer `json:"cheapest,omitzero"`
}

func (offer vultrOffer) estimate(hours int64) float64 {
	return math.Round(offer.Hourly*float64(hours)*1e6) / 1e6
}

func (offer vultrOffer) withinBudget(hours int64, cents int) bool {
	return offer.Plan != "" && offer.estimate(hours)*100 <= float64(cents)+1e-8
}

func (options vultrOptions) selectOffer(hours int64) vultrOffer {
	if options.Preferred.withinBudget(hours, options.BudgetCents) {
		return options.Preferred
	}
	return options.Cheapest
}

func (p vultrPlan) offer(region string, policy vultrPolicy) (vultrOffer, bool) {
	vx1 := p.ID == "vx1-c-2c-4g-120s" || p.ID == "vx1-g-2c-8g-120s"
	if !p.OnDemand || (!vx1 && p.Type != "vc2" && p.ID != policy.PreferredPlan) ||
		(p.Storage != "local_storage" && p.Storage != "local_and_block_storage") ||
		strings.Contains(p.ID, "-v6") || strings.Contains(p.ID, "-free") {
		return vultrOffer{}, false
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
		return vultrOffer{}, false
	}
	return vultrOffer{Plan: p.ID, Hourly: *hourly, Monthly: *monthly, TransferGB: p.Bandwidth}, true
}

type vultrCatalogCache struct {
	mu      sync.Mutex
	plans   []vultrPlan
	expires time.Time
}

// Preview requests share the cached catalog. Creation fetches a fresh catalog independently.
func (cache *vultrCatalogCache) get() ([]vultrPlan, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if time.Now().Before(cache.expires) {
		return cache.plans, nil
	}
	plans, err := fetchVultrCatalog()
	if err != nil {
		return nil, err
	}
	cache.plans = plans
	cache.expires = time.Now().Add(time.Hour)
	return plans, nil
}

func fetchVultrCatalog() ([]vultrPlan, error) {
	var plans []vultrPlan
	query := url.Values{"type": {"all"}, "per_page": {"500"}}
	seen := make(map[string]bool)
	for {
		var catalog struct {
			Plans []vultrPlan
			Meta  struct{ Links struct{ Next string } }
		}
		if err := api("vultr", http.MethodGet, "/plans?"+query.Encode(), nil, &catalog); err != nil {
			return nil, err
		}
		if catalog.Plans == nil {
			return nil, fmt.Errorf("Vultr : réponse du catalogue sans liste de plans")
		}
		plans = append(plans, catalog.Plans...)
		next := catalog.Meta.Links.Next
		if next == "" {
			return plans, nil
		}
		if seen[next] {
			return nil, fmt.Errorf("Vultr : pagination du catalogue de plans invalide")
		}
		seen[next] = true
		query.Set("cursor", next)
	}
}

func availableVultrOptions(region string, policy vultrPolicy, catalog func() ([]vultrPlan, error)) (vultrOptions, error) {
	var availability struct {
		Plans []string `json:"available_plans"`
	}
	if err := api("vultr", http.MethodGet, "/regions/"+url.PathEscape(region)+"/availability", nil, &availability); err != nil {
		return vultrOptions{}, err
	}
	if availability.Plans == nil {
		return vultrOptions{}, fmt.Errorf("Vultr : réponse de disponibilité sans liste de plans")
	}
	options := vultrOptions{BudgetCents: policy.BudgetCents}
	if len(availability.Plans) == 0 {
		return options, nil
	}
	plans, err := catalog()
	if err != nil {
		return vultrOptions{}, err
	}
	for _, plan := range plans {
		if !slices.Contains(availability.Plans, plan.ID) {
			continue
		}
		candidate, eligible := plan.offer(region, policy)
		if !eligible {
			continue
		}
		if candidate.Plan == policy.PreferredPlan {
			options.Preferred = candidate
		}
		best := options.Cheapest
		if best.Plan == "" || candidate.Hourly < best.Hourly ||
			(candidate.Hourly == best.Hourly && (candidate.Monthly < best.Monthly ||
				(candidate.Monthly == best.Monthly && candidate.Plan < best.Plan))) {
			options.Cheapest = candidate
		}
	}
	return options, nil
}

func (a *dashboard) vultrOffers(w http.ResponseWriter, r *http.Request, _ account) {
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
		options, err := availableVultrOptions(location.Region, policy, a.vultrCatalog.get)
		if err != nil {
			log.Print(err)
			http.Error(w, "Impossible de vérifier les offres Vultr. Réessaie dans un instant.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		reply(w, options)
		return
	}
	http.Error(w, "Destination Vultr inconnue.", http.StatusBadRequest)
}
