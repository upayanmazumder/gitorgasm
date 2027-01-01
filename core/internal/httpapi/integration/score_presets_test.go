package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func TestScorePresetsRespectTenantsAndNamedPeriods(t *testing.T) {
	h, alice, bob, start, _ := newScoreFixture(t)
	query := fmt.Sprintf(`{"period":{"kind":"custom","start":%q,"end":%q},"filter":{"search":"alice"}}`, start.Format(time.RFC3339), start.Add(time.Hour).Format(time.RFC3339))
	var result struct {
		Data []struct {
			UserID int64 `json:"userId"`
			Counts struct {
				Commits uint32 `json:"commits"`
			} `json:"counts"`
		} `json:"data"`
	}
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/first-hour", alice, []byte(query), map[string]string{"Origin": appOrigin}); rec.Code != 200 {
		t.Fatalf("save preset = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("GET", "/v1/organizations/acme/scores/presets", bob, nil, nil); rec.Code != 404 {
		t.Fatalf("cross-org preset = %d", rec.Code)
	}
	if rec := h.do("GET", "/v1/organizations/acme/scores/presets", alice, nil, nil); rec.Code != 200 || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("list preset = %d %s", rec.Code, rec.Body)
	}

	// Named periods resolve against the latest ingest; saved presets do not pin an anchor.
	named := `{"period":{"kind":"preset","preset":"last7_days","as_of":"2020-01-01T00:00:00Z"}}`
	rec := h.do("PUT", "/v1/organizations/acme/scores/presets/%20week%20", alice, []byte(named), map[string]string{"Origin": appOrigin})
	if rec.Code != 200 || bytes.Contains(rec.Body.Bytes(), []byte("as_of")) || !bytes.Contains(rec.Body.Bytes(), []byte(`"name":"week"`)) {
		t.Fatalf("named preset = %d %s", rec.Code, rec.Body)
	}
	rec = h.do("POST", "/v1/organizations/acme/scores/query", alice, []byte(`{"period":{"kind":"preset","preset":"last7_days"}}`), map[string]string{"Origin": appOrigin})
	if err := json.Unmarshal(rec.Body.Bytes(), &result); rec.Code != 200 || err != nil || result.Data[0].Counts.Commits != 2 {
		t.Fatalf("named period = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("DELETE", "/v1/organizations/acme/scores/presets/week%20", alice, nil, map[string]string{"Origin": appOrigin}); rec.Code != 204 {
		t.Fatalf("delete trimmed preset = %d %s", rec.Code, rec.Body)
	}
}

func presetRules(points int) string {
	return fmt.Sprintf(`{"basePoints":[{"type":"commit","points":%d}],"multipliers":[],"reviewStateWeights":[],"dailyQuotas":[],"diminishingReturns":{"weeklyThreshold":100,"decayFactor":0,"floorFraction":1},"zeroPointConditions":[],"spamPenalty":0,"prClosedNoMergePenalty":0}`, points)
}

func presetGeneration(t *testing.T, h *harness) (int64, int) {
	t.Helper()
	var generation int64
	var jobs int
	if err := h.pool.QueryRow(t.Context(), `SELECT generation FROM scoring_state WHERE installation_id = 10`).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'score_organization' AND (args->>'installation_id')::bigint = 10`).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	return generation, jobs
}

func scorePresetGeneration(t *testing.T, h *harness, generation int64) {
	t.Helper()
	job := &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: generation}}
	if err := (&scoring.Worker{Pool: h.worker, Scorer: testScorer()}).Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
}

func requirePresetScore(t *testing.T, h *harness, session, body string, want float64) {
	t.Helper()
	method, path := "POST", "/v1/organizations/acme/scores/query"
	var payload []byte
	if body == "" {
		method, path = "GET", "/v1/organizations/acme/scores"
	} else {
		payload = []byte(body)
	}
	rec := h.do(method, path, session, payload, map[string]string{"Origin": appOrigin})
	var result struct {
		Data []struct {
			Score float64 `json:"score"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); rec.Code != 200 || err != nil || len(result.Data) != 1 || result.Data[0].Score != want {
		t.Fatalf("score = %d %s, want %v", rec.Code, rec.Body, want)
	}
}

func TestActivePresetRulesRescoreWithoutApplyingSavedView(t *testing.T) {
	h, alice, _, _, _ := newScoreFixture(t)
	headers := map[string]string{"Origin": appOrigin}
	rec := h.do("GET", "/v1/organizations/acme/scores/presets", alice, nil, nil)
	var listed struct {
		Data []scores.ScoringPreset `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); rec.Code != 200 || err != nil || len(listed.Data) != 1 || listed.Data[0].Name != "Default" || !listed.Data[0].IsActive {
		t.Fatalf("seeded presets = %d %s", rec.Code, rec.Body)
	}
	requirePresetScore(t, h, alice, "", 2)
	generation, jobs := presetGeneration(t, h)
	query := `{"rules":` + presetRules(5) + `,"period":{"kind":"custom","start":"2008-01-01T00:00:00Z","end":"2008-01-02T00:00:00Z"},"filter":{"search":"nobody"}}`
	rec = h.do("PUT", "/v1/organizations/acme/scores/presets/custom", alice, []byte(query), headers)
	saved := decode[scores.ScoringPreset](t, rec)
	if rec.Code != 200 || saved.IsActive {
		t.Fatalf("save inactive = %d %s", rec.Code, rec.Body)
	}
	if next, nextJobs := presetGeneration(t, h); next != generation || nextJobs != jobs {
		t.Fatalf("inactive save changed generation/jobs: %d/%d -> %d/%d", generation, jobs, next, nextJobs)
	}
	rec = h.do("PUT", "/v1/organizations/acme/scores/presets/custom/active", alice, nil, headers)
	activated := decode[scores.ScoringPreset](t, rec)
	if rec.Code != 200 || !activated.IsActive {
		t.Fatalf("activate = %d %s", rec.Code, rec.Body)
	}
	rules, err := scores.ActiveRules(t.Context(), h.pool, 10, h.userID(1))
	if err != nil {
		t.Fatal(err)
	}
	var decodedRules map[string]json.RawMessage
	if err := json.Unmarshal(rules, &decodedRules); err != nil || len(decodedRules) != 8 || decodedRules["basePoints"] == nil {
		t.Fatalf("active rules leaked saved view: %s, %v", rules, err)
	}
	workerRules, err := scores.WorkerActiveRules(t.Context(), h.pool, 10)
	if err != nil || !bytes.Equal(workerRules, rules) {
		t.Fatalf("worker rules = %s, want %s, %v", workerRules, rules, err)
	}
	if hidden, err := scores.ActiveRules(t.Context(), h.pool, 10, h.userID(2)); err != nil || hidden != nil {
		t.Fatalf("cross-tenant active rules = %s, %v", hidden, err)
	}
	if next, nextJobs := presetGeneration(t, h); next != generation+1 || nextJobs != jobs+1 {
		t.Fatalf("activation generation/jobs = %d/%d, want %d/%d", next, nextJobs, generation+1, jobs+1)
	}
	generation, jobs = presetGeneration(t, h)
	if rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, []byte(`{}`), headers); rec.Code != 503 {
		t.Fatalf("pending active rules = %d %s", rec.Code, rec.Body)
	}
	// Last good default remains visible until the new last-30-days result is ready.
	requirePresetScore(t, h, alice, "", 2)
	scorePresetGeneration(t, h, generation)
	requirePresetScore(t, h, alice, "", 10)
	requirePresetScore(t, h, alice, `{}`, 10)
	requirePresetScore(t, h, alice, `{"rules":`+presetRules(1)+`}`, 2)
	// View-only edits cannot change default scores, generation or queued jobs.
	viewOnly := `{"rules":` + presetRules(5) + `,"filter":{"users":[999999]}}`
	for _, request := range []struct {
		path string
		body []byte
	}{
		{"/v1/organizations/acme/scores/presets/custom", []byte(viewOnly)},
		{"/v1/organizations/acme/scores/presets/custom/active", nil},
	} {
		if rec := h.do("PUT", request.path, alice, request.body, headers); rec.Code != 200 {
			t.Fatalf("view edit/idempotent activate = %d %s", rec.Code, rec.Body)
		}
	}
	if next, nextJobs := presetGeneration(t, h); next != generation || nextJobs != jobs {
		t.Fatalf("view-only/idempotent mutation changed generation/jobs to %d/%d", next, nextJobs)
	}
	requirePresetScore(t, h, alice, "", 10)
	// An edit to active rules must create a new default generation.
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/custom", alice, []byte(`{"rules":`+presetRules(3)+`}`), headers); rec.Code != 200 {
		t.Fatalf("active rules edit = %d %s", rec.Code, rec.Body)
	}
	if next, nextJobs := presetGeneration(t, h); next != generation+1 || nextJobs != jobs+1 {
		t.Fatalf("active edit generation/jobs = %d/%d", next, nextJobs)
	}
	generation, jobs = presetGeneration(t, h)
	scorePresetGeneration(t, h, generation)
	requirePresetScore(t, h, alice, "", 6)
	rec = h.do("DELETE", "/v1/organizations/acme/scores/presets/custom", alice, nil, headers)
	if rec.Code != 409 || decode[adminError](t, rec).Error.Code != "preset_active" {
		t.Fatalf("active deletion = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/Default/active", alice, nil, headers); rec.Code != 200 {
		t.Fatalf("restore default = %d %s", rec.Code, rec.Body)
	}
	if next, nextJobs := presetGeneration(t, h); next != generation+1 || nextJobs != jobs+1 {
		t.Fatalf("default activation generation/jobs = %d/%d", next, nextJobs)
	}
	generation, jobs = presetGeneration(t, h)
	scorePresetGeneration(t, h, generation)
	requirePresetScore(t, h, alice, "", 2)
	if rec := h.do("DELETE", "/v1/organizations/acme/scores/presets/custom", alice, nil, headers); rec.Code != 204 {
		t.Fatalf("inactive deletion = %d %s", rec.Code, rec.Body)
	}
	for _, method := range []string{"PUT", "DELETE"} {
		path := "/v1/organizations/acme/scores/presets/missing"
		if method == "PUT" {
			path += "/active"
		}
		rec := h.do(method, path, alice, nil, headers)
		if rec.Code != 404 || decode[adminError](t, rec).Error.Code != "preset_not_found" {
			t.Fatalf("missing preset = %d %s", rec.Code, rec.Body)
		}
	}
	if next, nextJobs := presetGeneration(t, h); next != generation || nextJobs != jobs {
		t.Fatalf("deletions changed generation/jobs to %d/%d", next, nextJobs)
	}
	var audits, unsafe int
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER (WHERE installation_id IS DISTINCT FROM 10 OR actor_user_id IS NULL
		OR metadata ? 'query' OR metadata ? 'rules' OR metadata ? 'name' OR target <> 'installation:10')
		FROM audit_events WHERE action LIKE 'organization.scoring_preset_%'`).Scan(&audits, &unsafe); err != nil || audits != 7 || unsafe != 0 {
		t.Fatalf("safe preset audits = %d unsafe=%d err=%v", audits, unsafe, err)
	}
}

func TestPresetMutationsRecheckLiveOwnerAndHideOtherTenants(t *testing.T) {
	h, fixture := newScoreOwnerHarness(t, testScorer())
	h.seedTenant(1, "acme", 100, 10, "api")
	owner := h.addSession(h.userID(1), "owner-token")
	member := h.seedActor(2, "member", "member-token")
	fixture.set(func(f *adminGitHub) { f.roles["owner-token"], f.roles["member-token"] = "admin", "member" })
	headers := map[string]string{"Origin": appOrigin}
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/saved", owner, []byte(`{}`), headers); rec.Code != 200 {
		t.Fatalf("owner save = %d %s", rec.Code, rec.Body)
	}
	// Rechecking the same owner's exact token catches ownership loss, even on unchanged saves.
	fixture.set(func(f *adminGitHub) { f.roles["owner-token"] = "member" })
	for _, session := range []string{owner, member} {
		if rec := h.do("GET", "/v1/organizations/acme/scores/presets", session, nil, nil); rec.Code != 200 {
			t.Fatalf("member preset read = %d %s", rec.Code, rec.Body)
		}
		for _, request := range []struct{ method, path string }{
			{"PUT", "/v1/organizations/acme/scores/presets/saved"},
			{"DELETE", "/v1/organizations/acme/scores/presets/saved"},
			{"PUT", "/v1/organizations/acme/scores/presets/saved/active"},
		} {
			rec := h.do(request.method, request.path, session, []byte(`{}`), headers)
			if rec.Code != 403 || decode[adminError](t, rec).Error.Code != "not_owner" {
				t.Fatalf("nonowner mutation = %d %s", rec.Code, rec.Body)
			}
		}
	}
	fixture.set(func(f *adminGitHub) { f.roles["owner-token"] = "admin" })
	h.dropGrants(`user_id = $1`, h.userID(1))
	calls, _, _, _ := fixture.snapshot()
	for _, request := range []struct{ method, path string }{
		{"PUT", "/v1/organizations/acme/scores/presets/saved"},
		{"DELETE", "/v1/organizations/acme/scores/presets/saved"},
		{"PUT", "/v1/organizations/acme/scores/presets/saved/active"},
	} {
		if rec := h.do(request.method, request.path, owner, []byte(`{}`), headers); rec.Code != http.StatusNotFound {
			t.Fatalf("revoked tenant = %d %s", rec.Code, rec.Body)
		}
	}
	after, _, _, _ := fixture.snapshot()
	if len(after) != len(calls) {
		t.Fatalf("tenant denial contacted GitHub: %v", after[len(calls):])
	}
	var auditCount int
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events WHERE action LIKE 'organization.scoring_preset_%'`).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("denied mutations wrote audits: %d, %v", auditCount, err)
	}
}

func TestDefaultPresetSeedPreservesSavedQueryAndActiveChoice(t *testing.T) {
	h, fixture := newScoreOwnerHarness(t, testScorer())
	h.seedTenant(1, "acme", 100, 10, "api")
	owner := h.addSession(h.userID(1), "owner-token")
	fixture.set(func(f *adminGitHub) { f.roles["owner-token"] = "admin" })
	headers := map[string]string{"Origin": appOrigin}
	query := `{"rules":` + presetRules(4) + `}`
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/Default", owner, []byte(query), headers); rec.Code != 200 {
		t.Fatalf("save seeded default = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/view", owner, []byte(`{}`), headers); rec.Code != 200 {
		t.Fatalf("save view = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/view/active", owner, nil, headers); rec.Code != 200 {
		t.Fatalf("activate view = %d %s", rec.Code, rec.Body)
	}
	inst := &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	for range 2 {
		if err := tenancy.UpsertInstallation(t.Context(), h.pool, inst); err != nil {
			t.Fatal(err)
		}
	}
	list := func() ([]scores.ScoringPreset, error) {
		var presets []scores.ScoringPreset
		err := store.WithInstallation(t.Context(), h.api, store.Principal{UserID: h.userID(1), SessionHash: secure.Hash(owner)}, 10, func(tx pgx.Tx) error {
			var err error
			presets, err = scores.ListScoringPresets(t.Context(), tx, 10, h.userID(1))
			return err
		})
		return presets, err
	}
	presets, err := list()
	if err != nil || len(presets) != 2 || presets[0].Name != "Default" || presets[0].IsActive || !presets[1].IsActive {
		t.Fatalf("idempotent default seed = %+v, %v", presets, err)
	}
	var saved struct {
		Rules struct {
			BasePoints []struct {
				Points int `json:"points"`
			} `json:"basePoints"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(presets[0].Query, &saved); err != nil || len(saved.Rules.BasePoints) != 1 || saved.Rules.BasePoints[0].Points != 4 {
		t.Fatalf("saved Default lost rules: %s, %v", presets[0].Query, err)
	}
	// An existing inactive Default is adopted only when there is no active choice.
	h.exec(`UPDATE scoring_presets SET is_active = false WHERE installation_id = 10`)
	if err := tenancy.UpsertInstallation(t.Context(), h.pool, inst); err != nil {
		t.Fatal(err)
	}
	presets, err = list()
	if err != nil || len(presets) != 2 || !presets[0].IsActive || presets[1].IsActive {
		t.Fatalf("existing Default adoption = %+v, %v", presets, err)
	}
	var states, jobs int
	if err := h.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM scoring_state WHERE installation_id = 10),
		(SELECT count(*) FROM river_job WHERE kind = 'score_organization')`).Scan(&states, &jobs); err != nil || states != 0 || jobs != 0 {
		t.Fatalf("preset changes scored generation zero: states=%d jobs=%d err=%v", states, jobs, err)
	}
	// The transaction containing account/install/default either commits all of them or none.
	err = pgx.BeginFunc(t.Context(), h.pool, func(tx pgx.Tx) error {
		if err := tenancy.UpsertInstallation(t.Context(), tx, &models.Installation{ID: 30, RepositorySelection: "all", Account: &models.Account{ID: 300, Login: "rollback", Type: "Organization"}}); err != nil {
			return err
		}
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var remaining int
	if err := h.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM accounts WHERE github_id = 300)
		+ (SELECT count(*) FROM installations WHERE github_id = 30) + (SELECT count(*) FROM scoring_presets WHERE installation_id = 30)`).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("rolled back installation seed left %d rows: %v", remaining, err)
	}
}

func TestPresetCapIncludesDefaultAndAllowsReplacement(t *testing.T) {
	h, fixture := newScoreOwnerHarness(t, testScorer())
	h.seedTenant(1, "acme", 100, 10, "api")
	owner := h.addSession(h.userID(1), "owner-token")
	fixture.set(func(f *adminGitHub) { f.roles["owner-token"] = "admin" })
	h.exec(`INSERT INTO scoring_presets (installation_id, name, query) SELECT 10, 'saved-' || n, '{}'::jsonb FROM generate_series(1, 49) n`)
	headers := map[string]string{"Origin": appOrigin}
	rec := h.do("PUT", "/v1/organizations/acme/scores/presets/overflow", owner, []byte(`{}`), headers)
	if rec.Code != 409 || decode[adminError](t, rec).Error.Code != "preset_limit" {
		t.Fatalf("preset cap = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/saved-1", owner, []byte(`{"filter":{"search":"alice"}}`), headers); rec.Code != 200 {
		t.Fatalf("replacement at cap = %d %s", rec.Code, rec.Body)
	}
}
