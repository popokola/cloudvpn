package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLocationPricesUseProviderCatalogs(t *testing.T) {
	a, owner, _, _ := testDashboard(t)
	t.Setenv("VULTR_API_KEY", "test")
	t.Setenv("HCLOUD_TOKEN", "test")
	t.Setenv("HCLOUD_SERVER_TYPE", "cx23")
	old := client
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/v2/plans":
			body = `{"plans":[
				{"id":"vc2-standard","type":"vc2","storage_type":"local_storage","deploy_ondemand":true,"locations":["ams","nrt"],"hourly_cost":0.007,"monthly_cost":5},
				{"id":"vc2-local","type":"vc2","storage_type":"local_storage","deploy_ondemand":true,"locations":["ams"],"hourly_cost":0.009,"monthly_cost":6,"location_cost":{"ams":{"hourly_cost":0.006}}}
			]}`
		case "/v1/pricing":
			body = `{"pricing":{"currency":"EUR","server_types":[{"name":"cx23","prices":[{"location":"fsn1","price_hourly":{"gross":"0.008"}},{"location":"hel1","price_hourly":{"gross":"0.009"}}]}],"primary_ips":[{"type":"ipv4","prices":[{"location":"fsn1","price_hourly":{"gross":"0.001"}}]}]}}`
		default:
			t.Errorf("unexpected provider request: %s %s", r.Method, r.URL.Path)
			return &http.Response{StatusCode: 500, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	t.Cleanup(func() { client = old })

	readPrices := func(provider string) locationPrices {
		t.Helper()
		w := dashboardRequest(a, owner.ID, "GET", "/api/location-prices?provider="+provider, "")
		var prices locationPrices
		if err := json.Unmarshal(w.Body.Bytes(), &prices); w.Code != 200 || err != nil {
			t.Fatalf("%s prices: %d %s (%v)", provider, w.Code, w.Body, err)
		}
		return prices
	}
	vultr := readPrices("vultr")
	if vultr.Currency != "USD" || len(vultr.Hourly) != 2 || vultr.Hourly["ams"] != 0.006 || vultr.Hourly["nrt"] != 0.007 {
		t.Fatalf("unexpected Vultr prices: %+v", vultr)
	}
	hetzner := readPrices("hetzner")
	if hetzner.Currency != "EUR" || len(hetzner.Hourly) != 1 || hetzner.Hourly["fsn1"] != 0.009 {
		t.Fatalf("unexpected Hetzner prices: %+v", hetzner)
	}
}
