use std::io::{self, Read};

use gitorgasm_scoring::{ScoreQuery, Signal, TeamDefinition, TeamMembership};
use serde::Deserialize;

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
pub(super) struct Request {
    pub(super) organization: String,
    pub(super) signals: Vec<Signal>,
    #[serde(default)]
    pub(super) teams: Vec<TeamDefinition>,
    pub(super) memberships: Vec<TeamMembership>,
    pub(super) query: ScoreQuery,
}

pub(super) enum Failure {
    Usage,
    Input(String),
    Internal(String),
}

/// Reader that fails with `FileTooLarge` once more than `remaining` bytes are read.
pub(super) struct Capped<R> {
    inner: R,
    remaining: u64,
}

impl<R> Capped<R> {
    pub(super) fn new(inner: R, cap: u64) -> Self {
        Self { inner, remaining: cap }
    }
}

impl<R: Read> Read for Capped<R> {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        if buf.is_empty() {
            return Ok(0);
        }
        // Allow one byte past the cap so an oversized input is detected rather than truncated.
        let allowed = usize::try_from(self.remaining.saturating_add(1)).unwrap_or(usize::MAX);
        let len = buf.len().min(allowed);
        let read = self.inner.read(&mut buf[..len])?;
        let read_u64 = u64::try_from(read).unwrap_or(u64::MAX);
        if read_u64 > self.remaining {
            self.remaining = 0;
            return Err(io::Error::new(io::ErrorKind::FileTooLarge, "input exceeds 512 MiB"));
        }
        self.remaining -= read_u64;
        Ok(read)
    }
}

impl From<serde_path_to_error::Error<serde_json::Error>> for Failure {
    fn from(error: serde_path_to_error::Error<serde_json::Error>) -> Self {
        if error.inner().is_io() {
            Self::Internal(error.to_string())
        } else {
            Self::Input(error.to_string())
        }
    }
}

impl From<serde_json::Error> for Failure {
    fn from(error: serde_json::Error) -> Self {
        if error.is_io() {
            Self::Internal(error.to_string())
        } else {
            Self::Input(error.to_string())
        }
    }
}

impl From<gitorgasm_scoring::ScoringError> for Failure {
    fn from(error: gitorgasm_scoring::ScoringError) -> Self {
        Self::Input(error.to_string())
    }
}

impl From<io::Error> for Failure {
    fn from(error: io::Error) -> Self {
        Self::Internal(error.to_string())
    }
}
