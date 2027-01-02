package integration_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// OpenAPI 3.0.3 adds null only to a type declared in the same schema, so nullable needs a sibling type.
func TestNullableSchemasDeclareAType(t *testing.T) {
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile("../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[*openapi3.Schema]bool{}
	var walk func(where string, ref *openapi3.SchemaRef)
	walk = func(where string, ref *openapi3.SchemaRef) {
		if ref == nil || ref.Value == nil || seen[ref.Value] {
			return
		}
		s := ref.Value
		seen[s] = true
		if s.Nullable && (s.Type == nil || len(*s.Type) == 0) {
			t.Errorf("%s is nullable without a type", where)
		}
		for name, p := range s.Properties {
			walk(where+"."+name, p)
		}
		walk(where+"[]", s.Items)
		for i, group := range [][]*openapi3.SchemaRef{s.AllOf, s.AnyOf, s.OneOf} {
			for j, sub := range group {
				walk(fmt.Sprintf("%s/%d.%d", where, i, j), sub)
			}
		}
		if s.AdditionalProperties.Schema != nil {
			walk(where+"{}", s.AdditionalProperties.Schema)
		}
	}
	for name, s := range doc.Components.Schemas {
		walk(name, s)
	}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			for status, resp := range op.Responses.Map() {
				if resp.Value == nil {
					continue
				}
				for media, c := range resp.Value.Content {
					walk(fmt.Sprintf("%s %s %s %s", method, path, status, media), c.Schema)
				}
			}
		}
	}
}

// JSON score queries may fall back to the last result; the export contract must say that it does not.
func TestScoreExportContractIsCurrentOnly(t *testing.T) {
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile("../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	query := doc.Paths.Find("/v1/organizations/{login}/scores/query").Post.Description
	export := doc.Paths.Find("/v1/organizations/{login}/scores/export").Post.Description
	if !strings.Contains(query, "`stale: true`") {
		t.Errorf("scores/query does not describe its stale fallback")
	}
	if strings.Contains(export, "readiness") || !strings.Contains(export, "never falls back") {
		t.Errorf("scores/export does not state that it needs a current snapshot")
	}
}

// The API design guide must describe the numbered pages of the contract, not the removed cursor.
func TestAPIDesignGuideDescribesNumberedPages(t *testing.T) {
	guide, err := os.ReadFile("../../../../docs/architecture/api-design.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(guide)
	for _, stale := range []string{"invalid_limit", "Keyset pagination", "next_cursor\": \"<opaque>\""} {
		if strings.Contains(text, stale) {
			t.Errorf("api-design.md still describes %q", stale)
		}
	}
	if !strings.Contains(text, "`invalid_page`") || !strings.Contains(text, "total_items") {
		t.Errorf("api-design.md does not describe numbered pages")
	}
}

// Contract prose that clients and operators act on must match what the handlers do.
func TestContractProseMatchesRuntimeRules(t *testing.T) {
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile("../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	presets := doc.Paths.Find("/v1/organizations/{login}/scores/presets/{name}").Put.Description +
		doc.Paths.Find("/v1/organizations/{login}/scores/presets/{name}/active").Put.Description
	if strings.Contains(presets, "Members write") {
		t.Error("preset writes claim an App permission they do not check")
	}
	if audit := doc.Paths.Find("/v1/organizations/{login}/administration/audit").Get.Description; strings.Contains(audit, "scoped to the actor") {
		t.Error("audit history claims an actor-only scope")
	}
	execute := doc.Paths.Find("/v2/organizations/{login}/administration/operations/{id}/execute").Post.Responses
	for _, status := range []string{"200", "202"} {
		if execute.Value(status).Value.Headers["Location"] == nil {
			t.Errorf("execute %s does not declare Location", status)
		}
	}
	if busy := doc.Paths.Find("/webhooks/github").Post.Responses.Value("503").Value.Description; strings.Contains(*busy, "GitHub redelivers") {
		t.Error("busy webhook intake promises a redelivery")
	}
	org := doc.Components.Schemas["Notification"].Value.Properties["organization"].Value.Description
	if strings.Contains(org, "can no longer access.") && !strings.Contains(org, "not listed") {
		t.Error("notification organization claims hidden rows are returned")
	}
	if q := doc.Paths.Find("/v1/organizations/{login}/contributors").Get.Description; !strings.Contains(q, "only spaces") {
		t.Error("contributor search does not describe a blank q")
	}
}
