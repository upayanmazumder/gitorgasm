package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

// ErrInvalidLink reports a next link that cannot be read as a whole, leaves the API host, or repeats a page.
var ErrInvalidLink = errors.New("invalid Link header")

// ErrNullPage reports a list page whose body is a JSON null instead of an array.
var ErrNullPage = errors.New("null page")

// nextLink returns the one rel=next target among every Link field (RFC 8288 section 3).
// A malformed field, or two different next targets, is an error rather than a last page.
func nextLink(fields []string) (string, error) {
	next := ""
	for _, field := range fields {
		links, err := parseLinks(field)
		if err != nil {
			return "", err
		}
		for _, l := range links {
			if !l.next {
				continue
			}
			if next != "" && next != l.target {
				return "", ErrInvalidLink
			}
			next = l.target
		}
	}
	return next, nil
}

type link struct {
	target string
	next   bool
}

// parseLinks reads one field: #( "<" URI-Reference ">" *( OWS ";" OWS link-param ) ).
func parseLinks(s string) ([]link, error) {
	var out []link
	i := 0
	for {
		i = skipOWS(s, i)
		for i < len(s) && s[i] == ',' {
			i = skipOWS(s, i+1)
		}
		if i == len(s) {
			return out, nil
		}
		if s[i] != '<' {
			return nil, ErrInvalidLink
		}
		end := strings.IndexByte(s[i+1:], '>')
		if end < 0 {
			return nil, ErrInvalidLink
		}
		l := link{target: s[i+1 : i+1+end]}
		if l.target == "" || strings.ContainsAny(l.target, "< \t") {
			return nil, ErrInvalidLink
		}
		i += end + 2
		relSeen := false
		for {
			i = skipOWS(s, i)
			if i == len(s) || s[i] == ',' {
				break
			}
			if s[i] != ';' {
				return nil, ErrInvalidLink
			}
			name, value, j, err := linkParam(s, skipOWS(s, i+1))
			if err != nil {
				return nil, err
			}
			i = j
			// Only the first rel parameter counts; relation types are case-insensitive.
			if strings.EqualFold(name, "rel") && !relSeen {
				relSeen = true
				// A rel with no relation type, like a link with no rel, cannot be read as a last page.
				if strings.TrimSpace(value) == "" {
					return nil, ErrInvalidLink
				}
				for rel := range strings.FieldsSeq(value) {
					l.next = l.next || strings.EqualFold(rel, "next")
				}
			}
		}
		if !relSeen {
			return nil, ErrInvalidLink
		}
		out = append(out, l)
	}
}

// linkParam reads token BWS [ "=" BWS ( token / quoted-string ) ] starting at i.
func linkParam(s string, i int) (name, value string, next int, err error) {
	start := i
	for i < len(s) && isTokenChar(s[i]) {
		i++
	}
	if i == start {
		return "", "", 0, ErrInvalidLink
	}
	name = s[start:i]
	i = skipOWS(s, i)
	if i == len(s) || s[i] != '=' {
		return name, "", i, nil
	}
	i = skipOWS(s, i+1)
	if i < len(s) && s[i] == '"' {
		var b strings.Builder
		for i++; i < len(s); i++ {
			switch s[i] {
			case '\\':
				if i+1 == len(s) {
					return "", "", 0, ErrInvalidLink
				}
				i++
				b.WriteByte(s[i])
			case '"':
				return name, b.String(), i + 1, nil
			default:
				b.WriteByte(s[i])
			}
		}
		return "", "", 0, ErrInvalidLink
	}
	start = i
	for i < len(s) && isTokenChar(s[i]) {
		i++
	}
	if i == start {
		return "", "", 0, ErrInvalidLink
	}
	return name, s[start:i], i, nil
}

func skipOWS(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// isTokenChar reports an RFC 9110 tchar.
func isTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
}

// pageLink reads an operation's next link; a malformed header fails the page instead of ending the list.
func pageLink(op string, hdr http.Header) (string, error) {
	next, err := nextLink(hdr.Values("Link"))
	if err != nil {
		return "", &APIError{Operation: op, Kind: KindTransient, Message: "invalid pagination link", Err: err}
	}
	return next, nil
}

// GetInstallationPage decodes an installation-authenticated GET and returns its next link.
// A token GitHub rejects is minted again once, since it can be revoked before its expiry.
func (c *Client) GetInstallationPage(ctx context.Context, installationID int64, path, operation string, dst any) (string, error) {
	for attempt := 0; ; attempt++ {
		token, err := c.installationToken(ctx, installationID)
		if err != nil {
			return "", credentialFailure(ctx, err)
		}
		req, err := c.newRequest(ctx, http.MethodGet, path, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		hdr, err := c.doInstallation(ctx, installationID, ResourceCore, operation, req, dst, nil)
		if attempt == 0 && IsKind(err, KindUnauthorized) {
			c.forgetToken(installationID, token)
			continue
		}
		if err != nil {
			return "", err
		}
		return pageLink(operation, hdr)
	}
}
