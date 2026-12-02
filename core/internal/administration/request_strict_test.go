package administration

import (
	"errors"
	"strings"
	"testing"
)

func TestParseRequestRejectsAmbiguousJSON(t *testing.T) {
	for name, body := range map[string]string{
		"null":                `null`,
		"duplicate root":      `{"kind":"invite","kind":"organization_role","mode":"execute","role":"admin","targets":[{"kind":"login","login":"a"}]}`,
		"null root field":     `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"a"}],"role":null}`,
		"null target":         `{"kind":"invite","mode":"execute","targets":[null]}`,
		"duplicate target":    `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"a","login":"b"}]}`,
		"null login":          `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":null}]}`,
		"unknown target":      `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"a","extra":1}]}`,
		"inapplicable target": `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"a","id":1}]}`,
		"duplicate payload":   `{"kind":"team_create","mode":"plan","targets":[],"payload":{"name":"Core","name":"Other","privacy":"closed"}}`,
		"null payload field":  `{"kind":"team_update","mode":"plan","targets":[{"kind":"team","slug":"core"}],"payload":{"description":null}}`,
		"unknown payload":     `{"kind":"team_create","mode":"plan","targets":[],"payload":{"name":"Core","privacy":"closed","parent_team_id":1}}`,
		"oversized":           `{"padding":"` + strings.Repeat("x", 16<<10) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseRequest([]byte(body)); err == nil {
				t.Fatal("accepted ambiguous or unsafe JSON")
			}
		})
	}
}

func TestInputErrorDoesNotEchoUnsafeInput(t *testing.T) {
	_, err := ParseRequest([]byte(`{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"private?token=secret"}]}`))
	var input *InputError
	if !errors.As(err, &input) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unsafe error: %v", err)
	}
}
