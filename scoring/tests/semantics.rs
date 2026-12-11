//! Checks scoring rules, shared totals, and team scope.
#![allow(clippy::float_cmp)]

use gitorgasm_scoring::{
    Metadata, Ruleset, ScoreQuery, ScoringCatalog, ScoringError, Signal, SignalType, TeamDefinition, TeamMembership,
    team_leaderboard,
};

fn signal(user_id: i64, kind: SignalType, repo: &str, timestamp: &str) -> Signal {
    Signal {
        user_id,
        user_login: format!("user-{user_id}"),
        kind,
        repo: repo.into(),
        event_timestamp: timestamp.into(),
        metadata: Metadata::default(),
    }
}

#[test]
fn balanced_defaults_reward_review_and_pr_without_double_scoring_across_views() {
    let at = "2026-01-05T10:00:00Z";
    let mut bot = signal(1, SignalType::PrMerge, "org/api", at);
    bot.metadata.is_bot = Some(true);
    let mut self_review = signal(2, SignalType::Review, "org/api", at);
    self_review.metadata.is_self_review = Some(true);
    let signals = vec![
        signal(1, SignalType::Commit, "org/api", at),
        signal(1, SignalType::PrOpen, "org/api", at),
        signal(1, SignalType::PrMerge, "org/api", at),
        signal(2, SignalType::Review, "org/api", at),
        signal(2, SignalType::IssueOpen, "org/api", at),
        signal(2, SignalType::IssueClose, "org/api", at),
        bot,
        self_review,
    ];
    let teams = vec![
        TeamDefinition {
            team_slug: "dev".into(),
            team_name: "Developers".into(),
            repository_names: Some(vec!["org/api".into()]),
        },
        TeamDefinition {
            team_slug: "other".into(),
            team_name: "Other repository".into(),
            repository_names: Some(vec!["other/api".into()]),
        },
        TeamDefinition {
            team_slug: "unassigned".into(),
            team_name: "No repositories".into(),
            repository_names: Some(vec![]),
        },
        TeamDefinition {
            team_slug: "empty".into(),
            team_name: "No members".into(),
            repository_names: Some(vec!["org/api".into()]),
        },
    ];
    let memberships =
        [(1, "dev"), (2, "dev"), (1, "dev"), (1, "other"), (1, "unassigned")].map(|(user_id, slug)| TeamMembership {
            user_id,
            team_slug: slug.into(),
            team_name: "Membership name must not replace definition".into(),
            repository_names: None,
        });
    let mut catalog = ScoringCatalog::default();
    catalog
        .replace_organization("org", signals, teams, memberships.into())
        .unwrap();
    let scored = catalog.query("org", &ScoreQuery::default()).unwrap();
    assert_eq!(scored.contributors.len(), 2);
    assert_eq!(scored.contributors[0].user_id, 1);
    assert_eq!(scored.contributors[0].totals.score, 9.0);
    assert_eq!(scored.contributors[1].user_id, 2);
    assert_eq!(scored.contributors[1].totals.score, 6.0);
    assert_eq!(scored.repositories.len(), 1);
    assert_eq!(scored.repositories[0].repo_name, "org/api");
    assert_eq!(scored.repositories[0].totals.score, 15.0);
    assert_eq!(scored.teams.len(), 4);
    assert_eq!(scored.teams[0].team_slug, "dev");
    assert_eq!(scored.teams[0].team_name, "Developers");
    assert_eq!(scored.teams[0].totals, scored.repositories[0].totals);
    assert_eq!(scored.teams[0].member_count, 2);
    for (row, (slug, members)) in scored.teams[1..]
        .iter()
        .zip([("other", 1), ("unassigned", 1), ("empty", 0)])
    {
        assert_eq!(row.team_slug, slug);
        assert_eq!(row.member_count, members);
        assert_eq!(row.totals.score, 0.0);
        assert_eq!(row.totals.counts.commits, 0);
        assert_eq!(row.totals.counts.pull_requests, 0);
        assert_eq!(row.totals.counts.reviews, 0);
    }
    assert_eq!(scored.repositories[0].totals.counts.pull_requests, 3);
    assert_eq!(scored.repositories[0].totals.counts.reviews, 2);
    assert_eq!(scored.repositories[0].totals.counts.issues, 2);
}

#[test]
fn membership_only_teams_distinguish_unrestricted_empty_and_qualified_repositories() {
    let signals = [signal(7, SignalType::Commit, "org/api", "2026-01-05T10:00:00Z")];
    let membership = |slug: &str, repository_names| TeamMembership {
        user_id: 7,
        team_slug: slug.into(),
        team_name: slug.into(),
        repository_names,
    };
    let memberships = [
        membership("unrestricted", None),
        membership("assigned", Some(vec!["org/api".into()])),
        membership("no-repositories", Some(vec![])),
        membership("other-owner", Some(vec!["other/api".into()])),
    ];
    let rows = team_leaderboard(&signals, &Ruleset::balanced_default(), &[], &memberships).unwrap();
    assert_eq!(
        rows.iter()
            .map(|row| (row.team_slug.as_str(), row.totals.score, row.member_count))
            .collect::<Vec<_>>(),
        vec![
            ("unrestricted", 1.0, 1),
            ("assigned", 1.0, 1),
            ("no-repositories", 0.0, 1),
            ("other-owner", 0.0, 1)
        ]
    );
}

#[test]
fn definitions_override_membership_restrictions_and_change_cached_team_results() {
    let signals = vec![signal(1, SignalType::Commit, "org/api", "2026-01-05T10:00:00Z")];
    let membership = TeamMembership {
        user_id: 1,
        team_slug: "dev".into(),
        team_name: "Old name".into(),
        repository_names: Some(vec!["org/api".into()]),
    };
    let definition = |repository_names| TeamDefinition {
        team_slug: "dev".into(),
        team_name: "Developers".into(),
        repository_names,
    };
    let mut catalog = ScoringCatalog::default();
    catalog
        .replace_organization(
            "org",
            signals.clone(),
            vec![definition(Some(vec![]))],
            vec![membership.clone()],
        )
        .unwrap();
    let query = ScoreQuery::default();
    let first = catalog.query("org", &query).unwrap().clone();
    assert_eq!(first.teams[0].team_name, "Developers");
    assert_eq!(first.teams[0].totals.score, 0.0);
    assert_eq!(first.teams[0].member_count, 1);
    assert_eq!(catalog.query("org", &query).unwrap(), &first);
    catalog
        .replace_organization("org", signals, vec![definition(None)], vec![membership])
        .unwrap();
    let second = catalog.query("org", &query).unwrap();
    assert_eq!(second.teams[0].totals.score, 1.0);
    assert_eq!(second.contributors, first.contributors);
    assert_eq!(second.repositories, first.repositories);
}

#[test]
fn equal_timestamp_quotas_and_equal_scores_retain_input_and_definition_order() {
    use gitorgasm_scoring::DailyQuota;

    let at = "2026-01-05T10:00:00Z";
    let signals = vec![
        signal(1, SignalType::Commit, "org/z", at),
        signal(1, SignalType::Commit, "org/a", at),
    ];
    let definitions = ["z", "a"].map(|slug| TeamDefinition {
        team_slug: slug.into(),
        team_name: slug.into(),
        repository_names: None,
    });
    let memberships = ["a", "z"].map(|slug| TeamMembership {
        user_id: 1,
        team_slug: slug.into(),
        team_name: slug.into(),
        repository_names: None,
    });
    let mut catalog = ScoringCatalog::default();
    catalog
        .replace_organization("org", signals, definitions.into(), memberships.into())
        .unwrap();
    let mut query = ScoreQuery::default();
    query.rules.daily_quotas = vec![DailyQuota {
        kind: SignalType::Commit,
        limit: 1,
    }];
    let first = catalog.query("org", &query).unwrap().clone();
    assert_eq!(first.repositories[0].repo_name, "org/z");
    assert_eq!(first.repositories[0].totals.score, 1.0);
    assert_eq!(first.repositories[1].repo_name, "org/a");
    assert_eq!(first.repositories[1].totals.score, 0.0);
    assert_eq!(first.teams[0].team_slug, "z");
    assert_eq!(first.teams[1].team_slug, "a");
    assert_eq!(first.teams[0].totals.score, 1.0);
    assert_eq!(first.teams[1].totals.score, 1.0);
    assert_eq!([first.teams[0].rank, first.teams[1].rank], [1, 1]);
    catalog.clear_cache("org").unwrap();
    assert_eq!(catalog.query("org", &query).unwrap(), &first);
}

#[test]
fn bots_and_self_reviews_count_but_do_not_score() {
    let at = "2026-01-05T10:00:00Z";
    let mut bot = signal(1, SignalType::PrMerge, "api", at);
    bot.metadata.is_bot = Some(true);
    let mut review = signal(1, SignalType::Review, "api", at);
    review.metadata.is_self_review = Some(true);
    let mut catalog = ScoringCatalog::default();
    catalog
        .replace_organization("org", vec![bot, review], vec![], vec![])
        .unwrap();
    let totals = &catalog.query("org", &ScoreQuery::default()).unwrap().contributors[0].totals;
    assert_eq!(totals.score, 0.0);
    assert_eq!(totals.counts.pull_requests, 1);
    assert_eq!(totals.counts.reviews, 1);
}

#[test]
fn daily_quota_and_weekly_decay_follow_utc_calendar() {
    let mut signals = Vec::new();
    for day in 5..=7 {
        for hour in 0..10 {
            signals.push(signal(
                1,
                SignalType::Commit,
                "api",
                &format!("2026-01-{day:02}T{hour:02}:00:00Z"),
            ));
        }
    }
    signals.push(signal(1, SignalType::Commit, "api", "2026-01-07T11:00:00Z"));
    // Sunday offset is Monday UTC; it falls into the following UTC day/week.
    signals.push(signal(1, SignalType::Commit, "api", "2026-01-11T23:30:00-02:00"));
    let mut catalog = ScoringCatalog::default();
    catalog.replace_organization("org", signals, vec![], vec![]).unwrap();
    let row = &catalog.query("org", &ScoreQuery::default()).unwrap().contributors[0];
    // 20 full points, 10 decayed (0.95 down to 0.5), one new-week point.
    assert!((row.totals.score - 28.25).abs() < 1e-9);
    assert_eq!(row.totals.counts.commits, 32);
}

#[test]
fn rules_reject_non_finite_or_negative_inputs_and_scores_count_all_events() {
    let mut catalog = ScoringCatalog::default();
    let signals = vec![signal(1, SignalType::Commit, "api", "2026-01-05T10:00:00Z")];
    catalog.replace_organization("org", signals, vec![], vec![]).unwrap();
    let mut query = ScoreQuery::default();
    query.rules.base_points[0].points = -1.0;
    assert_eq!(
        catalog.query("org", &query),
        Err(ScoringError::InvalidRule("basePoints.points"))
    );
    query.rules.base_points[0].points = f64::INFINITY;
    assert_eq!(
        catalog.query("org", &query),
        Err(ScoringError::NonFiniteRule("basePoints.points"))
    );
    assert_eq!(catalog.cache_stats("org").unwrap().entries, 0);
    assert_eq!(Ruleset::balanced_default().base_points[0].points, 1.0);
}

#[test]
fn teams_apply_repository_scope_once_per_user() {
    let signals = vec![
        signal(1, SignalType::PrOpen, "api", "2026-01-05T10:00:00Z"),
        signal(1, SignalType::PrOpen, "web", "2026-01-05T11:00:00Z"),
    ];
    let membership = TeamMembership {
        user_id: 1,
        team_slug: "one".into(),
        team_name: "One".into(),
        repository_names: Some(vec!["api".into()]),
    };
    let mut catalog = ScoringCatalog::default();
    catalog
        .replace_organization("org", signals, vec![], vec![membership.clone(), membership])
        .unwrap();
    let scored = catalog.query("org", &ScoreQuery::default()).unwrap();
    assert_eq!(scored.contributors[0].totals.score, 8.0);
    assert_eq!(scored.teams[0].totals.score, 4.0);
    assert_eq!(scored.teams[0].member_count, 1);
}

#[test]
fn utc_day_month_rollovers_reset_quotas_and_first_activity_multipliers() {
    use gitorgasm_scoring::{DailyQuota, MultiplierKind, MultiplierRule};

    let signals = vec![
        signal(1, SignalType::Commit, "api", "2024-03-01T01:59:59.999999999+02:00"),
        signal(1, SignalType::Commit, "api", "2024-02-29T23:59:59.999999998Z"),
        signal(1, SignalType::Commit, "api", "2024-03-01T00:00:00Z"),
        signal(1, SignalType::Commit, "api", "2024-02-29T23:00:00-01:00"),
    ];
    let membership = TeamMembership {
        user_id: 1,
        team_slug: "dev".into(),
        team_name: "Development".into(),
        repository_names: None,
    };
    let mut catalog = ScoringCatalog::default();
    catalog
        .replace_organization("org", signals, vec![], vec![membership])
        .unwrap();
    let mut query = ScoreQuery::default();
    query.rules.daily_quotas = vec![DailyQuota {
        kind: SignalType::Commit,
        limit: 1,
    }];
    query.rules.multipliers = vec![MultiplierRule {
        kind: MultiplierKind::FirstActivity,
        factor: 3.0,
        applies_to: vec![SignalType::Commit],
    }];
    let boards = catalog.query("org", &query).unwrap();
    for totals in [
        &boards.contributors[0].totals,
        &boards.repositories[0].totals,
        &boards.teams[0].totals,
    ] {
        assert_eq!(totals.score, 6.0);
        assert_eq!(totals.counts.commits, 4);
    }
}

#[test]
fn iso_week_counts_continue_across_calendar_year_then_reset_on_monday() {
    let signals = vec![
        signal(1, SignalType::Commit, "api", "2020-12-31T23:59:59Z"),
        signal(1, SignalType::Commit, "api", "2021-01-01T00:00:00Z"),
        signal(1, SignalType::Commit, "api", "2021-01-03T23:00:00-01:00"),
    ];
    let mut catalog = ScoringCatalog::default();
    catalog.replace_organization("org", signals, vec![], vec![]).unwrap();
    let mut query = ScoreQuery::default();
    query.rules.diminishing_returns.weekly_threshold = 1;
    query.rules.diminishing_returns.decay_factor = 0.5;
    let boards = catalog.query("org", &query).unwrap();
    assert_eq!(boards.contributors[0].totals.score, 2.5);
    assert_eq!(boards.contributors[0].totals.counts.commits, 3);
}

#[test]
fn nanosecond_order_and_equal_instant_input_order_choose_latest_login() {
    let mut later = signal(1, SignalType::Commit, "api", "2024-02-29T23:59:59.123000002Z");
    later.user_login = "later".into();
    let mut earlier = signal(1, SignalType::Commit, "api", "2024-02-29T23:59:59.123000001Z");
    earlier.user_login = "earlier".into();
    let mut tied = signal(1, SignalType::Commit, "api", "2024-03-01T01:59:59.123000002+02:00");
    tied.user_login = "last-tied".into();
    let mut catalog = ScoringCatalog::default();
    catalog
        .replace_organization("org", vec![later, earlier, tied], vec![], vec![])
        .unwrap();
    let boards = catalog.query("org", &ScoreQuery::default()).unwrap();
    assert_eq!(boards.contributors[0].user_login, "last-tied");
    assert_eq!(boards.contributors[0].totals.score, 3.0);
}

#[test]
fn rules_reject_unknown_nested_fields() {
    let mut base_unknown: serde_json::Value = serde_json::to_value(ScoreQuery::default()).unwrap();
    base_unknown["rules"]["diminishingReturns"]["extra"] = serde_json::json!(1);
    assert!(serde_json::from_value::<ScoreQuery>(base_unknown).is_err());
}
