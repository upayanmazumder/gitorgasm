use gitorgasm_scoring::{
    ContributorScore, FilterPreset, ScoreQuery, ScoringCatalog, SignalFilter, SignalType, TeamMembership,
};

use crate::common::{assert_score, signal};

#[test]
fn filters_search_and_rules_compose_before_scoring() {
    let mut catalog = ScoringCatalog::default();
    let at = "2026-01-06T10:00:00Z";
    let mut bot = signal(3, "build-bot", "api", SignalType::Commit, at);
    bot.metadata.is_bot = Some(true);
    catalog
        .replace_organization(
            "org",
            vec![
                signal(1, "Alice", "api", SignalType::Commit, at),
                signal(1, "Alice", "api", SignalType::Review, "2026-01-06T11:00:00Z"),
                signal(2, "bob", "web", SignalType::Commit, at),
                bot,
            ],
            vec![],
            vec![],
        )
        .unwrap();
    let mut query = ScoreQuery {
        filter: SignalFilter {
            preset: FilterPreset::Code,
            users: vec![1, 2, 3],
            repositories: vec!["api".into()],
            kinds: vec![SignalType::Commit],
            exclude_bots: true,
            search: Some("ALIce".into()),
        },
        ..ScoreQuery::default()
    };
    let rows = &catalog.query("org", &query).unwrap().contributors;
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].user_login, "Alice");
    assert_score(rows[0].totals.score, 1.0);
    query
        .rules
        .base_points
        .iter_mut()
        .find(|r| r.kind == SignalType::Commit)
        .unwrap()
        .points = 8.0;
    assert_score(catalog.query("org", &query).unwrap().contributors[0].totals.score, 8.0);
    query.filter.search = Some("API".into());
    assert_eq!(
        catalog.query("org", &query).unwrap().contributors[0].user_login,
        "Alice"
    );
    query.filter.preset = FilterPreset::Reviews;
    assert_eq!(
        catalog.query("org", &query).unwrap().contributors,
        [] as [ContributorScore; 0]
    );
}

#[test]
fn team_scores_use_filtered_signals_but_retain_membership_rows() {
    let mut catalog = ScoringCatalog::default();
    let at = "2026-01-06T10:00:00Z";
    let member = |user_id, team_slug: &str| TeamMembership {
        user_id,
        team_slug: team_slug.into(),
        team_name: team_slug.into(),
        repository_names: None,
    };
    catalog
        .replace_organization(
            "org",
            vec![
                signal(1, "alice", "api", SignalType::Commit, at),
                signal(2, "bob", "web", SignalType::Commit, at),
            ],
            vec![],
            vec![member(1, "shared"), member(2, "shared"), member(2, "web-only")],
        )
        .unwrap();
    let mut query = ScoreQuery::default();
    query.filter.repositories.push("api".into());
    let teams = &catalog.query("org", &query).unwrap().teams;
    assert_score(
        teams
            .iter()
            .find(|team| team.team_slug == "shared")
            .unwrap()
            .totals
            .score,
        1.0,
    );
    assert_score(
        teams
            .iter()
            .find(|team| team.team_slug == "web-only")
            .unwrap()
            .totals
            .score,
        0.0,
    );
    assert_eq!(
        teams
            .iter()
            .find(|team| team.team_slug == "shared")
            .unwrap()
            .member_count,
        2
    );
}

#[test]
fn query_json_uses_explicit_periods_and_defaults() {
    let default: ScoreQuery = serde_json::from_str("{}").unwrap();
    assert_eq!(default, ScoreQuery::default());
    let query: ScoreQuery = serde_json::from_str(
        r#"{
        "period": {"kind": "preset", "preset": "last30_days", "as_of": "2026-01-31T00:00:00Z"},
        "filter": {"preset": "issues", "excludeBots": true, "kinds": ["issue_open"]}
    }"#,
    )
    .unwrap();
    assert_eq!(query.filter.preset, FilterPreset::Issues);
    assert!(query.filter.exclude_bots);
    assert_eq!(query.filter.kinds, vec![SignalType::IssueOpen]);
    assert_eq!(
        serde_json::from_value::<ScoreQuery>(serde_json::to_value(query.clone()).unwrap()).unwrap(),
        query
    );
    assert!(serde_json::from_str::<ScoreQuery>(r#"{"period":{"kind":"preset","preset":"today"}}"#).is_err());
    assert!(serde_json::from_str::<ScoreQuery>(r#"{"filter":{"exclude_bots":true}}"#).is_err());
}

fn filter_catalog(with_bot: bool) -> ScoringCatalog {
    let at = "2026-01-06T10:00:00Z";
    let mut signals = vec![
        signal(1, "Alice", "api", SignalType::Commit, at),
        signal(1, "Alice", "api", SignalType::Review, "2026-01-06T11:00:00Z"),
        signal(2, "bob", "web", SignalType::Commit, at),
        signal(4, "carol", "Api", SignalType::Commit, at),
    ];
    if with_bot {
        let mut bot = signal(3, "build-bot", "api", SignalType::Commit, at);
        bot.metadata.is_bot = Some(true);
        signals.push(bot);
    }
    let mut catalog = ScoringCatalog::default();
    catalog.replace_organization("org", signals, vec![], vec![]).unwrap();
    catalog
}

#[test]
fn duplicate_filter_entries_leave_scoreboards_unchanged() {
    let mut catalog = filter_catalog(true);
    let mut duplicated = ScoreQuery {
        filter: SignalFilter {
            users: vec![1, 2, 1],
            repositories: vec!["api".into(), "web".into(), "api".into()],
            kinds: vec![SignalType::Commit, SignalType::Commit, SignalType::Review],
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };
    let mut deduped = duplicated.clone();
    deduped.filter.users = vec![1, 2];
    deduped.filter.repositories = vec!["api".into(), "web".into()];
    deduped.filter.kinds = vec![SignalType::Commit, SignalType::Review];

    let deduped_rows = catalog.query("org", &deduped).unwrap().clone();
    let duplicated_rows = catalog.query("org", &duplicated).unwrap().clone();
    assert_eq!(deduped_rows, duplicated_rows);

    duplicated.filter.users.push(9);
    let extra_user_rows = catalog.query("org", &duplicated).unwrap().clone();
    assert_eq!(deduped_rows, extra_user_rows);
}

#[test]
fn empty_filter_fields_accept_every_signal() {
    let mut catalog = filter_catalog(true);
    let all_kinds = vec![SignalType::Commit, SignalType::Review];
    let explicit = ScoreQuery {
        filter: SignalFilter {
            users: vec![1, 2, 3, 4],
            repositories: vec!["api".into(), "web".into(), "Api".into()],
            kinds: all_kinds,
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };

    let default_rows = catalog.query("org", &ScoreQuery::default()).unwrap().clone();
    let explicit_rows = catalog.query("org", &explicit).unwrap().clone();
    assert_eq!(default_rows, explicit_rows);
}

#[test]
fn repository_filter_is_case_sensitive() {
    let mut catalog = filter_catalog(true);
    let with_repo = |repo: &str| ScoreQuery {
        filter: SignalFilter {
            repositories: vec![repo.into()],
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };

    let lowercase = catalog.query("org", &with_repo("api")).unwrap().clone();
    let uppercase = catalog.query("org", &with_repo("Api")).unwrap().clone();
    let missing = catalog.query("org", &with_repo("API")).unwrap().clone();

    assert_eq!(
        lowercase
            .repositories
            .iter()
            .map(|row| row.repo_name.as_str())
            .collect::<Vec<_>>(),
        ["api"]
    );
    assert_eq!(
        uppercase
            .repositories
            .iter()
            .map(|row| row.repo_name.as_str())
            .collect::<Vec<_>>(),
        ["Api"]
    );
    assert_eq!(missing.repositories, []);
    assert_eq!(missing.contributors, []);

    let mut uppercase_only = ScoringCatalog::default();
    uppercase_only
        .replace_organization(
            "org",
            vec![signal(4, "carol", "Api", SignalType::Commit, "2026-01-06T10:00:00Z")],
            vec![],
            vec![],
        )
        .unwrap();
    let uppercase_expected = uppercase_only.query("org", &ScoreQuery::default()).unwrap().clone();
    assert_eq!(uppercase_expected, uppercase);
}

#[test]
fn bot_exclusion_matches_catalog_without_bots() {
    let mut with_bot = filter_catalog(true);
    let mut without_bot = filter_catalog(false);
    let excluding = ScoreQuery {
        filter: SignalFilter {
            exclude_bots: true,
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };

    let excluded = with_bot.query("org", &excluding).unwrap().clone();
    let catalog_without_bots = without_bot.query("org", &ScoreQuery::default()).unwrap().clone();
    assert_eq!(catalog_without_bots, excluded);
    assert!(!excluded.contributors.iter().any(|row| row.user_login == "build-bot"));
    assert!(
        catalog_without_bots
            .contributors
            .iter()
            .all(|row| row.user_login != "build-bot")
    );
    let catalog_with_bots = with_bot.query("org", &ScoreQuery::default()).unwrap().clone();
    assert!(
        catalog_with_bots
            .contributors
            .iter()
            .any(|row| row.user_login == "build-bot")
    );
}

#[test]
fn search_trims_whitespace_and_ignores_ascii_case() {
    let mut catalog = filter_catalog(true);
    let with_search = |search: &str| ScoreQuery {
        filter: SignalFilter {
            search: Some(search.into()),
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };

    let plain = catalog.query("org", &with_search("api")).unwrap().clone();
    let padded = catalog.query("org", &with_search("  api  ")).unwrap().clone();
    assert_eq!(plain, padded);

    let lowercase = catalog.query("org", &with_search("alice")).unwrap().clone();
    let uppercase = catalog.query("org", &with_search("  ALICE  ")).unwrap().clone();
    assert_eq!(lowercase, uppercase);

    let default_rows = catalog.query("org", &ScoreQuery::default()).unwrap().clone();
    let blank = catalog.query("org", &with_search(" \t ")).unwrap().clone();
    assert_eq!(default_rows, blank);

    let matched = catalog.query("org", &with_search("  api  ")).unwrap().clone();
    assert!(matched.contributors.iter().all(|row| row.user_login != "bob"));
}
