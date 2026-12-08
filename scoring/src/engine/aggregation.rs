use std::collections::HashMap;

use time::OffsetDateTime;

use super::points::{Compiled, State};
use super::teams::build_teams;
use crate::ScoringError;
use crate::model::{
    ContributorScore, RepositoryScore, Ruleset, Signal, TeamDefinition, TeamMembership, TeamScore, Totals,
};
use crate::query::Scoreboards;

fn rank<T>(rows: &mut [T], score: impl Fn(&T) -> f64, set_rank: impl Fn(&mut T, u32)) {
    // Competition ranking: equal scores share a rank (1, 1, 3); the stable sort keeps tie order.
    rows.sort_by(|a, b| score(b).total_cmp(&score(a)));
    let mut previous: Option<(f64, u32)> = None;
    for (i, row) in rows.iter_mut().enumerate() {
        let value = score(row);
        let rank = match previous {
            Some((last, rank)) if last.total_cmp(&value).is_eq() => rank,
            _ => u32::try_from(i + 1).unwrap_or(u32::MAX),
        };
        previous = Some((value, rank));
        set_rank(row, rank);
    }
}

/// Score one snapshot in event time order. Every view receives the same points for each event.
pub(crate) fn scoreboards<'a>(
    signals: impl Iterator<Item = &'a Signal>,
    rules: &Ruleset,
    definitions: &[TeamDefinition],
    memberships: &[TeamMembership],
) -> Result<Scoreboards, ScoringError> {
    let compiled = Compiled::new(rules)?;
    let mut ordered = Vec::with_capacity(signals.size_hint().0);
    for signal in signals {
        ordered.push((signal.timestamp()?, signal));
    }
    aggregate(ordered, &compiled, definitions, memberships)
}

pub(crate) fn score_timestamps(
    signals: Vec<(OffsetDateTime, &Signal)>,
    rules: &Ruleset,
    definitions: &[TeamDefinition],
    memberships: &[TeamMembership],
) -> Result<Scoreboards, ScoringError> {
    aggregate(signals, &Compiled::new(rules)?, definitions, memberships)
}

fn aggregate(
    mut ordered: Vec<(OffsetDateTime, &Signal)>,
    compiled: &Compiled<'_>,
    definitions: &[TeamDefinition],
    memberships: &[TeamMembership],
) -> Result<Scoreboards, ScoringError> {
    // Stable ordering preserves the caller's event order for equal timestamps.
    ordered.sort_by_key(|(time, _)| *time);

    let (mut teams, member_teams) = build_teams(definitions, memberships);

    let mut contributors = Vec::<ContributorScore>::new();
    let mut contributor_states = HashMap::<i64, (usize, State)>::new();
    let mut repositories = Vec::<RepositoryScore>::new();
    let mut repository_index = HashMap::<&str, usize>::new();
    for (time, s) in ordered {
        let day = time.date();
        let (week_year, week, _) = day.to_iso_week_date();
        let (user, state) = contributor_states.entry(s.user_id).or_insert_with(|| {
            let index = contributors.len();
            contributors.push(ContributorScore {
                user_id: s.user_id,
                user_login: s.user_login.clone(),
                totals: Totals::default(),
                rank: 0,
            });
            (index, State::default())
        });
        let (points, penalty) = compiled.points(s, state, day, (week_year, u32::from(week)));
        let contributor = &mut contributors[*user];
        if contributor.user_login != s.user_login {
            contributor.user_login.clone_from(&s.user_login);
        }
        contributor.totals.record(s, points, penalty);
        let repo = *repository_index.entry(s.repo.as_str()).or_insert_with(|| {
            let index = repositories.len();
            repositories.push(RepositoryScore {
                repo_name: s.repo.clone(),
                totals: Totals::default(),
                rank: 0,
            });
            index
        });
        repositories[repo].totals.record(s, points, penalty);
        if let Some(indices) = member_teams.get(&s.user_id) {
            for &index in indices {
                let team = &mut teams[index];
                if !team.repositories_restricted || team.repositories.contains(&s.repo) {
                    team.row.totals.record(s, points, penalty);
                }
            }
        }
    }
    for row in &mut contributors {
        row.totals.finish()?;
    }
    for row in &mut repositories {
        row.totals.finish()?;
    }
    let mut teams: Vec<TeamScore> = teams.into_iter().map(|team| team.row).collect();
    for row in &mut teams {
        row.totals.finish()?;
    }
    rank(&mut contributors, |row| row.totals.score, |row, rank| row.rank = rank);
    rank(&mut repositories, |row| row.totals.score, |row, rank| row.rank = rank);
    rank(&mut teams, |row| row.totals.score, |row, rank| row.rank = rank);
    Ok(Scoreboards {
        contributors,
        repositories,
        teams,
    })
}
