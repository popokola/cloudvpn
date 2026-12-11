package main

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
)

type locationPrices struct {
	Currency string             `json:"currency"`
	Hourly   map[string]float64 `json:"hourly"`
}

func (a *dashboard) vultrLocationPrices() (locationPrices, error) {
	prices := locationPrices{Currency: "USD", Hourly: make(map[string]float64)}
	plans, err := a.vultrCatalog.get()
	if err != nil {
		return prices, err
	}
	a.mu.Lock()
	policy := a.vultrPolicyLocked()
	a.mu.Unlock()
	for _, location := range locations {
		if location.Provider != "vultr" {
			continue
		}
		for _, plan := range plans {
			if !slices.Contains(plan.Locations, location.Region) {
				continue
			}
			offer, eligible := plan.offer(location.Region, policy)
			if !eligible {
				continue
			}
			if previous, found := prices.Hourly[location.ID]; !found || offer.Hourly < previous {
				prices.Hourly[location.ID] = offer.Hourly
			}
		}
	}
	return prices, nil
}

func hetznerLocationPrices() (locationPrices, error) {
	type hourlyRate struct {
		Location string
		Hourly   struct{ Gross string } `json:"price_hourly"`
	}
	var catalog struct {
		Pricing struct {
			Currency    string
			ServerTypes []struct {
				Name   string
				Prices []hourlyRate
			} `json:"server_types"`
			PrimaryIPs []struct {
				Type   string
				Prices []hourlyRate
			} `json:"primary_ips"`
		}
	}
	if err := api("hetzner", http.MethodGet, "/pricing", nil, &catalog); err != nil {
		return locationPrices{}, err
	}
	if currency := catalog.Pricing.Currency; len(currency) != 3 {
		return locationPrices{}, fmt.Errorf("Hetzner : devise du catalogue absente ou invalide")
	}
	prices := locationPrices{Currency: catalog.Pricing.Currency, Hourly: make(map[string]float64)}
	ipPrices := make(map[string]float64)
	for _, ip := range catalog.Pricing.PrimaryIPs {
		if ip.Type == "ipv4" {
			for _, rate := range ip.Prices {
				if hourly, err := strconv.ParseFloat(rate.Hourly.Gross, 64); err == nil && hourly >= 0 && !math.IsInf(hourly, 0) {
					ipPrices[rate.Location] = hourly
				}
			}
		}
	}
	name := env("HCLOUD_SERVER_TYPE", "cx23")
	for _, server := range catalog.Pricing.ServerTypes {
		if server.Name != name {
			continue
		}
		for _, rate := range server.Prices {
			ip, found := ipPrices[rate.Location]
			if hourly, err := strconv.ParseFloat(rate.Hourly.Gross, 64); found && err == nil && hourly > 0 && !math.IsInf(hourly+ip, 0) {
				prices.Hourly[rate.Location] = math.Round((hourly+ip)*1e9) / 1e9
			}
		}
		break
	}
	return prices, nil
}

func (a *dashboard) listLocationPrices(w http.ResponseWriter, r *http.Request, _ account) {
	var (
		prices locationPrices
		err    error
	)
	switch r.URL.Query().Get("provider") {
	case "vultr":
		prices, err = a.vultrLocationPrices()
	case "hetzner":
		prices, err = hetznerLocationPrices()
	case "linode":
		prices, err = linodeLocationPrices()
	default:
		http.Error(w, "Fournisseur inconnu.", http.StatusBadRequest)
		return
	}
	if err != nil {
		log.Print(err)
		http.Error(w, "Les tarifs du fournisseur sont indisponibles.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, prices)
}
