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
mod bench;
