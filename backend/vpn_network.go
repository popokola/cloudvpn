package main

import (
	"log"
	"net/http"
	"net/url"
)

type vpnNetwork struct {
	Plan          string  `json:"plan"`
	OutboundMbps  int     `json:"outbound_mbps,omitempty"`
	TransferGB    float64 `json:"transfer_gb,omitempty"`
	TransferBytes int64   `json:"transfer_bytes,omitempty"`
}

func hetznerVPNNetwork(region string) (vpnNetwork, error) {
	network := vpnNetwork{Plan: env("HCLOUD_SERVER_TYPE", "cx23")}
	var catalog struct {
		Types []struct {
			Name   string
			Prices []struct {
				Location        string
				IncludedTraffic int64 `json:"included_traffic"`
			}
		} `json:"server_types"`
	}
	if err := api("hetzner", http.MethodGet, "/server_types?name="+url.QueryEscape(network.Plan), nil, &catalog); err != nil {
		return vpnNetwork{}, err
	}
	for _, server := range catalog.Types {
		if server.Name != network.Plan {
			continue
		}
		for _, price := range server.Prices {
			if price.Location == region {
				network.TransferBytes = price.IncludedTraffic
				return network, nil
			}
		}
	}
	return network, nil
}

func vpnNetworkDetails(w http.ResponseWriter, r *http.Request, _ account) {
	query := r.URL.Query()
	var network vpnNetwork
	var err error
	switch query.Get("provider") {
	case "linode":
		var catalog *linodeCatalogSnapshot
		catalog, err = linodeCatalog.get()
		if err == nil {
			network = catalog.network
		}
	case "hetzner":
		network, err = hetznerVPNNetwork(query.Get("region"))
	default:
		http.Error(w, "Fournisseur inconnu.", http.StatusBadRequest)
		return
	}
	if err != nil {
		log.Print(err)
		http.Error(w, "Les données réseau du fournisseur sont indisponibles.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, network)
}
