package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const latestDesktopRelease = "https://api.github.com/repos/popokola/cloudvpn/releases/latest"

var desktopTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
var githubDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

type desktopRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name   string `json:"name"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

func fetchDesktopRelease(endpoint string) (*desktopRelease, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(endpoint)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub: %s", resp.Status)
	}
	var release desktopRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return nil, err
	}
	if release.Draft || release.Prerelease || !desktopTag.MatchString(release.Tag) {
		return nil, fmt.Errorf("invalid desktop release")
	}
	return &release, nil
}

func desktopUpdates(endpoint string) http.HandlerFunc {
	// Share one GitHub request across both platforms, including during outages.
	var mu sync.Mutex
	var cached *desktopRelease
	var refresh time.Time
	latest := func() *desktopRelease {
		mu.Lock()
		defer mu.Unlock()
		if time.Now().After(refresh) {
			release, err := fetchDesktopRelease(endpoint)
			if err != nil {
				cached = nil
				refresh = time.Now().Add(2 * time.Minute)
			} else {
				cached = release
				refresh = time.Now().Add(5 * time.Minute)
			}
		}
		return cached
	}
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		platform, arch := q.Get("platform"), q.Get("arch")
		var filename string
		switch {
		case platform == "windows" && arch == "x64":
			filename = "CloudVPN-Setup-x64.exe"
		case platform == "macos" && arch == "arm64":
			filename = "CloudVPN-macOS-arm64-preview.zip"
		default:
			http.Error(w, "Plateforme ou architecture inconnue.", http.StatusBadRequest)
			return
		}
		release := latest()
		if release != nil {
			for _, asset := range release.Assets {
				if asset.Name == filename && githubDigest.MatchString(asset.Digest) {
					reply(w, map[string]any{
						"platform": platform, "arch": arch,
						"version":     strings.TrimPrefix(release.Tag, "v"),
						"preview":     platform == "macos",
						"downloadUrl": "https://github.com/popokola/cloudvpn/releases/download/" + release.Tag + "/" + filename,
						"sha256":      strings.TrimPrefix(asset.Digest, "sha256:"),
					})
					return
				}
			}
		}
		http.Error(w, "Version indisponible.", http.StatusServiceUnavailable)
	}
}
