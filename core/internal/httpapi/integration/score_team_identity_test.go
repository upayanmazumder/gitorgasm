package integration_test

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
)

// teamIdentityFixture stores one default board whose only team row is given as JSON.
// defaultBoardQuery selects the stored default board rather than a newly calculated one.
const defaultBoardQuery = `{"period":{"kind":"preset","preset":"last30_days"}}`

func teamIdentityFixture(t *testing.T, teamRow string) (*harness, string) {
	t.Helper()
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	h.exec(`INSERT INTO scoring_state(installation_id,generation,scored_generation,last_ingested_at,data_as_of,input_version)
		VALUES(10,1,1,now(),now(),3);
		INSERT INTO organization_members(installation_id,github_user_id,login,role) VALUES(10,1,'viewer','member');`)
	h.exec(`INSERT INTO score_snapshots(installation_id,generation,query_key,result,data_as_of) VALUES(10,1,'default',
		jsonb_build_object('contributors','[]'::jsonb,'repositories','[]'::jsonb,'teams',jsonb_build_array($1::jsonb)),now())`, teamRow)
	return h, session
}

func teamBoard(t *testing.T, h *harness, session string, hdr map[string]string) (scoreBoard, int, string) {
	t.Helper()
	rec := h.do("GET", "/v1/organizations/acme/scores?view=teams", session, nil, hdr)
	if rec.Code == http.StatusNotModified {
		return scoreBoard{}, rec.Code, ""
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("team board = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "teamId") {
		t.Fatalf("team board exposes the stored team id: %s", rec.Body)
	}
	return decode[scoreBoard](t, rec), rec.Code, rec.Header().Get("ETag")
}

func teamExport(t *testing.T, h *harness, session string) [][]string {
	t.Helper()
	rec := h.do("POST", "/v1/organizations/acme/scores/export?view=teams", session, []byte(defaultBoardQuery), map[string]string{"Origin": appOrigin})
	if rec.Code != http.StatusOK {
		t.Fatalf("export = %d %s", rec.Code, rec.Body)
	}
	records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func TestStoredTeamRowsAreAuthorizedByTeamID(t *testing.T) {
	h, session := teamIdentityFixture(t, `{"teamId":60,"teamSlug":"core","teamName":"Core","memberCount":1,"score":7,"rank":1,"counts":{},"breakdown":{}}`)
	h.exec(`INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,60,'core','Core','closed')`)
	board, _, etag := teamBoard(t, h, session, nil)
	if len(board.Data) != 1 || board.Data[0].Slug != "core" || board.Data[0].Score != 7 || board.Totals.Teams != 1 || etag == "" {
		t.Fatalf("visible team row = %+v etag %q", board, etag)
	}
	if records := teamExport(t, h, session); len(records) != 2 || records[1][1] != "core" || records[1][4] != "7" {
		t.Fatalf("export should read the stored board: %v", records)
	}

	// Team 60 is renamed and made secret, and team 61 is named "core". Neither write advances scoring.
	h.exec(`UPDATE teams SET slug='core-old', name='Core old', privacy='secret' WHERE installation_id=10 AND github_id=60;
		INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,61,'core','Core','closed')`)
	board, code, _ := teamBoard(t, h, session, map[string]string{"If-None-Match": etag})
	if code != http.StatusOK {
		t.Fatalf("the validator still matched after the team with the slug changed: %d", code)
	}
	if len(board.Data) != 0 || board.Totals.Teams != 0 || board.Page.TotalItems != 0 {
		t.Fatalf("board rows must match visible team ids: %+v", board)
	}
	if records := teamExport(t, h, session); len(records) != 1 {
		t.Fatalf("export rows must match visible team ids: %v", records)
	}

	// The last final board shown while new scores are prepared follows the same rule.
	h.exec(`UPDATE scoring_state SET generation=2 WHERE installation_id=10`)
	rec := h.do("POST", "/v1/organizations/acme/scores/query?view=teams", session, []byte(defaultBoardQuery), map[string]string{"Origin": appOrigin})
	stale := decode[struct {
		Stale bool       `json:"stale"`
		Data  []scoreRow `json:"data"`
	}](t, rec)
	if rec.Code != http.StatusOK || !stale.Stale || len(stale.Data) != 0 {
		t.Fatalf("stale board = %d %s", rec.Code, rec.Body)
	}

	worker := &scoring.Worker{Pool: h.worker, Scorer: testScorer()}
	if err := worker.Work(t.Context(), &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: 2}}); err != nil {
		t.Fatal(err)
	}
	board, _, _ = teamBoard(t, h, session, nil)
	if len(board.Data) != 1 || board.Data[0].Slug != "core" || board.Data[0].Score != 0 || board.Totals.Teams != 1 {
		t.Fatalf("rescored board should show team 61's own row only: %+v", board)
	}
	var stored string
	if err := h.pool.QueryRow(t.Context(), `SELECT string_agg(v->>'teamId', ',' ORDER BY v->>'teamId') FROM score_snapshots,
		jsonb_array_elements(result->'teams') v WHERE installation_id=10 AND generation=2 AND query_key='default'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "60,61" {
		t.Fatalf("stored team ids = %q, want 60,61", stored)
	}
	if records := teamExport(t, h, session); len(records) != 2 || records[1][1] != "core" {
		t.Fatalf("rescored export = %v", records)
	}
}

func TestStoredTeamRowsWithoutTeamIDAreOmitted(t *testing.T) {
	h, session := teamIdentityFixture(t, `{"teamSlug":"core","teamName":"Core","memberCount":1,"score":7,"rank":1,"counts":{},"breakdown":{}}`)
	h.exec(`INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,61,'core','Core','closed')`)
	if board, _, _ := teamBoard(t, h, session, nil); len(board.Data) != 0 || board.Totals.Teams != 0 || board.Page.TotalItems != 0 {
		t.Fatalf("legacy team row without an id was served: %+v", board)
	}
	if records := teamExport(t, h, session); len(records) != 1 {
		t.Fatalf("legacy team row without an id was exported: %v", records)
	}
}

// A viewer who cannot see a higher-scored secret team sees the next team at rank 1 on the board and in
// the CSV export. Once the viewer joins the secret team, the same team is rank 2.
func TestTeamRanksCountOnlyTeamsTheViewerSees(t *testing.T) {
	h, session := teamIdentityFixture(t, `{"teamId":50,"teamSlug":"open","teamName":"Open","memberCount":1,"score":5,"rank":2,"counts":{},"breakdown":{}}`)
	h.exec(`UPDATE score_snapshots SET result = jsonb_set(result, '{teams}', jsonb_build_array(
			'{"teamId":51,"teamSlug":"hidden","teamName":"Hidden","memberCount":1,"score":9,"rank":1,"counts":{},"breakdown":{}}'::jsonb) || (result->'teams'))
		WHERE installation_id = 10;
		INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,50,'open','Open','closed'),(10,51,'hidden','Hidden','secret');`)
	check := func(label, wantBoard, wantExport string) {
		t.Helper()
		rec := h.do("GET", "/v1/organizations/acme/scores?view=teams", session, nil, nil)
		board := decode[struct {
			Data []struct {
				Slug string `json:"teamSlug"`
				Rank int    `json:"rank"`
			} `json:"data"`
		}](t, rec)
		var got []string
		for _, row := range board.Data {
			got = append(got, row.Slug+":"+strconv.Itoa(row.Rank))
		}
		if rec.Code != http.StatusOK || strings.Join(got, ",") != wantBoard {
			t.Fatalf("%s board = %d %v, want %s", label, rec.Code, got, wantBoard)
		}
		var exported []string
		for _, record := range teamExport(t, h, session)[1:] {
			exported = append(exported, record[1]+":"+record[0])
		}
		if strings.Join(exported, ",") != wantExport {
			t.Fatalf("%s export = %v, want %s", label, exported, wantExport)
		}
	}
	check("outside the secret team", "open:1", "open:1")
	h.exec(`INSERT INTO team_memberships(installation_id,team_id,github_user_id,login,role) VALUES(10,51,1,'viewer','member')`)
	check("in the secret team", "hidden:1,open:2", "hidden:1,open:2")
}
