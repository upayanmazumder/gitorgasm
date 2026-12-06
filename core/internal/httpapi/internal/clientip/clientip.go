// Package clientip derives a stable rate-limit key for the network source of a request.
package clientip

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Key returns a canonical key for the caller's address. With trustCloudflare the
// CF-Connecting-IP header wins, which is correct only when the origin accepts traffic
// from Cloudflare alone. IPv6 callers are grouped by /64, because a single host there
// owns every address in its prefix.
func Key(r *http.Request, trustCloudflare bool) string {
	var host string
	var addr netip.Addr
	var ok bool
	if trustCloudflare {
		host = strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))
		addr, ok = parse(host)
	}
	if !ok {
		host = r.RemoteAddr
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		addr, ok = parse(host)
	}
	if !ok {
		return host
	}
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}

func parse(s string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}
