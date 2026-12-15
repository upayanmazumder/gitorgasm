use std::collections::HashMap;

use time::Date;

use crate::ScoringError;
use crate::model::{MultiplierKind, Ruleset, Signal, SignalType, ZeroPointKind};

const N: usize = SignalType::COUNT;

struct CompiledMultiplier {
    kind: MultiplierKind,
    factor: f64,
    applies_to: [bool; N],
}

pub(super) struct Compiled<'a> {
    rules: &'a Ruleset,
    base: [f64; N],
    quota: [Option<u32>; N],
    zero: [bool; ZeroPointKind::COUNT],
    multipliers: Vec<CompiledMultiplier>,
    review: HashMap<&'a str, f64>,
}

impl<'a> Compiled<'a> {
    pub(super) fn new(rules: &'a Ruleset) -> Result<Self, ScoringError> {
        let d = &rules.diminishing_returns;
        let numbers = rules
            .base_points
            .iter()
            .map(|r| ("basePoints.points", r.points))
            .chain(rules.multipliers.iter().map(|r| ("multipliers.factor", r.factor)))
            .chain(
                rules
                    .review_state_weights
                    .iter()
                    .map(|r| ("reviewStateWeights.weight", r.weight)),
            )
            .chain([
                ("diminishingReturns.decayFactor", d.decay_factor),
                ("diminishingReturns.floorFraction", d.floor_fraction),
                ("spamPenalty", rules.spam_penalty),
                ("prClosedNoMergePenalty", rules.pr_closed_no_merge_penalty),
            ]);
        for (field, value) in numbers {
            if !value.is_finite() {
                return Err(ScoringError::NonFiniteRule(field));
            }
            let penalty = field == "spamPenalty" || field == "prClosedNoMergePenalty";
            if (penalty && value > 0.0) || (!penalty && value < 0.0) {
                return Err(ScoringError::InvalidRule(field));
            }
        }
        if d.decay_factor > 1.0 || d.floor_fraction > 1.0 {
            return Err(ScoringError::InvalidRule("diminishingReturns"));
        }
        let mut base = [0.0; N];
        for r in &rules.base_points {
            base[r.kind.index()] = r.points;
        }
        let mut quota = [None; N];
        for r in &rules.daily_quotas {
            quota[r.kind.index()] = Some(r.limit);
        }
        let mut zero = [false; ZeroPointKind::COUNT];
        for condition in &rules.zero_point_conditions {
            zero[condition.kind.index()] = condition.enabled;
        }
        let multipliers = rules
            .multipliers
            .iter()
            .map(|r| {
                let mut applies_to = [false; N];
                for kind in &r.applies_to {
                    applies_to[kind.index()] = true;
                }
                CompiledMultiplier {
                    kind: r.kind,
                    factor: r.factor,
                    applies_to,
                }
            })
            .collect();
        Ok(Self {
            rules,
            base,
            quota,
            zero,
            multipliers,
            review: rules
                .review_state_weights
                .iter()
                .map(|w| (w.state.as_str(), w.weight))
                .collect(),
        })
    }

    fn excluded(&self, s: &Signal) -> bool {
        let m = &s.metadata;
        (self.zero[ZeroPointKind::BotActivity.index()] && m.is_bot == Some(true))
            || (self.zero[ZeroPointKind::SelfReview.index()]
                && s.kind == SignalType::Review
                && m.is_self_review == Some(true))
            || (self.zero[ZeroPointKind::SelfMerge.index()]
                && s.kind == SignalType::PrMerge
                && m.is_self_merge == Some(true))
            || (self.zero[ZeroPointKind::IssueClosedNoPr.index()]
                && s.kind == SignalType::IssueClose
                && m.has_linked_pr != Some(true))
            || (self.zero[ZeroPointKind::PrClosedNoMerge.index()] && s.kind == SignalType::PrCloseNoMerge)
    }

    pub(super) fn points(&self, s: &Signal, state: &mut State, day: Date, week: (i32, u32)) -> (f64, f64) {
        if self.excluded(s) {
            return (0.0, 0.0);
        }
        match s.kind {
            SignalType::Spam => return (0.0, self.rules.spam_penalty),
            SignalType::PrCloseNoMerge => return (0.0, self.rules.pr_closed_no_merge_penalty),
            _ => {}
        }
        let kind = s.kind.index();
        if self.base[kind] == 0.0 {
            return (0.0, 0.0);
        }
        if state.day != Some(day) {
            state.day = Some(day);
            state.daily = [0; N];
            state.first = [false; N];
        }
        if state.week != Some(week) {
            state.week = Some(week);
            state.weekly = [0; N];
        }
        state.daily[kind] = state.daily[kind].saturating_add(1);
        if self.quota[kind].is_some_and(|limit| state.daily[kind] > limit) {
            return (0.0, 0.0);
        }
        state.weekly[kind] = state.weekly[kind].saturating_add(1);
        let d = &self.rules.diminishing_returns;
        let excess = state.weekly[kind].saturating_sub(d.weekly_threshold);
        let fraction = d.floor_fraction.max(1.0 - f64::from(excess) * d.decay_factor);
        let mut points = self.base[kind] * fraction;
        for multiplier in &self.multipliers {
            if !multiplier.applies_to[kind] {
                continue;
            }
            let applies = match multiplier.kind {
                MultiplierKind::FirstActivity => !state.first[kind],
                MultiplierKind::MergedPrCommit => {
                    s.kind == SignalType::Commit && s.metadata.is_in_merged_pr == Some(true)
                }
                MultiplierKind::PrLinkedToIssue => {
                    s.kind == SignalType::PrMerge && s.metadata.has_linked_issue == Some(true)
                }
            };
            if applies {
                points *= multiplier.factor;
            }
        }
        state.first[kind] = true;
        if s.kind == SignalType::Review
            && let Some(weight) = self.review.get(s.metadata.state.as_deref().unwrap_or("commented"))
        {
            points *= weight;
        }
        (points, 0.0)
    }
}

#[derive(Default)]
pub(super) struct State {
    day: Option<Date>,
    week: Option<(i32, u32)>,
    daily: [u32; N],
    weekly: [u32; N],
    first: [bool; N],
}
