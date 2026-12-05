package administration

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestParseRequestCanonicalizesTypedTargets(t *testing.T) {
	first := `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":" @Octo-Cat "},{"kind":"login","login":"octo-cat"},{"kind":"login","login":"@MONA_shortcode"},{"kind":"login","login":"hubot"}]}`
	req, err := ParseRequest([]byte(first))
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Targets) != 3 || req.Targets[0].Login != "Octo-Cat" || req.Targets[0].Ref != "octo-cat" || req.Targets[1].Login != "MONA_shortcode" || req.Role != RoleMember {
		t.Fatalf("canonical request: %+v", req)
	}
	again, err := ParseRequest([]byte(`{"targets":[{"login":"octo-cat","kind":"login"},{"kind":"login","login":"mona_shortcode"},{"kind":"login","login":"HUBOT"}],"role":"member","mode":"execute","kind":"invite"}`))
	if err != nil || !bytes.Equal(req.Fingerprint(), again.Fingerprint()) {
		t.Fatalf("equivalent request changed fingerprint: %v", err)
	}
	for name, body := range map[string]string{
		"mode":  strings.Replace(first, `"execute"`, `"plan"`, 1),
		"order": `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"hubot"},{"kind":"login","login":"Octo-Cat"}]}`,
		"kind":  `{"kind":"team_membership","mode":"execute","team_slug":"Core","targets":[{"kind":"login","login":"Octo-Cat"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			other, err := ParseRequest([]byte(body))
			if err != nil || bytes.Equal(req.Fingerprint(), other.Fingerprint()) {
				t.Fatalf("different intent fingerprint: %v", err)
			}
		})
	}
}

func TestParseRequestAcceptsAllNineKinds(t *testing.T) {
	for _, tc := range []struct{ name, body, kind, ref string }{
		{"invite", `{"kind":"invite","mode":"plan","targets":[{"kind":"login","login":"A"}]}`, TargetLogin, "a"},
		{"team membership", `{"kind":"team_membership","mode":"plan","team_slug":" Core ","targets":[{"kind":"login","login":"A"}]}`, TargetLogin, "a"},
		{"organization role", `{"kind":"organization_role","mode":"plan","role":"admin","targets":[{"kind":"login","login":"A"}]}`, TargetLogin, "a"},
		{"member removal", `{"kind":"member_removal","mode":"execute","targets":[{"kind":"login","login":"A"}]}`, TargetLogin, "a"},
		{"team member removal", `{"kind":"team_member_removal","mode":"execute","team_slug":"core","targets":[{"kind":"login","login":"A"}]}`, TargetLogin, "a"},
		{"invitation cancellation", `{"kind":"invitation_cancellation","mode":"execute","targets":[{"kind":"invitation","id":9223372036854775807}]}`, TargetInvitation, "9223372036854775807"},
		{"team create", `{"kind":"team_create","mode":"plan","targets":[],"payload":{"name":" Core People ","privacy":"closed"}}`, TargetTeam, "Core People"},
		{"team update", `{"kind":"team_update","mode":"plan","targets":[{"kind":"team","slug":" Core "}],"payload":{"description":""}}`, TargetTeam, "core"},
		{"team delete", `{"kind":"team_delete","mode":"execute","targets":[{"kind":"team","slug":"Core"}]}`, TargetTeam, "core"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := ParseRequest([]byte(tc.body))
			if err != nil || len(req.Targets) != 1 || req.Targets[0].Kind != tc.kind || req.Targets[0].Ref != tc.ref {
				t.Fatalf("request %+v: %v", req, err)
			}
			if req.Kind == KindTeamCreate && req.Targets[0].Slug != "" {
				t.Fatal("invented a GitHub slug")
			}
			if req.Kind == KindTeamUpdate && (req.Payload.Description == nil || *req.Payload.Description != "" || req.Payload.Name != nil || req.Payload.Privacy != nil) {
				t.Fatalf("lost sparse payload: %+v", req.Payload)
			}
		})
	}
}

func TestParseRequestRejectsUnsafeInput(t *testing.T) {
	valid := `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"a"}]}`
	for _, tc := range []struct{ name, body, code string }{
		{"missing mode", `{"kind":"invite","targets":[{"kind":"login","login":"a"}]}`, CodeInvalidRequest},
		{"legacy logins", `{"kind":"invite","mode":"execute","logins":["a"]}`, CodeInvalidRequest},
		{"empty", "", CodeInvalidRequest},
		{"two objects", valid + `{}`, CodeInvalidRequest},
		{"no targets", `{"kind":"invite","mode":"execute","targets":[]}`, CodeInvalidRequest},
		{"unsafe login", strings.Replace(valid, `"login":"a"`, `"login":"a/../b"`, 1), CodeInvalidLogin},
		{"invite owner", strings.TrimSuffix(valid, "}") + `,"role":"admin"}`, CodeInvalidRequest},
		{"inapplicable empty", strings.TrimSuffix(valid, "}") + `,"team_slug":""}`, CodeInvalidRequest},
		{"wrong target", `{"kind":"member_removal","mode":"execute","targets":[{"kind":"invitation","id":1}]}`, CodeInvalidRequest},
		{"remove role", `{"kind":"team_member_removal","mode":"execute","team_slug":"core","role":"maintainer","targets":[{"kind":"login","login":"a"}]}`, CodeInvalidRequest},
		{"fractional id", `{"kind":"invitation_cancellation","mode":"execute","targets":[{"kind":"invitation","id":1.5}]}`, CodeInvalidRequest},
		{"negative id", `{"kind":"invitation_cancellation","mode":"execute","targets":[{"kind":"invitation","id":-1}]}`, CodeInvalidRequest},
		{"create supplied slug", `{"kind":"team_create","mode":"execute","targets":[{"kind":"team","slug":"core"}],"payload":{"name":"Core","privacy":"secret"}}`, CodeInvalidRequest},
		{"create no privacy", `{"kind":"team_create","mode":"execute","targets":[],"payload":{"name":"Core"}}`, CodeInvalidRequest},
		{"update empty", `{"kind":"team_update","mode":"execute","targets":[{"kind":"team","slug":"core"}],"payload":{}}`, CodeInvalidRequest},
		{"delete payload", `{"kind":"team_delete","mode":"execute","targets":[{"kind":"team","slug":"core"}],"payload":{"name":"Core"}}`, CodeInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseRequest([]byte(tc.body))
			var input *InputError
			if !errors.As(err, &input) || input.Code != tc.code {
				t.Fatalf("error %v want %s", err, tc.code)
			}
		})
	}
}

func TestParseRequestLimitsAndPayloadFingerprints(t *testing.T) {
	targets := make([]Target, 0, 52)
	for i := range MaxTargets {
		targets = append(targets, Target{Kind: TargetLogin, Login: fmt.Sprintf("user%d", i)})
	}
	makeBody := func(targets []Target) []byte {
		body, _ := json.Marshal(Request{Kind: KindInvite, Mode: ModeExecute, Targets: targets}) //nolint:errchkjson // Plain test values always encode.
		return body
	}
	if _, err := ParseRequest(makeBody(append(targets, Target{Kind: TargetLogin, Login: "USER0"}))); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseRequest(makeBody(append(targets, Target{Kind: TargetLogin, Login: "extra"}))); err == nil {
		t.Fatal("accepted 51 unique targets")
	}
	base := `{"kind":"team_create","mode":"plan","targets":[],"payload":{"name":" Core People ","privacy":"secret"}}`
	a, err := ParseRequest([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseRequest([]byte(strings.Replace(base, " Core People ", "Core People", 1)))
	if err != nil || !bytes.Equal(a.Fingerprint(), b.Fingerprint()) {
		t.Fatal("name trimming changed canonical fingerprint")
	}
	for _, body := range []string{strings.Replace(base, "Core People", "Other People", 1), strings.Replace(base, `"privacy":"secret"`, `"privacy":"secret","description":""`, 1)} {
		other, err := ParseRequest([]byte(body))
		if err != nil || bytes.Equal(a.Fingerprint(), other.Fingerprint()) {
			t.Fatalf("payload identity lost: %v", err)
		}
	}
	for _, description := range []string{strings.Repeat("x", 1025), strings.Repeat("界", 1024), "bad\tcontrol"} {
		payload, _ := json.Marshal(TeamPayload{Name: new("Core"), Privacy: new("closed"), Description: &description}) //nolint:errchkjson // Plain test values always encode.
		body := `{"kind":"team_create","mode":"plan","targets":[],"payload":` + string(payload) + `}`
		_, err := ParseRequest([]byte(body))
		if description == strings.Repeat("界", 1024) {
			if err != nil {
				t.Fatalf("valid unicode rejected: %v", err)
			}
		} else if err == nil {
			t.Fatal("invalid description accepted")
		}
	}
}

func TestParseIdempotencyKey(t *testing.T) {
	if key, ok := ParseIdempotencyKey("6F9619FF-8B86-D011-B42D-00C04FC964FF"); !ok || key != "6f9619ff-8b86-d011-b42d-00c04fc964ff" {
		t.Fatalf("key = %q %v", key, ok)
	}
	for _, bad := range []string{"", "6f9619ff8b86d011b42d00c04fc964ff", "6f9619ff-8b86-d011-b42d-00c04fc964fg"} {
		if _, ok := ParseIdempotencyKey(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestParseRequestBoundsStoredJSONBNotEscapedWireLength(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		valid       bool
	}{
		{"HTML literal", strings.Repeat("&", 1024), true},
		{"Unicode within byte bound", strings.Repeat("界", 1024), true},
		{"Unicode beyond byte bound", strings.Repeat("😀", 1024), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, _ := json.Marshal(TeamPayload{Description: &tc.value})
			body := `{"kind":"team_update","mode":"plan","targets":[{"kind":"team","slug":"core"}],"payload":` + string(payload) + `}`
			_, err := ParseRequest([]byte(body))
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
}
