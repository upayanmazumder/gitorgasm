package administration

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxTargets                 = 50
	KindInvite                 = "invite"
	KindTeamMembership         = "team_membership"
	KindOrganizationRole       = "organization_role"
	KindMemberRemoval          = "member_removal"
	KindTeamMemberRemoval      = "team_member_removal"
	KindInvitationCancellation = "invitation_cancellation"
	KindTeamCreate             = "team_create"
	KindTeamUpdate             = "team_update"
	KindTeamDelete             = "team_delete"
	ModePlan                   = "plan"
	ModeExecute                = "execute"
	TargetLogin                = "login"
	TargetInvitation           = "invitation"
	TargetTeam                 = "team"
	RoleMember                 = "member"
	RoleAdmin                  = "admin"
	CodeInvalidRequest         = "invalid_request"
	CodeInvalidLogin           = "invalid_login"
	CodeTooManyTargets         = "too_many_targets"
)

var (
	loginPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)
	teamPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,99}$`)
	keyPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

type Target struct {
	Kind  string `json:"kind"`
	Login string `json:"login,omitempty"`
	ID    int64  `json:"id,omitempty"`
	Slug  string `json:"slug,omitempty"`
	Ref   string `json:"-"`
}

type TeamPayload struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Privacy     *string `json:"privacy,omitempty"`
}

type Request struct {
	Kind     string       `json:"kind"`
	Mode     string       `json:"mode"`
	Targets  []Target     `json:"targets"`
	TeamSlug string       `json:"team_slug,omitempty"`
	Role     string       `json:"role,omitempty"`
	Payload  *TeamPayload `json:"payload,omitempty"`
}

type InputError struct{ Code, Message string }

func (e *InputError) Error() string { return e.Message }
func invalidRequest() error {
	return &InputError{Code: CodeInvalidRequest, Message: "Provide a valid administration action and its required fields."}
}

// strictObject rejects duplicate, unknown and null fields independently at every nesting level.
func strictObject(raw []byte, fields map[string]any) (map[string]bool, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	start, err := dec.Token()
	if err != nil || start != json.Delim('{') {
		return nil, invalidRequest()
	}
	seen := make(map[string]bool, len(fields))
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, invalidRequest()
		}
		name, ok := key.(string)
		out, allowed := fields[name]
		if !ok || !allowed || seen[name] {
			return nil, invalidRequest()
		}
		seen[name] = true
		var value json.RawMessage
		if dec.Decode(&value) != nil || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, invalidRequest()
		}
		if json.Unmarshal(value, out) != nil {
			return nil, invalidRequest()
		}
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') {
		return nil, invalidRequest()
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, invalidRequest()
	}
	return seen, nil
}

// ParseRequest validates the complete v2 intent before authorization or any upstream access.
func ParseRequest(body []byte) (Request, error) {
	var req Request
	if len(body) == 0 || len(body) > 16<<10 || !utf8.Valid(body) {
		return req, invalidRequest()
	}
	var targets []json.RawMessage
	var payload json.RawMessage
	seen, err := strictObject(body, map[string]any{
		"kind": &req.Kind, "mode": &req.Mode, "targets": &targets,
		"team_slug": &req.TeamSlug, "role": &req.Role, "payload": &payload,
	})
	if err != nil || !seen["kind"] || !seen["mode"] || !seen["targets"] || (req.Mode != ModePlan && req.Mode != ModeExecute) {
		return Request{}, invalidRequest()
	}
	if seen["payload"] {
		req.Payload = &TeamPayload{}
		p := req.Payload
		if _, err := strictObject(payload, map[string]any{"name": &p.Name, "description": &p.Description, "privacy": &p.Privacy}); err != nil {
			return Request{}, err
		}
		if p.Name != nil {
			name := strings.TrimSpace(*p.Name)
			if !validText(name, 100, false) || name == "" {
				return Request{}, invalidRequest()
			}
			p.Name = &name
		}
		if p.Description != nil && !validText(*p.Description, 1024, true) {
			return Request{}, invalidRequest()
		}
		if p.Privacy != nil && *p.Privacy != "closed" && *p.Privacy != "secret" {
			return Request{}, invalidRequest()
		}
		// PostgreSQL JSONB renders literal Unicode/HTML, escapes quotes/backslashes/
		// newlines, and adds spaces after colons and commas.
		size, count := 2, 0
		for _, field := range [...]struct {
			key   string
			value *string
		}{{"name", p.Name}, {"description", p.Description}, {"privacy", p.Privacy}} {
			if field.value == nil {
				continue
			}
			if count > 0 {
				size += 2
			}
			count++
			size += len(field.key) + 6 + len(*field.value)
			for _, r := range *field.value {
				if r == '"' || r == '\\' || r == '\n' {
					size++
				}
			}
		}
		if size > 4096 {
			return Request{}, invalidRequest()
		}
	}
	expectedTarget := TargetLogin
	switch req.Kind {
	case KindInvite:
		if seen["team_slug"] || seen["payload"] || (seen["role"] && req.Role != RoleMember) {
			return Request{}, invalidRequest()
		}
		req.Role = RoleMember
	case KindTeamMembership, KindTeamMemberRemoval:
		req.TeamSlug = strings.ToLower(strings.TrimSpace(req.TeamSlug))
		if !teamPattern.MatchString(req.TeamSlug) || seen["payload"] {
			return Request{}, invalidRequest()
		}
		if req.Kind == KindTeamMembership {
			if seen["role"] && req.Role != RoleMember {
				return Request{}, invalidRequest()
			}
			req.Role = RoleMember
		} else if seen["role"] {
			return Request{}, invalidRequest()
		}
	case KindOrganizationRole:
		if seen["team_slug"] || seen["payload"] || (req.Role != RoleMember && req.Role != RoleAdmin) {
			return Request{}, invalidRequest()
		}
	case KindMemberRemoval:
		if seen["team_slug"] || seen["role"] || seen["payload"] {
			return Request{}, invalidRequest()
		}
	case KindInvitationCancellation:
		expectedTarget = TargetInvitation
		if seen["team_slug"] || seen["role"] || seen["payload"] || len(targets) != 1 {
			return Request{}, invalidRequest()
		}
	case KindTeamCreate, KindTeamUpdate, KindTeamDelete:
		expectedTarget = TargetTeam
		if seen["team_slug"] || seen["role"] {
			return Request{}, invalidRequest()
		}
		if req.Kind == KindTeamDelete {
			if seen["payload"] || len(targets) != 1 {
				return Request{}, invalidRequest()
			}
		} else {
			p := req.Payload
			if p == nil || (p.Name == nil && p.Description == nil && p.Privacy == nil) {
				return Request{}, invalidRequest()
			}
			if req.Kind == KindTeamCreate {
				if len(targets) != 0 || p.Name == nil || p.Privacy == nil {
					return Request{}, invalidRequest()
				}
				// A requested name is a durable reference, never a guessed GitHub slug.
				req.Targets = []Target{{Kind: TargetTeam, Ref: *p.Name}}
				return req, nil
			}
			if len(targets) != 1 {
				return Request{}, invalidRequest()
			}
		}
	default:
		return Request{}, invalidRequest()
	}
	if len(targets) == 0 {
		return Request{}, invalidRequest()
	}
	seenTargets := make(map[string]bool, len(targets))
	for _, raw := range targets {
		var target Target
		keys, err := strictObject(raw, map[string]any{"kind": &target.Kind, "login": &target.Login, "id": &target.ID, "slug": &target.Slug})
		if err != nil || target.Kind != expectedTarget {
			return Request{}, invalidRequest()
		}
		switch target.Kind {
		case TargetLogin:
			if !keys["login"] || keys["id"] || keys["slug"] {
				return Request{}, invalidRequest()
			}
			target.Login = strings.TrimPrefix(strings.TrimSpace(target.Login), "@")
			if !loginPattern.MatchString(target.Login) {
				return Request{}, &InputError{Code: CodeInvalidLogin, Message: "Each username must be a safe GitHub username, not a URL or path."}
			}
			target.Ref = strings.ToLower(target.Login)
		case TargetInvitation:
			if !keys["id"] || target.ID <= 0 || keys["login"] || keys["slug"] {
				return Request{}, invalidRequest()
			}
			target.Ref = strconv.FormatInt(target.ID, 10)
		case TargetTeam:
			if !keys["slug"] || keys["login"] || keys["id"] {
				return Request{}, invalidRequest()
			}
			target.Slug = strings.ToLower(strings.TrimSpace(target.Slug))
			if !teamPattern.MatchString(target.Slug) {
				return Request{}, invalidRequest()
			}
			target.Ref = target.Slug
		}
		if seenTargets[target.Ref] {
			continue
		}
		seenTargets[target.Ref] = true
		req.Targets = append(req.Targets, target)
		if len(req.Targets) > MaxTargets {
			return Request{}, &InputError{Code: CodeTooManyTargets, Message: "Choose at most 50 unique GitHub usernames."}
		}
	}
	return req, nil
}

func validText(value string, max int, newline bool) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > max {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) && (!newline || r != '\n') {
			return false
		}
	}
	return true
}

// Fingerprint binds idempotency to canonical mode, target identity and sparse payload.
func (r Request) Fingerprint() []byte {
	type identity struct{ Kind, Ref string }
	canonical := struct {
		Kind, Mode, TeamSlug, Role string
		Targets                    []identity
		Payload                    *TeamPayload
	}{Kind: r.Kind, Mode: r.Mode, TeamSlug: r.TeamSlug, Role: r.Role, Payload: r.Payload}
	for _, target := range r.Targets {
		canonical.Targets = append(canonical.Targets, identity{target.Kind, target.Ref})
	}
	body, _ := json.Marshal(canonical) //nolint:errchkjson // Plain strings and fixed structs always encode.
	sum := sha256.Sum256(body)
	return sum[:]
}

func ParseIdempotencyKey(key string) (string, bool) {
	if !keyPattern.MatchString(key) {
		return "", false
	}
	return strings.ToLower(key), true
}
