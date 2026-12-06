package clientip

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestKey(t *testing.T) {
	for _, tc := range []struct {
		name       string
		remote     string
		header     string
		trustCF    bool
		wantResult string
	}{
		{"trusted header wins", "10.0.0.1:4000", "203.0.113.10", true, "203.0.113.10"},
		{"untrusted header is ignored", "10.0.0.1:4000", "203.0.113.10", false, "10.0.0.1"},
		{"bad trusted header falls back to the peer", "10.0.0.1:4000", "not-an-ip", true, "10.0.0.1"},
		{"IPv4-mapped IPv6 equals IPv4", "[::ffff:192.0.2.7]:80", "", false, "192.0.2.7"},
		{"IPv6 callers group by /64", "[2001:db8:1:2:aaaa:bbbb:cccc:dddd]:80", "", false, "2001:db8:1:2::/64"},
		{"same /64 shares one key", "[2001:db8:1:2:1::9]:80", "", false, "2001:db8:1:2::/64"},
		{"peer without a port", "192.0.2.9", "", false, "192.0.2.9"},
		{"unparsable peer is returned raw", "pipe", "", false, "pipe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.remote
			if tc.header != "" {
				r.Header.Set("CF-Connecting-IP", tc.header)
			}
			if got := Key(r, tc.trustCF); got != tc.wantResult {
				t.Fatalf("Key = %q, want %q", got, tc.wantResult)
			}
		})
	}
}
