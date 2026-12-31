package main

import (
	"strings"
	"testing"
	"time"
)

func TestProfile(t *testing.T) {
	p := `[Interface]
PrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
Address = 10.77.0.2/32, fd77::2/128
DNS = 1.1.1.1

[Peer]
PublicKey = BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=
Endpoint = 192.0.2.1:51820
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 25
`
	if !validProfile(p) {
		t.Fatal("valid profile rejected")
	}
	attached := strings.NewReplacer("10.77.", "10.78.", "fd77", "fd78", ":51820", ":51821").Replace(p)
	if !validProfile(attached) || validProfile(strings.Replace(attached, "fd78", "fd77", 1)) ||
		validProfile(strings.Replace(attached, ":51821", ":65536", 1)) ||
		validProfile(strings.Replace(p, ":51820", ":51821", 1)) {
		t.Fatal("incorrect attached profile subnet or port validation")
	}
	for _, bad := range []string{p + "PostUp = x\n", strings.Replace(p, "DNS", "PreUp = x\nDNS", 1), strings.Replace(p, "192.0.2.1", "127.0.0.1", 1), strings.Replace(p, "::2", "::3", 1), p + p} {
		if validProfile(bad) {
			t.Fatal("accepted invalid profile")
		}
	}
}

func TestHandshake(t *testing.T) {
	now := time.Unix(1800000000, 0)
	stamp := uint64(134444736000000000)
	if !recentHandshake(stamp, now) || recentHandshake(0, now) || recentHandshake(stamp, now.Add(4*time.Minute)) || recentHandshake(stamp+1, now) {
		t.Fatal("unexpected handshake freshness")
	}
}
