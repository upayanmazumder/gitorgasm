package contributions_test

import (
	"maps"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// rowVersions maps a row key to its row version and its content.
type rowVersions map[string][2]string

func (f fixture) rowVersions(t *testing.T, query string) rowVersions {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	out := rowVersions{}
	for rows.Next() {
		var key, version, content string
		if err := rows.Scan(&key, &version, &content); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		out[key] = [2]string{version, content}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (f fixture) eventVersions(t *testing.T) rowVersions {
	t.Helper()
	return f.rowVersions(t, `SELECT concat_ws('/', installation_id, repository_id, event_id), xmin::text,
		row(user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)::text FROM contribution_events`)
}

func (f fixture) rollupVersions(t *testing.T) rowVersions {
	t.Helper()
	return f.rowVersions(t, `SELECT concat_ws('/', installation_id, repository_id, user_id, day, kind, is_bot), xmin::text,
		concat_ws('/', event_count, additions, deletions) FROM contribution_daily_rollups`)
}

// assertRewritesOnlyChanges fails for a row kept across a publication that was rewritten without a change, or changed in place
// without a new version. It returns the keys of the rows that were rewritten.
func assertRewritesOnlyChanges(t *testing.T, table string, before, after rowVersions) []string {
	t.Helper()
	var rewritten []string
	for _, key := range slices.Sorted(maps.Keys(after)) {
		old, ok := before[key]
		if !ok {
			continue
		}
		now := after[key]
		if changed, moved := old[1] != now[1], old[0] != now[0]; changed != moved {
			t.Errorf("%s row %s: content changed=%t, row rewritten=%t", table, key, changed, moved)
		}
		if old[0] != now[0] {
			rewritten = append(rewritten, key)
		}
	}
	return rewritten
}

// rebuiltRollups aggregates every published event from scratch, the way a full rebuild of all rollups would.
func (f fixture) rebuiltRollups(t *testing.T) []string {
	t.Helper()
	return f.rollupRows(t, `SELECT concat_ws('/', e.installation_id, e.repository_id, e.user_id, (e.occurred_at AT TIME ZONE 'UTC')::date, e.kind, e.is_bot,
			count(*), COALESCE(sum((e.metadata->>'additions')::bigint), 0), COALESCE(sum((e.metadata->>'deletions')::bigint), 0))
		FROM contribution_events e JOIN repositories r ON r.github_id = e.repository_id AND r.installation_id = e.installation_id
		GROUP BY e.installation_id, e.repository_id, e.user_id, (e.occurred_at AT TIME ZONE 'UTC')::date, e.kind, e.is_bot`)
}

func (f fixture) storedRollups(t *testing.T) []string {
	t.Helper()
	return f.rollupRows(t, `SELECT concat_ws('/', installation_id, repository_id, user_id, day, kind, is_bot, event_count, additions, deletions)
		FROM contribution_daily_rollups`)
}

func (f fixture) rollupRows(t *testing.T, query string) []string {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func (f fixture) rollupsMatchRebuild(t *testing.T) bool {
	t.Helper()
	return slices.Equal(f.rebuiltRollups(t), f.storedRollups(t))
}

func (f fixture) assertRollupsMatchRebuild(t *testing.T) {
	t.Helper()
	if want, got := f.rebuiltRollups(t), f.storedRollups(t); !slices.Equal(want, got) {
		t.Fatalf("incremental rollups differ from a full rebuild:\nrebuild: %v\nstored:  %v", want, got)
	}
}

func daysAgo(n int) time.Time { return sourceTime.AddDate(0, 0, -n) }

func event(repository int64, id, kind, scope string, user int64, day int, additions int64) models.Contribution {
	login := map[int64]string{1001: "alice", 1002: "bob", 1003: "carol", 1004: "dave"}[user]
	e := models.Contribution{EventID: id, RepositoryID: repository, UserID: user, Login: login, Kind: kind, SourceScope: scope,
		OccurredAt: daysAgo(day).Add(time.Duration(len(id)) * time.Minute)}
	if additions > 0 {
		deletions := int64(1)
		e.Metadata.Additions, e.Metadata.Deletions = &additions, &deletions
	}
	return e
}

// publishedHistory is the events of repository 101 and 102 before each scenario. i1 and old are outside every
// later incremental pass: no pass completes issue:4, and old predates the commit lookback.
func publishedHistory() map[string]models.Contribution {
	events := map[string]models.Contribution{}
	for _, e := range []models.Contribution{
		event(101, "c1", "commit", "commits", 1001, 1, 5),
		event(101, "c2", "commit", "commits", 1001, 1, 3),
		event(101, "c3", "commit", "commits", 1001, 2, 2),
		event(101, "p1", "pr_open", "pull:8", 1001, 1, 0),
		event(101, "r1", "review", "pull:8", 1002, 3, 0),
		event(101, "r2", "review", "pull:8", 1002, 3, 0),
		event(101, "m1", "comment", "comment:9", 1003, 2, 0),
		event(101, "i1", "issue_open", "issue:4", 1001, 1, 0),
		event(101, "old", "commit", "commits", 1001, 60, 7),
		event(102, "x1", "commit", "commits", 1002, 1, 4),
	} {
		events[e.EventID] = e
	}
	return events
}

func pick(events map[string]models.Contribution, repository int64, ids ...string) []models.Contribution {
	var out []models.Contribution
	for _, id := range slices.Sorted(maps.Keys(events)) {
		if e := events[id]; e.RepositoryID == repository && (len(ids) == 0 || slices.Contains(ids, id)) {
			out = append(out, e)
		}
	}
	return out
}

// fullPass publishes one full pass of both repositories; repository 101 completes pull:8 and the comment kind.
func (f fixture) fullPass(t *testing.T, hour int, wantFullHistory bool, events map[string]models.Contribution) {
	t.Helper()
	run := f.begin(t, sourceTime.Add(time.Duration(hour)*time.Hour))
	if run.FullHistory != wantFullHistory {
		t.Fatalf("full history = %t, want %t", run.FullHistory, wantFullHistory)
	}
	f.claim(t, run, 101)
	f.claim(t, run, 102)
	f.stage(t, run.ID, 101, models.ContributionPage{Events: pick(events, 101), CompletedScopes: []string{"pull:8"},
		CompletedKinds: []string{"comment"}, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.stage(t, run.ID, 102, models.ContributionPage{Events: pick(events, 102), Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publish(t, run.ID)
}

// dirtyPass publishes one scoped refresh of scope in repository 101 with the given staged events.
func (f fixture) dirtyPass(t *testing.T, hour int, scope string, events []models.Contribution) {
	t.Helper()
	f.mark(t, scope, false, false)
	d := f.dirty(t, sourceTime.Add(time.Duration(hour)*time.Hour))
	if d == nil || d.SourceScope != scope {
		t.Fatalf("claimed %+v, want %s", d, scope)
	}
	f.claim(t, d.Run, 101)
	f.stage(t, d.Run.ID, 101, models.ContributionPage{Events: events, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publishDirty(t, d)
}

// seedHistory publishes publishedHistory through the first, full-history pass.
func seedHistory(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	f.fullPass(t, 1, true, publishedHistory())
	if len(f.storedRollups(t)) == 0 {
		t.Fatal("seeded history has no rollups")
	}
	f.assertRollupsMatchRebuild(t)
	return f
}

func (f fixture) eventValue(t *testing.T, id, column string) string {
	t.Helper()
	var value string
	if err := f.pool.QueryRow(t.Context(), `SELECT row(`+column+`)::text FROM contribution_events WHERE installation_id = 11 AND event_id = $1`, id).Scan(&value); err != nil {
		t.Fatalf("event %s: %v", id, err)
	}
	return value
}

type publicationScenario struct {
	name string
	// prepare changes the seeded state before the row versions are read.
	prepare func(t *testing.T, f fixture)
	// publish runs the scenario's publication after the seeded history.
	publish func(t *testing.T, f fixture, events map[string]models.Contribution)
	// ids are the event IDs of installation 11 after the publication.
	ids []string
	// rewrittenEvents are the keys of the kept events that the publication must rewrite.
	rewrittenEvents []string
	check           func(t *testing.T, f fixture)
}

func without(events map[string]models.Contribution, ids ...string) map[string]models.Contribution {
	out := maps.Clone(events)
	for _, id := range ids {
		delete(out, id)
	}
	return out
}

func changed(events map[string]models.Contribution, id string, change func(*models.Contribution)) map[string]models.Contribution {
	out := maps.Clone(events)
	e := out[id]
	change(&e)
	out[id] = e
	return out
}

var allIDs = []string{"c1", "c2", "c3", "i1", "m1", "old", "p1", "r1", "r2", "x1"}

func idsWithout(ids ...string) []string {
	return slices.DeleteFunc(slices.Clone(allIDs), func(id string) bool { return slices.Contains(ids, id) })
}

func fullScenario(events func(map[string]models.Contribution) map[string]models.Contribution) func(*testing.T, fixture, map[string]models.Contribution) {
	return func(t *testing.T, f fixture, base map[string]models.Contribution) {
		t.Helper()
		// The incremental pass does not return the events it does not cover.
		f.fullPass(t, 2, false, without(events(base), "i1", "old"))
	}
}

func dirtyScenario(scope string, events func(map[string]models.Contribution) []models.Contribution) func(*testing.T, fixture, map[string]models.Contribution) {
	return func(t *testing.T, f fixture, base map[string]models.Contribution) {
		t.Helper()
		f.dirtyPass(t, 2, scope, events(base))
	}
}

func same(events map[string]models.Contribution) map[string]models.Contribution { return events }

func TestPublicationRewritesOnlyChangedEventsAndRollupsAndMatchesRebuild(t *testing.T) {
	more := int64(9)
	scenarios := []publicationScenario{
		{name: "full pass unchanged republish", publish: fullScenario(same), ids: allIDs},
		{name: "full pass changed metadata", ids: allIDs, rewrittenEvents: []string{"11/101/c1"},
			publish: fullScenario(func(e map[string]models.Contribution) map[string]models.Contribution {
				return changed(e, "c1", func(c *models.Contribution) { c.Metadata.Additions = &more })
			})},
		{name: "full pass absent covered event", ids: idsWithout("r2"),
			publish: fullScenario(func(e map[string]models.Contribution) map[string]models.Contribution { return without(e, "r2") })},
		{name: "full pass last event of a bucket disappears", ids: idsWithout("c3"),
			publish: fullScenario(func(e map[string]models.Contribution) map[string]models.Contribution { return without(e, "c3", "m1") }),
			check: func(t *testing.T, f fixture) {
				t.Helper()
				// An unseen comment stays until its own read confirms it, so only the commit leaves its bucket.
				var queued bool
				if err := f.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM contribution_dirty_sources
					WHERE repository_id = 101 AND source_scope = 'comment:9')`).Scan(&queued); err != nil || !queued {
					t.Fatalf("unseen comment queued = %t, %v", queued, err)
				}
			}},
		{name: "full pass event moves to another user and empties its bucket", ids: allIDs, rewrittenEvents: []string{"11/101/m1"},
			publish: fullScenario(func(e map[string]models.Contribution) map[string]models.Contribution {
				return changed(e, "m1", func(c *models.Contribution) { c.UserID, c.Login = 1004, "dave" })
			}),
			check: func(t *testing.T, f fixture) {
				t.Helper()
				if got := f.eventValue(t, "m1", "user_id"); got != "(1004)" {
					t.Fatalf("moved event user = %s", got)
				}
			}},
		{name: "full pass event moves to another user sharing its bucket", ids: allIDs, rewrittenEvents: []string{"11/101/r1"},
			publish: fullScenario(func(e map[string]models.Contribution) map[string]models.Contribution {
				return changed(e, "r1", func(c *models.Contribution) { c.UserID, c.Login = 1001, "alice" })
			})},
		{name: "full pass event moves to another day", ids: allIDs, rewrittenEvents: []string{"11/101/c3"},
			publish: fullScenario(func(e map[string]models.Contribution) map[string]models.Contribution {
				return changed(e, "c3", func(c *models.Contribution) { c.OccurredAt = c.OccurredAt.AddDate(0, 0, -2) })
			})},
		{name: "full pass bot flag flips", ids: allIDs, rewrittenEvents: []string{"11/101/r1"},
			publish: fullScenario(func(e map[string]models.Contribution) map[string]models.Contribution {
				return changed(e, "r1", func(c *models.Contribution) { c.IsBot = true })
			})},
		{name: "full pass uncovered event changes source scope", ids: allIDs, rewrittenEvents: []string{"11/101/i1"},
			publish: func(t *testing.T, f fixture, base map[string]models.Contribution) {
				t.Helper()
				f.fullPass(t, 2, false, without(changed(base, "i1", func(c *models.Contribution) { c.SourceScope = "pull:4" }), "old"))
			},
			check: func(t *testing.T, f fixture) {
				t.Helper()
				if got := f.eventValue(t, "i1", "source_scope"); got != "(pull:4)" {
					t.Fatalf("source scope = %s", got)
				}
			}},
		{name: "full pass event moves to another repository", ids: allIDs,
			publish: fullScenario(func(e map[string]models.Contribution) map[string]models.Contribution {
				return changed(e, "x1", func(c *models.Contribution) { c.RepositoryID = 101 })
			}),
			check: func(t *testing.T, f fixture) {
				t.Helper()
				var repository int64
				if err := f.pool.QueryRow(t.Context(), `SELECT repository_id FROM contribution_events WHERE event_id = 'x1'`).Scan(&repository); err != nil || repository != 101 {
					t.Fatalf("moved event repository = %d, %v", repository, err)
				}
			}},
		{name: "full history pass unchanged heals only a drifted bucket", ids: allIDs,
			prepare: func(t *testing.T, f fixture) {
				t.Helper()
				f.exec(t, `UPDATE scoring_state SET input_version = 0 WHERE installation_id = 11`)
				f.exec(t, `UPDATE contribution_daily_rollups SET event_count = 7 WHERE installation_id = 11 AND kind = 'review'`)
				f.exec(t, `INSERT INTO contribution_daily_rollups (installation_id, repository_id, user_id, day, kind, is_bot, event_count, additions, deletions)
					VALUES (11, 102, 1004, '2020-01-01', 'comment', false, 1, 0, 0)`)
			},
			publish: func(t *testing.T, f fixture, base map[string]models.Contribution) {
				t.Helper()
				f.fullPass(t, 2, true, base)
			},
			check: func(t *testing.T, f fixture) {
				t.Helper()
				var stale int
				if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_daily_rollups WHERE user_id = 1004`).Scan(&stale); err != nil || stale != 0 {
					t.Fatalf("bucket without events survived a full-history pass: %d, %v", stale, err)
				}
			}},
		{name: "full history pass drops an absent event", ids: idsWithout("old"),
			publish: func(t *testing.T, f fixture, base map[string]models.Contribution) {
				t.Helper()
				f.exec(t, `UPDATE scoring_state SET input_version = 0 WHERE installation_id = 11`)
				f.fullPass(t, 2, true, without(base, "old"))
			}},
		{name: "scoped pass unchanged republish", ids: allIDs,
			publish: dirtyScenario("pull:8", func(e map[string]models.Contribution) []models.Contribution { return pick(e, 101, "p1", "r1", "r2") })},
		{name: "scoped pass changed metadata", ids: allIDs, rewrittenEvents: []string{"11/101/p1"},
			publish: dirtyScenario("pull:8", func(e map[string]models.Contribution) []models.Contribution {
				return pick(changed(e, "p1", func(c *models.Contribution) { c.Metadata.Additions = &more }), 101, "p1", "r1", "r2")
			})},
		{name: "scoped pass absent covered event", ids: idsWithout("r2"),
			publish: dirtyScenario("pull:8", func(e map[string]models.Contribution) []models.Contribution { return pick(e, 101, "p1", "r1") })},
		{name: "scoped pass last event of a bucket disappears", ids: idsWithout("p1"),
			publish: dirtyScenario("pull:8", func(e map[string]models.Contribution) []models.Contribution { return pick(e, 101, "r1", "r2") })},
		{name: "scoped pass deletes every event of its source", ids: idsWithout("p1", "r1", "r2"),
			publish: dirtyScenario("pull:8", func(map[string]models.Contribution) []models.Contribution { return nil })},
		{name: "scoped pass event moves to another user and empties its bucket", ids: allIDs, rewrittenEvents: []string{"11/101/p1"},
			publish: dirtyScenario("pull:8", func(e map[string]models.Contribution) []models.Contribution {
				return pick(changed(e, "p1", func(c *models.Contribution) { c.UserID, c.Login = 1004, "dave" }), 101, "p1", "r1", "r2")
			})},
		{name: "scoped pass event moves to another day", ids: allIDs, rewrittenEvents: []string{"11/101/r1"},
			publish: dirtyScenario("pull:8", func(e map[string]models.Contribution) []models.Contribution {
				return pick(changed(e, "r1", func(c *models.Contribution) { c.OccurredAt = c.OccurredAt.AddDate(0, 0, -2) }), 101, "p1", "r1", "r2")
			})},
		{name: "scoped pass bot flag flips", ids: allIDs, rewrittenEvents: []string{"11/101/r2"},
			publish: dirtyScenario("pull:8", func(e map[string]models.Contribution) []models.Contribution {
				return pick(changed(e, "r2", func(c *models.Contribution) { c.IsBot = true }), 101, "p1", "r1", "r2")
			})},
		{name: "scoped commit pass keeps the commit outside its window", ids: idsWithout("c3"), rewrittenEvents: []string{"11/101/c1", "11/101/c2"},
			publish: dirtyScenario("commits", func(e map[string]models.Contribution) []models.Contribution {
				e = changed(e, "c1", func(c *models.Contribution) { c.Metadata.Additions = &more })
				e = changed(e, "c2", func(c *models.Contribution) { c.OccurredAt = c.OccurredAt.AddDate(0, 0, -3) })
				return pick(e, 101, "c1", "c2")
			})},
	}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			f := seedHistory(t)
			if sc.prepare != nil {
				sc.prepare(t, f)
			}
			events, rollups := f.eventVersions(t), f.rollupVersions(t)
			sc.publish(t, f, publishedHistory())
			f.assertRollupsMatchRebuild(t)
			if got := f.ids(t); !slices.Equal(got, sc.ids) {
				t.Fatalf("events after publication = %v, want %v", got, sc.ids)
			}
			if got := assertRewritesOnlyChanges(t, "event", events, f.eventVersions(t)); !slices.Equal(got, sc.rewrittenEvents) {
				t.Errorf("rewritten events = %v, want %v", got, sc.rewrittenEvents)
			}
			assertRewritesOnlyChanges(t, "rollup", rollups, f.rollupVersions(t))
			if sc.check != nil {
				sc.check(t, f)
			}
		})
	}
}

// A scoped run claims only its source repository, so this writes the other repository's staged row directly.
func TestFullHistoryScopedPassRecomputesChangedBucketsOfAnotherRepository(t *testing.T) {
	f := seedHistory(t)
	f.mark(t, "commits", false, true)
	d := f.dirty(t, sourceTime.Add(2*time.Hour))
	if d == nil || d.SourceScope != "commits" || !d.Run.FullHistory {
		t.Fatalf("claimed %+v, want a full-history commits refresh", d)
	}
	f.claim(t, d.Run, 101)
	f.stage(t, d.Run.ID, 101, models.ContributionPage{Events: pick(publishedHistory(), 101, "c1", "c2", "c3", "old"),
		Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.exec(t, `INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase)
		SELECT run_id, 102, commits_since, activity_since, 'done' FROM contribution_run_repositories WHERE run_id = $1 AND repository_id = 101`, d.Run.ID)
	f.exec(t, `INSERT INTO staged_contributions (run_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
		SELECT $1, repository_id, event_id, user_id, user_login, kind, occurred_at - interval '4 days', is_bot, metadata, source_scope
		FROM contribution_events WHERE installation_id = 11 AND event_id = 'x1'`, d.Run.ID)
	f.publishDirty(t, d)
	if got := f.eventValue(t, "x1", "(occurred_at AT TIME ZONE 'UTC')::date"); got != "(2026-10-27)" {
		t.Fatalf("staged row of the other repository was not published: %s", got)
	}
	f.assertRollupsMatchRebuild(t)
}

// bulkHistory is one event in each of n buckets of repository 101, spread over users and days, shifted by offset days.
func bulkHistory(n, offset int) map[string]models.Contribution {
	events := map[string]models.Contribution{}
	for i := range n {
		id := "b" + strconv.Itoa(i)
		additions := int64(i%7 + 1)
		deletions := int64(1)
		events[id] = models.Contribution{EventID: id, RepositoryID: 101, UserID: int64(5000 + i%50), Login: "user" + strconv.Itoa(i%50),
			Kind: "comment", SourceScope: "comment:" + strconv.Itoa(i+1), OccurredAt: daysAgo(i/50 + offset),
			Metadata: models.ContributionMetadata{Additions: &additions, Deletions: &deletions}}
	}
	return events
}

func TestPublicationOfManyChangedBucketsMatchesRebuild(t *testing.T) {
	const n = 3000
	f := newFixture(t)
	f.fullPass(t, 1, true, bulkHistory(n, 1))
	f.assertRollupsMatchRebuild(t)
	// Every event moves to a day with no events yet, so each pass empties n buckets and fills n others.
	start := time.Now()
	f.fullPass(t, 2, false, bulkHistory(n, 1+n/50))
	t.Logf("incremental pass over %d changed buckets: %s", 2*n, time.Since(start))
	f.assertRollupsMatchRebuild(t)
	f.exec(t, `UPDATE scoring_state SET input_version = 0 WHERE installation_id = 11`)
	start = time.Now()
	f.fullPass(t, 3, true, bulkHistory(n, 1+2*n/50))
	t.Logf("full-history pass over %d changed buckets: %s", 2*n, time.Since(start))
	f.assertRollupsMatchRebuild(t)
}
