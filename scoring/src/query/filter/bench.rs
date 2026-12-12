use std::hint::black_box;
use std::time::Instant;

use super::*;
use crate::model::Metadata;

fn linear_includes(filter: &SignalFilter, signal: &Signal) -> bool {
    filter.preset.includes(signal.kind)
        && (filter.users.is_empty() || filter.users.contains(&signal.user_id))
        && (filter.repositories.is_empty() || filter.repositories.iter().any(|repo| repo == &signal.repo))
        && (filter.kinds.is_empty() || filter.kinds.contains(&signal.kind))
        && (!filter.exclude_bots || signal.metadata.is_bot != Some(true))
        && filter.search.as_ref().is_none_or(|search| {
            let term = search.trim();
            contains_ascii_fold(&signal.user_login, term) || contains_ascii_fold(&signal.repo, term)
        })
}

#[test]
#[ignore = "local microbenchmark"]
fn benchmark_compiled_filter() {
    const SIGNAL_COUNT: i64 = 1_000;
    const ENTRY_COUNT: i64 = 100;
    const ITERATIONS: u32 = 100;

    let kinds = [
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
    let signals: Vec<Signal> = (0..SIGNAL_COUNT)
        .zip(kinds.iter().copied().cycle())
        .map(|(index, kind)| Signal {
            user_id: index % (ENTRY_COUNT + 20),
            user_login: format!("user{}", index % 120),
            kind,
            repo: format!("repo{}", index % (ENTRY_COUNT + 20)),
            event_timestamp: "2026-01-06T10:00:00Z".into(),
            metadata: Metadata {
                is_bot: (index % 7 == 0).then_some(true),
                ..Metadata::default()
            },
        })
        .collect();
    let filter = SignalFilter {
        preset: FilterPreset::Code,
        users: (0..ENTRY_COUNT).collect(),
        repositories: (0..ENTRY_COUNT).map(|index| format!("repo{index}")).collect(),
        kinds: kinds[..5].to_vec(),
        exclude_bots: true,
        search: Some("  user1 ".into()),
    };
    let compiled = filter.compile();

    let expected: Vec<bool> = signals.iter().map(|signal| linear_includes(&filter, signal)).collect();
    let actual: Vec<bool> = signals.iter().map(|signal| compiled.includes(signal)).collect();
    assert_eq!(actual, expected);

    let linear_started = Instant::now();
    for _ in 0..ITERATIONS {
        black_box(
            black_box(&signals)
                .iter()
                .filter(|signal| linear_includes(&filter, signal))
                .count(),
        );
    }
    let linear_elapsed = linear_started.elapsed();

    let compiled_started = Instant::now();
    for _ in 0..ITERATIONS {
        black_box(
            black_box(&signals)
                .iter()
                .filter(|signal| compiled.includes(signal))
                .count(),
        );
    }
    let compiled_elapsed = compiled_started.elapsed();

    println!(
        "benchmark_compiled_filter: linear {linear_elapsed:?}, compiled {compiled_elapsed:?} \
         ({ITERATIONS} iterations x {SIGNAL_COUNT} signals, {ENTRY_COUNT} entries)"
    );
}
