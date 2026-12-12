//! Scoring options and organization query results.

use crate::ScoringError;
use crate::engine::{score_timestamps, scoreboards};
use crate::model::{Signal, TeamDefinition, TeamMembership};

mod filter;
mod instant;
mod period;
mod types;

pub use filter::{FilterPreset, SignalFilter};
pub use instant::PeriodInstant;
pub use period::{Period, PeriodPreset};
pub use types::{ScoreQuery, Scoreboards};

impl ScoreQuery {
    /// Validate time bounds and scoring rules without scoring any events.
    ///
    /// # Errors
    /// Returns an error for an invalid period or ruleset.
    pub fn validate(&self) -> Result<(), ScoringError> {
        self.period.bounds()?;
        scoreboards(std::iter::empty(), &self.rules, &[], &[])?;
        Ok(())
    }
}

/// Score one organization's complete snapshot. Callers pass only that organization's signals,
/// team definitions and memberships; every view gets the same points for each selected event.
///
/// # Errors
/// Returns an error for an invalid period, timestamp or ruleset, or a total that is not finite.
pub fn score(
    signals: &[Signal],
    teams: &[TeamDefinition],
    memberships: &[TeamMembership],
    query: &ScoreQuery,
) -> Result<Scoreboards, ScoringError> {
    let bounds = query.period.bounds()?;
    let filter = query.filter.compile();
    let selected = signals.iter().filter(|signal| filter.includes(signal));
    let Some((start, end)) = bounds else {
        return scoreboards(selected, &query.rules, teams, memberships);
    };

    let keys = start.key()..end.key();
    let mut timed = Vec::new();
    for signal in selected {
        let timestamp = signal.timestamp()?;
        let instant = PeriodInstant::try_from(timestamp)?;
        if keys.contains(&instant.key()) {
            timed.push((timestamp, signal));
        }
    }
    score_timestamps(timed, &query.rules, teams, memberships)
}
