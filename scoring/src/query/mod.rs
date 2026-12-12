//! Scoring options and organization query results.

use crate::ScoringError;
use crate::engine::scoreboards;

mod catalog;
mod filter;
mod instant;
mod period;
mod types;

pub use catalog::{CacheStats, ScoringCatalog};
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
