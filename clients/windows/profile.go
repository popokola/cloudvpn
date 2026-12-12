package main

import (
	"net/netip"
	"regexp"
	"strconv"
	"time"
)

// Only accept the profile emitted by backend.config. In particular, never
// allow wg-quick hooks, extra peers, or caller-selected routes in LocalSystem.
var profilePattern = regexp.MustCompile(`^\[Interface\]
PrivateKey = [a-zA-Z0-9+/]{43}=
Address = 10\.77\.0\.([0-9]{1,3})/32, fd77::([0-9]{1,3})/128
DNS = 1\.1\.1\.1

\[Peer\]
PublicKey = [a-zA-Z0-9+/]{43}=
Endpoint = ([0-9.]+):51820
AllowedIPs = 0\.0\.0\.0/0, ::/0
PersistentKeepalive = 25
$`)

func validProfile(s string) bool {
	fields := profilePattern.FindStringSubmatch(s)
	if fields == nil || fields[1] != fields[2] {
		return false
	}
	slot, _ := strconv.Atoi(fields[1])
	addr, err := netip.ParseAddr(fields[3])
	return slot >= 2 && slot <= 254 && err == nil && addr.Is4() && addr.IsGlobalUnicast() && !addr.IsPrivate()
}

// WireGuardNT reports FILETIME ticks (100 ns since 1601). A zero value
// means no handshake and would overflow if converted directly to Unix nanos.
func recentHandshake(ticks uint64, now time.Time) bool {
	const epoch = 116444736000000000
	if ticks <= epoch {
		return false
	}
	current := uint64(now.UnixNano()/100) + epoch
	return ticks <= current && current-ticks < uint64(3*time.Minute/100)
}
