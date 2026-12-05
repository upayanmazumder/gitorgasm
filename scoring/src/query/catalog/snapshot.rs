use crate::ScoringError;
use crate::engine::scoreboards;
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
        let mut selected = Vec::with_capacity(self.signals.len());
        for signal in &self.signals {
            if !filter.includes(signal) {
                continue;
            }
            if let Some((start, end)) = bounds {
                let timestamp = PeriodInstant::try_from(signal.timestamp()?)?;
                if timestamp < start || timestamp >= end {
                    continue;
                }
            }
            selected.push(signal);
        }
        scoreboards(selected.into_iter(), &query.rules, &self.teams, &self.memberships)
    }
}
