package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const linodeCityPrefix = "linode-"

var previousLinodeCities = map[string]string{
	"fr-par": "linode-fr-paris",
	"gb-lon": "linode-gb-london",
	"us-iad": "linode-us-washington-dc",
}

var linodeCityLabels = map[string]string{
	"linode-gb-london": "Londres", "linode-us-washington-dc": "Washington DC",
	"linode-it-milan": "Milan",
}

type linodeCatalogSnapshot struct {
	locations []Location
	prices    locationPrices
	network   vpnNetwork
}

type linodeCatalogCache struct {
	mu        sync.Mutex
	snapshot  *linodeCatalogSnapshot
	plan      string
	fetchedAt time.Time
	retryAt   time.Time
	lastError error
}

var linodeCatalog = &linodeCatalogCache{}

func (c *linodeCatalogCache) get() (*linodeCatalogSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	plan := linodePlan()
	if plan != c.plan {
		c.plan, c.snapshot, c.retryAt = plan, nil, time.Time{}
	}
	if now.Before(c.retryAt) {
		if c.snapshot != nil && now.Sub(c.fetchedAt) < time.Hour {
			return c.snapshot, nil
		}
		return nil, c.lastError
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snapshot, err := fetchLinodeCatalog(ctx, plan)
	now = time.Now()
	if err == nil {
		c.snapshot, c.fetchedAt = snapshot, now
		c.retryAt, c.lastError = now.Add(10*time.Minute), nil
		return snapshot, nil
	}
	c.retryAt, c.lastError = now.Add(30*time.Second), err
	var limited *linodeRateLimitError
	if errors.As(err, &limited) && limited.until.After(c.retryAt) {
		c.retryAt = limited.until
	}
	if c.snapshot != nil && now.Sub(c.fetchedAt) < time.Hour {
		return c.snapshot, nil
	}
	return nil, err
}

type linodeCatalogRegion struct {
	ID, Label, Country, Status string
	Capabilities               []string
	SiteType                   string `json:"site_type"`
}

type linodeAvailability struct {
	Region, Plan string
	Available    bool
}

type linodeRate struct {
	Hourly, Monthly float64
}

type linodeTypePrice struct {
	Price        linodeRate
	TransferGB   float64 `json:"transfer"`
	OutboundMbps int     `json:"network_out"`
	RegionPrices []struct {
		ID string
		linodeRate
	} `json:"region_prices"`
}

func linodeCatalogPages[T any](ctx context.Context, path, filter string) ([]T, error) {
	var all []T
	for page := 1; ; page++ {
		var result struct {
			Data  []T
			Pages int
		}
		err := requestLinode(ctx, linodeList, false, http.MethodGet,
			path+"?page_size=500&page="+strconv.Itoa(page), nil, &result, filter)
		if err != nil {
			return nil, err
		}
		if result.Data == nil {
			return nil, fmt.Errorf("Catalogue Linode incomplet pour %s.", path)
		}
		all = append(all, result.Data...)
		if page >= result.Pages {
			return all, nil
		}
	}
}

func fetchLinodeCatalog(ctx context.Context, plan string) (*linodeCatalogSnapshot, error) {
	regions, err := linodeCatalogPages[linodeCatalogRegion](ctx, "/regions", "")
	if err != nil {
		return nil, err
	}
	filter, _ := json.Marshal(map[string]string{"plan": plan})
	availability, err := linodeCatalogPages[linodeAvailability](ctx, "/regions/availability", string(filter))
	if err != nil {
		return nil, err
	}
	var price linodeTypePrice
	if err := requestLinode(ctx, linodeStandard, false, http.MethodGet,
		"/linode/types/"+url.PathEscape(plan), nil, &price, ""); err != nil {
		return nil, err
	}
	return buildLinodeCatalog(regions, availability, plan, price), nil
}

var linodeSiteSuffix = regexp.MustCompile(`(?i) (?:[0-9]+|expansion)$`)
var linodeCitySeparator = regexp.MustCompile(`[^a-z0-9]+`)

func linodeCity(region linodeCatalogRegion) Location {
	country := strings.ToUpper(region.Country)
	city, subdivision, _ := strings.Cut(region.Label, ",")
	city = linodeSiteSuffix.ReplaceAllString(strings.TrimSpace(city), "")
	if country == "US" && strings.TrimSpace(subdivision) != "" {
		city += " " + strings.TrimSpace(subdivision)
	}
	slug := strings.Trim(linodeCitySeparator.ReplaceAllString(strings.ToLower(city), "-"), "-")
	id := linodeCityPrefix + strings.ToLower(country) + "-" + slug
	if label := linodeCityLabels[id]; label != "" {
		city = label
	}
	return Location{ID: id, Name: city, Provider: "linode", Region: region.ID, Country: country}
}

func buildLinodeCatalog(regions []linodeCatalogRegion, availability []linodeAvailability, plan string, price linodeTypePrice) *linodeCatalogSnapshot {
	available := make(map[string]bool)
	for _, entry := range availability {
		if entry.Plan == plan && entry.Available {
			available[entry.Region] = true
		}
	}
	rates := make(map[string]linodeRate)
	for _, rate := range price.RegionPrices {
		rates[rate.ID] = rate.linodeRate
	}
	prices := locationPrices{Currency: "USD", Hourly: make(map[string]float64)}
	cities := make(map[string]Location)
	for _, region := range regions {
		if !available[region.ID] || region.Status != "ok" || region.SiteType != "core" ||
			!slices.Contains(region.Capabilities, "Linodes") || !slices.Contains(region.Capabilities, "Metadata") ||
			region.Label == "" || len(region.Country) != 2 {
			continue
		}
		rate, regional := rates[region.ID]
		if !regional {
			rate = price.Price
		}
		if rate.Hourly <= 0 {
			continue
		}
		city := linodeCity(region)
		city.HourlyUSD, city.MonthlyUSD = rate.Hourly, rate.Monthly
		previous, found := cities[city.ID]
		if !found || rate.Hourly < prices.Hourly[city.ID] || (rate.Hourly == prices.Hourly[city.ID] && city.Region < previous.Region) {
			cities[city.ID], prices.Hourly[city.ID] = city, rate.Hourly
		}
	}
	locations := make([]Location, 0, len(cities))
	for _, city := range cities {
		locations = append(locations, city)
	}
	slices.SortFunc(locations, func(a, b Location) int { return strings.Compare(a.Name, b.Name) })
	return &linodeCatalogSnapshot{locations: locations, prices: prices, network: vpnNetwork{
		Plan: plan, OutboundMbps: price.OutboundMbps, TransferGB: price.TransferGB,
	}}
}

func linodeLocationPrices() (locationPrices, error) {
	catalog, err := linodeCatalog.get()
	if err != nil {
		return locationPrices{}, err
	}
	return catalog.prices, nil
}
