// Package clientip derives a rate-limit key for the network source of a request.
package clientip

import (
	"net/http"
	"net/netip"
	"strings"
)

// Key returns a canonical key for the visitor's address, or "" when the address is unknown.
// With trustForwarded the leftmost X-Forwarded-For entry is the visitor, as the edge proxy
// that fronts the API sets it. That is correct only when every request reaches the API through
// proxies that overwrite the header. A caller that reaches the API directly can spoof it, so
// the key limits fair use, not a determined attacker. Without trustForwarded no peer address
// is used: behind a proxy it names the proxy and would put every visitor in one bucket.
// IPv6 visitors are grouped by /64, because a single host there owns every address in its prefix.
func Key(r *http.Request, trustForwarded bool) string {
	if !trustForwarded {
		return ""
	}
	first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
	addr, err := netip.ParseAddr(strings.TrimSpace(first))
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}
