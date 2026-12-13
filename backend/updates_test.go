package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDesktopUpdates(t *testing.T) {
	var calls atomic.Int32
	digest := strings.Repeat("a", 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprintf(w, `{"tag_name":"v0.1.3","assets":[
 {"name":"CloudVPN-Setup-x64.exe","digest":"sha256:%s","browser_download_url":"https://example.org"},
 {"name":"CloudVPN-macOS-arm64-preview.zip","digest":"sha256:%s"}]}`, digest, digest)
	}))
	defer server.Close()
	handler := desktopUpdates(server.URL)
	for _, tc := range []struct {
		query, file string
		preview     bool
	}{
		{"platform=windows&arch=x64", "CloudVPN-Setup-x64.exe", false},
		{"platform=macos&arch=arm64", "CloudVPN-macOS-arm64-preview.zip", true},
	} {
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("GET", "/api/updates?"+tc.query, nil))
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		wantURL := "https://github.com/popokola/cloudvpn/releases/download/v0.1.3/" + tc.file
		if w.Code != 200 || body["version"] != "0.1.3" || body["preview"] != tc.preview ||
			body["sha256"] != digest || body["downloadUrl"] != wantURL {
			t.Fatal(body)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("expected one shared request")
	}
}

func TestDesktopUpdatesUnavailable(t *testing.T) {
	validAssets := `"assets":[{"name":"CloudVPN-Setup-x64.exe","digest":"sha256:` + strings.Repeat("a", 64) + `"}]`
	for _, body := range []string{
		`{"tag_name":"v0.1.3","assets":[]}`,
		`{"tag_name":"v0.1.3","assets":[{"name":"CloudVPN-Setup-x64.exe","digest":"invalid"}]}`,
		`{"tag_name":"v0.1.3","prerelease":true,` + validAssets + `}`,
		`{"tag_name":"v0.1.3","draft":true,` + validAssets + `}`,
		`{"tag_name":"../other",` + validAssets + `}`,
		"invalid",
	} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			fmt.Fprint(w, body)
		}))
		handler := desktopUpdates(server.URL)
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("GET", "/api/updates?platform=windows&arch=arm64", nil))
		if w.Code != 400 || calls.Load() != 0 {
			t.Fatal("unsupported target")
		}
		for range 2 {
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest("GET", "/api/updates?platform=windows&arch=x64", nil))
			if w.Code != 503 {
				t.Fatal(w.Code)
			}
		}
		server.Close()
		if calls.Load() != 1 {
			t.Fatal("expected cached failure")
		}
	}
}

func TestUpdatesLimit(t *testing.T) {
	h := (&dashboard{host: "example.org"}).handler()
	request := func(ip string, status int) {
		t.Helper()
		r := httptest.NewRequest("GET", "https://example.org/api/updates?platform=unknown", nil)
		r.RemoteAddr = ip + ":1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || (status == 429 && w.Header().Get("Retry-After") == "") {
			t.Fatal(w.Code, w.Header())
		}
	}
	for range 10 {
		request("192.0.2.1", 400)
	}
	request("192.0.2.1", 429)
	request("192.0.2.2", 400)
}
