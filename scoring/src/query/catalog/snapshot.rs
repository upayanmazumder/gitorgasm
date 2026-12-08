use crate::ScoringError;
use crate::engine::{score_timestamps, scoreboards};
use crate::model::{Signal, TeamDefinition, TeamMembership};
use crate::query::{PeriodInstant, ScoreQuery, Scoreboards};

#[derive(Default)]
pub(super) struct Snapshot {
    pub(super) signals: Vec<Signal>,
    pub(super) teams: Vec<TeamDefinition>,
    pub(super) memberships: Vec<TeamMembership>,
}

impl Snapshot {
    pub(super) fn score(&self, query: &ScoreQuery) -> Result<Scoreboards, ScoringError> {
        let bounds = query.period.bounds()?;
        let filter = query.filter.compile();
        let signals = self.signals.iter().filter(|signal| filter.includes(signal));
        let Some((start, end)) = bounds else {
            return scoreboards(signals, &query.rules, &self.teams, &self.memberships);
        };

        let keys = start.key()..end.key();
        let mut selected = Vec::new();
        for signal in signals {
            let timestamp = signal.timestamp()?;
            let instant = PeriodInstant::try_from(timestamp)?;
            if keys.contains(&instant.key()) {
                selected.push((timestamp, signal));
            }
        }
        score_timestamps(selected, &query.rules, &self.teams, &self.memberships)
    }
}
