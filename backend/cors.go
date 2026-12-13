package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

func parseWebOrigins(value string) ([]string, error) {
	var origins []string
	for _, entry := range strings.Split(value, ",") {
		origin := strings.TrimSpace(entry)
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" || strings.Contains(u.Host, "*") || u.User != nil ||
			u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(origin, "#") ||
			(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
			return nil, fmt.Errorf("origine web invalide : %q", origin)
		}
		origins = append(origins, origin)
	}
	return origins, nil
}

// Returning false means the response has already been sent.
func allowAPIOrigin(w http.ResponseWriter, r *http.Request, origins []string) bool {
	w.Header().Add("Vary", "Origin")
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	scheme := "https"
	if r.TLS == nil && (strings.HasPrefix(r.Host, "127.0.0.1:") || strings.HasPrefix(r.Host, "[::1]:") || strings.HasPrefix(r.Host, "localhost:")) {
		scheme = "http"
	}
	if origin == scheme+"://"+r.Host {
		return true
	}
	if !slices.Contains(origins, origin) {
		http.Error(w, "Origine interdite.", http.StatusForbidden)
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
	if r.Method != http.MethodOptions || r.Header.Get("Access-Control-Request-Method") == "" {
		return true
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PATCH, DELETE")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.WriteHeader(http.StatusNoContent)
	return false
}
