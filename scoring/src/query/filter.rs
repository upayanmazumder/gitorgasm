use std::collections::HashSet;

use serde::{Deserialize, Serialize};

use crate::model::{Signal, SignalType};

/// A built-in group of contribution types.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum FilterPreset {
    /// All types.
    #[default]
    All,
    /// Commits and pull requests.
    Code,
    /// Reviews, review comments, and conversation comments.
    Reviews,
    /// Opened and closed issues.
    Issues,
}

impl FilterPreset {
    fn includes(self, kind: SignalType) -> bool {
        match self {
            Self::All => true,
            Self::Code => matches!(
                kind,
                SignalType::Commit | SignalType::PrOpen | SignalType::PrMerge | SignalType::PrCloseNoMerge
            ),
            Self::Reviews => matches!(
                kind,
                SignalType::Review | SignalType::ReviewComment | SignalType::Comment
            ),
            Self::Issues => matches!(kind, SignalType::IssueOpen | SignalType::IssueClose),
        }
    }
}

/// Filters combine with AND. An empty list accepts all values for that field.
#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default, deny_unknown_fields)]
pub struct SignalFilter {
    /// Built-in type group.
    pub preset: FilterPreset,
    /// Accepted GitHub user IDs.
    pub users: Vec<i64>,
    /// Accepted repository names. Matches are case-sensitive.
    pub repositories: Vec<String>,
    /// Accepted contribution types within the preset.
    pub kinds: Vec<SignalType>,
    /// Exclude signals whose bot flag is true.
    pub exclude_bots: bool,
    /// ASCII case-insensitive substring of a user login or repository name.
    pub search: Option<String>,
}

fn contains_ascii_fold(haystack: &str, needle: &str) -> bool {
    needle.is_empty()
        || haystack
            .as_bytes()
            .windows(needle.len())
            .any(|window| window.eq_ignore_ascii_case(needle.as_bytes()))
}

/// A `SignalFilter` prepared once for repeated membership checks.
///
/// Empty fields compile to no set at all, so unrestricted filters allocate
/// nothing. Repository and search text are borrowed from the filter.
pub(super) struct CompiledFilter<'a> {
    users: Option<HashSet<i64>>,
    repositories: Option<HashSet<&'a str>>,
    kinds: [bool; SignalType::COUNT],
    kinds_restricted: bool,
    preset: FilterPreset,
    exclude_bots: bool,
    search: Option<&'a str>,
}

impl SignalFilter {
    /// Prepare this filter for repeated [`CompiledFilter::includes`] calls.
    pub(super) fn compile(&self) -> CompiledFilter<'_> {
        let mut kinds = [false; SignalType::COUNT];
        for kind in &self.kinds {
            kinds[kind.index()] = true;
        }
        CompiledFilter {
            users: (!self.users.is_empty()).then(|| self.users.iter().copied().collect()),
            repositories: (!self.repositories.is_empty())
                .then(|| self.repositories.iter().map(String::as_str).collect()),
            kinds,
            kinds_restricted: !self.kinds.is_empty(),
            preset: self.preset,
            exclude_bots: self.exclude_bots,
            search: self.search.as_deref().map(str::trim),
        }
    }
}

impl CompiledFilter<'_> {
    pub(super) fn includes(&self, signal: &Signal) -> bool {
        self.preset.includes(signal.kind)
            && self.users.as_ref().is_none_or(|users| users.contains(&signal.user_id))
            && self
                .repositories
                .as_ref()
                .is_none_or(|repositories| repositories.contains(signal.repo.as_str()))
            && (!self.kinds_restricted || self.kinds[signal.kind.index()])
            && (!self.exclude_bots || signal.metadata.is_bot != Some(true))
            && self.search.is_none_or(|term| {
                contains_ascii_fold(&signal.user_login, term) || contains_ascii_fold(&signal.repo, term)
            })
    }
}

#[cfg(test)]
mod tests {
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
}
