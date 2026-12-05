//! Property checks over bounded rules, signals and periods.
#![allow(clippy::float_cmp)]

use gitorgasm_scoring::{
    Metadata, Period, PeriodInstant, Ruleset, ScoreQuery, ScoringCatalog, Signal, SignalType, ZeroPointCondition,
    ZeroPointKind,
};
use proptest::prelude::*;

const KINDS: [SignalType; 10] = [
    SignalType::Commit,
    SignalType::PrOpen,
    SignalType::PrMerge,
    SignalType::PrCloseNoMerge,
    SignalType::IssueOpen,
    SignalType::IssueClose,
    SignalType::Review,
    SignalType::ReviewComment,
    SignalType::Comment,
    SignalType::Spam,
];

/// Kinds that never carry a penalty, so their scores are nonnegative.
const REWARD_KINDS: [SignalType; 8] = [
    SignalType::Commit,
    SignalType::PrOpen,
    SignalType::PrMerge,
    SignalType::IssueOpen,
    SignalType::IssueClose,
    SignalType::Review,
    SignalType::ReviewComment,
    SignalType::Comment,
];

/// 2026-01-01T00:00:00Z.
const BASE: i64 = 1_767_225_600;
const SPAN_SECONDS: i64 = 60 * 86_400;

fn timestamp(offset: i64) -> String {
    time::OffsetDateTime::from_unix_timestamp(BASE + offset)
        .unwrap()
        .format(&time::format_description::well_known::Rfc3339)
        .unwrap()
}

fn instant(offset: i64) -> PeriodInstant {
    timestamp(offset).parse().unwrap()
}

fn signal_strategy(kinds: &'static [SignalType]) -> impl Strategy<Value = Signal> {
    (
        1..=6_i64,
        0..kinds.len(),
        0..4_usize,
        0..SPAN_SECONDS,
        proptest::option::of(any::<bool>()),
        proptest::option::of(prop::sample::select(vec!["approved", "commented", "changes_requested"])),
    )
        .prop_map(move |(user_id, kind, repo, offset, is_bot, state)| Signal {
            user_id,
            user_login: format!("user-{user_id}"),
            kind: kinds[kind],
            repo: format!("org/repo-{repo}"),
            event_timestamp: timestamp(offset),
            metadata: Metadata {
                is_bot,
                state: state.map(str::to_owned),
                ..Metadata::default()
            },
        })
}

fn rules_strategy() -> impl Strategy<Value = Ruleset> {
    (
        prop::collection::vec(0.0..=100.0_f64, KINDS.len()),
        prop::collection::vec(0.0..=10.0_f64, 0..4),
        prop::collection::vec(0.0..=10.0_f64, 3),
        -100.0..=0.0_f64,
        -100.0..=0.0_f64,
        any::<bool>(),
    )
        .prop_map(|(points, factors, weights, spam, closed, bots)| {
            // Quarter steps keep values exactly representable through JSON round trips.
            let q = |value: f64| (value * 4.0).round() / 4.0;
            let (points, factors, weights): (Vec<_>, Vec<_>, Vec<_>) = (
                points.into_iter().map(q).collect(),
                factors.into_iter().map(q).collect(),
                weights.into_iter().map(q).collect(),
            );
            let (spam, closed) = (q(spam), q(closed));
            let mut rules = Ruleset::balanced_default();
            for (rule, points) in rules.base_points.iter_mut().zip(&points) {
                rule.points = *points;
            }
            for (rule, factor) in rules.multipliers.iter_mut().zip(&factors) {
                rule.factor = *factor;
            }
            for (weight, value) in rules.review_state_weights.iter_mut().zip(&weights) {
                weight.weight = *value;
            }
            rules.spam_penalty = spam;
            rules.pr_closed_no_merge_penalty = closed;
            rules.zero_point_conditions.push(ZeroPointCondition {
                kind: ZeroPointKind::BotActivity,
                enabled: bots,
            });
            rules
        })
}

fn score(signals: Vec<Signal>, query: &ScoreQuery) -> gitorgasm_scoring::Scoreboards {
    let mut catalog = ScoringCatalog::default();
    catalog.replace_organization("org", signals, vec![], vec![]).unwrap();
    catalog.query("org", query).unwrap().clone()
}

fn assert_competition_ranks(rows: &[(f64, u32)]) {
    for (i, (score, rank)) in rows.iter().enumerate() {
        let above = rows.iter().filter(|(other, _)| other > score).count();
        assert_eq!(*rank as usize, above + 1, "row {i}");
        for (other, other_rank) in rows {
            assert_eq!(other == score, other_rank == rank);
        }
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(64))]

    #[test]
    fn reward_totals_are_finite_and_nonnegative(
        signals in prop::collection::vec(signal_strategy(&REWARD_KINDS), 0..60),
        rules in rules_strategy(),
    ) {
        let query = ScoreQuery { rules, ..ScoreQuery::default() };
        let boards = score(signals, &query);
        for row in &boards.contributors {
            prop_assert!(row.totals.score.is_finite());
            prop_assert!(row.totals.score >= 0.0);
        }
        for row in &boards.repositories {
            prop_assert!(row.totals.score.is_finite());
            prop_assert!(row.totals.score >= 0.0);
        }
    }

    #[test]
    fn narrower_periods_never_increase_counts(
        signals in prop::collection::vec(signal_strategy(&KINDS), 0..60),
        outer in (0..SPAN_SECONDS / 2, SPAN_SECONDS / 2 + 1..=SPAN_SECONDS),
        inner in (0..=SPAN_SECONDS, 0..=SPAN_SECONDS),
    ) {
        let (lo, hi) = (inner.0.min(inner.1), inner.0.max(inner.1));
        let start = lo.max(outer.0);
        let end = hi.min(outer.1);
        prop_assume!(start < end);
        let wide = ScoreQuery {
            period: Period::Custom { start: instant(outer.0), end: instant(outer.1) },
            ..ScoreQuery::default()
        };
        let narrow = ScoreQuery {
            period: Period::Custom { start: instant(start), end: instant(end) },
            ..ScoreQuery::default()
        };
        let wide = score(signals.clone(), &wide);
        let narrow = score(signals, &narrow);
        for row in &narrow.contributors {
            let outer_row = wide.contributors.iter().find(|w| w.user_id == row.user_id);
            prop_assert!(outer_row.is_some());
            let (a, b) = (&row.totals.counts, &outer_row.unwrap().totals.counts);
            prop_assert!(a.commits <= b.commits);
            prop_assert!(a.pull_requests <= b.pull_requests);
            prop_assert!(a.reviews <= b.reviews);
            prop_assert!(a.review_comments <= b.review_comments);
            prop_assert!(a.issues <= b.issues);
            prop_assert!(a.comments <= b.comments);
        }
    }

    #[test]
    fn ranks_follow_competition_ranking(
        signals in prop::collection::vec(signal_strategy(&KINDS), 0..60),
        rules in rules_strategy(),
    ) {
        let query = ScoreQuery { rules, ..ScoreQuery::default() };
        let boards = score(signals, &query);
        let contributors: Vec<_> = boards.contributors.iter().map(|r| (r.totals.score, r.rank)).collect();
        assert_competition_ranks(&contributors);
        let repositories: Vec<_> = boards.repositories.iter().map(|r| (r.totals.score, r.rank)).collect();
        assert_competition_ranks(&repositories);
    }

    #[test]
    fn score_query_json_round_trips(
        rules in rules_strategy(),
        bounds in (0..SPAN_SECONDS, 1..=SPAN_SECONDS),
        custom in any::<bool>(),
    ) {
        let period = if custom {
            Period::Custom { start: instant(bounds.0.min(bounds.1 - 1)), end: instant(bounds.1) }
        } else {
            Period::All
        };
        let query = ScoreQuery { period, rules, ..ScoreQuery::default() };
        let json = serde_json::to_string(&query).unwrap();
        let back: ScoreQuery = serde_json::from_str(&json).unwrap();
        prop_assert_eq!(back, query);
    }
}
