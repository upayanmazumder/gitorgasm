package clientip

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestKey(t *testing.T) {
	for _, tc := range []struct {
		name      string
		forwarded string
		trust     bool
		want      string
	}{
		{"leftmost entry is the visitor", "203.0.113.10, 198.51.100.7, 172.16.0.1", true, "203.0.113.10"},
		{"single entry", " 203.0.113.10 ", true, "203.0.113.10"},
		{"untrusted header is ignored", "203.0.113.10", false, ""},
		{"missing header", "", true, ""},
		{"unparsable entry", "not-an-ip, 203.0.113.10", true, ""},
		{"IPv4-mapped IPv6 equals IPv4", "::ffff:192.0.2.7", true, "192.0.2.7"},
		{"IPv6 visitors group by /64", "2001:db8:1:2:aaaa:bbbb:cccc:dddd", true, "2001:db8:1:2::/64"},
		{"same /64 shares one key", "2001:db8:1:2:1::9", true, "2001:db8:1:2::/64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = "10.0.0.1:4000"
			if tc.forwarded != "" {
				r.Header.Set("X-Forwarded-For", tc.forwarded)
			}
			if got := Key(r, tc.trust); got != tc.want {
				t.Fatalf("Key = %q, want %q", got, tc.want)
			}
		})
	}
}
