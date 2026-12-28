// Source: docklet-next/docs/design/identity.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original host check for requests that sign in without a credential.

package auth

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"

	usertypes "github.com/florianfinn/docklet-next/types/user"
)

// Public DNS cannot hand out names below these suffixes, so a foreign page cannot use one of them.
var localNameSuffixes = []string{".localhost", ".local", ".lan", ".home.arpa", ".internal"}

// browserHostAllowedInternal reports whether a request without a credential may act as the
// administrator in none mode. A foreign page can point its own name at the hub (DNS rebinding); its
// requests then carry that name as Host. The hub's own names are the APP_URL host, IP addresses,
// single-label names and names below a local suffix.
func browserHostAllowedInternal(host, appURL string) bool {
	name := strings.ToLower(strings.TrimSuffix(hostNameInternal(host), "."))
	if name == "" {
		return false
	}
	if _, err := netip.ParseAddr(name); err == nil || !strings.Contains(name, ".") {
		return true
	}
	if parsed, err := url.Parse(appURL); err == nil && strings.EqualFold(parsed.Hostname(), name) {
		return true
	}
	for _, suffix := range localNameSuffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

var errNoneHost = errors.New(string(usertypes.AccessHostNotAllowed))

func hostNameInternal(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		return name
	}
	return strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
}
