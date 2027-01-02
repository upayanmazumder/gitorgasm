package integration_test

import (
	"net/http"
	"testing"
	"time"
)

type pagedScores struct {
	Data []struct {
		UserLogin string `json:"userLogin"`
		RepoName  string `json:"repoName"`
		Rank      int    `json:"rank"`
	} `json:"data"`
	Page   pageInfo `json:"page"`
	Totals struct {
		Contributors int64 `json:"contributors"`
		Repositories int64 `json:"repositories"`
		Teams        int64 `json:"teams"`
	} `json:"totals"`
	Period struct {
		Start *time.Time `json:"start"`
		End   *time.Time `json:"end"`
	} `json:"period"`
}

func TestScoreBoardPagesViewsSearchAndPeriod(t *testing.T) {
	h, alice, _, start, _ := newScoreFixture(t)
	const base = "/v1/organizations/acme/scores"

	rec := h.do("GET", base, alice, nil, nil)
	def := decode[pagedScores](t, rec)
	if rec.Code != http.StatusOK || len(def.Data) != 1 || def.Data[0].UserLogin != "alice" || def.Data[0].Rank != 1 ||
		def.Page != (pageInfo{Page: 1, PerPage: 25, TotalItems: 1, TotalPages: 1}) || def.Totals.Contributors != 1 || def.Totals.Repositories != 1 {
		t.Fatalf("default board = %d %s", rec.Code, rec.Body)
	}
	// The default snapshot is the 30 days ending at data_as_of.
	if def.Period.Start == nil || def.Period.End == nil || !def.Period.End.Equal(def.Period.Start.AddDate(0, 0, 30)) {
		t.Fatalf("default period = %+v", def.Period)
	}

	repos := decode[pagedScores](t, h.do("GET", base+"?view=repositories&per_page=10", alice, nil, nil))
	if len(repos.Data) != 1 || repos.Data[0].RepoName != "acme/api" || repos.Page.PerPage != 10 {
		t.Fatalf("repositories board = %+v", repos)
	}
	if found := decode[pagedScores](t, h.do("GET", base+"?q=ALI", alice, nil, nil)); len(found.Data) != 1 || found.Page.TotalItems != 1 || found.Totals.Contributors != 1 {
		t.Fatalf("matching q = %+v", found)
	}
	// q narrows the page and its total, but totals keep the whole board counts.
	if none := decode[pagedScores](t, h.do("GET", base+"?q=zed", alice, nil, nil)); len(none.Data) != 0 || none.Page.TotalItems != 0 || none.Page.TotalPages != 0 || none.Totals.Contributors != 1 {
		t.Fatalf("non-matching q = %+v", none)
	}
	if past := decode[pagedScores](t, h.do("GET", base+"?page=5", alice, nil, nil)); len(past.Data) != 0 || past.Page != (pageInfo{Page: 5, PerPage: 25, TotalItems: 1, TotalPages: 1}) {
		t.Fatalf("past the end = %+v", past)
	}
	assertInvalidPages(h, base, alice)
	for query, byContract := range map[string]bool{"view=people": true, "view=": true, "q=%00": false} {
		if rec := h.sendInvalid(byContract)("GET", base+"?"+query, alice, nil, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid %s = %d %s", query, rec.Code, rec.Body)
		}
	}
	assertNotModified(h, base+"?view=repositories", alice)

	// A custom query resolves its own period bounds and honours paging parameters.
	end := start.Add(time.Hour)
	body := []byte(`{"period":{"kind":"custom","start":"` + start.Format(time.RFC3339) + `","end":"` + end.Add(time.Minute).Format(time.RFC3339) + `"}}`)
	rec = h.do("POST", base+"/query?per_page=10", alice, body, map[string]string{"Origin": appOrigin})
	custom := decode[pagedScores](t, rec)
	if rec.Code != http.StatusOK || len(custom.Data) != 1 || custom.Page.PerPage != 10 || custom.Period.Start == nil || !custom.Period.Start.Equal(start) {
		t.Fatalf("custom query = %d %s", rec.Code, rec.Body)
	}
	if rec := h.doInvalid("POST", base+"/query?per_page=7", alice, body, map[string]string{"Origin": appOrigin}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid per_page on query = %d %s", rec.Code, rec.Body)
	}
	for _, query := range []string{`{"period":{"kind":"all"}}`, `{"period":{"kind":"all","start":"2026-01-01T00:00:00Z"}}`} {
		rec := h.do("POST", base+"/query", alice, []byte(query), map[string]string{"Origin": appOrigin})
		all := decode[pagedScores](t, rec)
		if rec.Code != http.StatusOK || all.Period.Start != nil || all.Period.End != nil {
			t.Fatalf("all-time query %s = %d %s", query, rec.Code, rec.Body)
		}
	}
}
