package push

import (
	"net/url"
	"slices"
	"strings"
)

// MaxEndpoint is the longest subscription endpoint the API stores.
const MaxEndpoint = 1024

// services are the browser push services the worker may POST to. A subscription elsewhere would
// turn the worker into a request proxy into other networks.
var services = []string{
	"fcm.googleapis.com", "android.googleapis.com", // Chrome and Chromium-based browsers
	"push.services.mozilla.com", // Firefox (updates.push.services.mozilla.com)
	"notify.windows.com",        // Edge (*.notify.windows.com)
	"push.apple.com",            // Safari (web.push.apple.com)
}

// ServiceEndpoint reports whether raw is an HTTPS URL on a known browser push service, with no
// credentials and no explicit port.
func ServiceEndpoint(raw string) bool {
	if len(raw) > MaxEndpoint {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return slices.ContainsFunc(services, func(s string) bool { return host == s || strings.HasSuffix(host, "."+s) })
}
