//! Checks team definitions, membership precedence, and repository scope.
#![allow(clippy::float_cmp)]

use gitorgasm_scoring::{
    Ruleset, ScoreQuery, ScoringCatalog, SignalType, TeamDefinition, TeamMembership, team_leaderboard,
};

mod common;
use crate::common::user_signal as signal;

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
