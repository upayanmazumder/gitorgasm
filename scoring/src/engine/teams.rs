use std::collections::{HashMap, HashSet};

use crate::model::{TeamDefinition, TeamMembership, TeamScore, Totals};

pub(super) struct TeamEntry {
    pub(super) row: TeamScore,
    members: HashSet<i64>,
    pub(super) repositories: HashSet<String>,
    pub(super) repositories_restricted: bool,
}

pub(super) fn build_teams(
    definitions: &[TeamDefinition],
    memberships: &[TeamMembership],
) -> (Vec<TeamEntry>, HashMap<i64, Vec<usize>>) {
    let mut teams: Vec<TeamEntry> = Vec::with_capacity(definitions.len());
    // Teams are keyed by GitHub team id, which a rename does not change.
    let mut team_index: HashMap<(Option<i64>, &str), usize> = HashMap::new();
    let mut member_teams: HashMap<i64, Vec<usize>> = HashMap::new();
    for definition in definitions {
        let key = (definition.team_id, definition.team_slug.as_str());
        team_index.entry(key).or_insert_with(|| {
            let index = teams.len();
            teams.push(TeamEntry {
                row: TeamScore {
                    team_id: definition.team_id,
                    team_slug: definition.team_slug.clone(),
                    team_name: definition.team_name.clone(),
                    member_count: 0,
                    totals: Totals::default(),
                    rank: 0,
                },
                members: HashSet::new(),
                repositories: definition.repository_names.iter().flatten().cloned().collect(),
                repositories_restricted: definition.repository_names.is_some(),
            });
            index
        });
    }
    let defined_teams = teams.len();
    for membership in memberships {
        let key = (membership.team_id, membership.team_slug.as_str());
        let index = *team_index.entry(key).or_insert_with(|| {
            let index = teams.len();
            teams.push(TeamEntry {
                row: TeamScore {
                    team_id: membership.team_id,
                    team_slug: membership.team_slug.clone(),
                    team_name: membership.team_name.clone(),
                    member_count: 0,
                    totals: Totals::default(),
                    rank: 0,
                },
                members: HashSet::new(),
                repositories: HashSet::new(),
                repositories_restricted: false,
            });
            index
        });
        let team = &mut teams[index];
        if team.members.insert(membership.user_id) {
            member_teams.entry(membership.user_id).or_default().push(index);
        }
        if index >= defined_teams
            && let Some(names) = &membership.repository_names
        {
            team.repositories_restricted = true;
            team.repositories.extend(names.iter().cloned());
        }
    }
    for team in &mut teams {
        team.row.member_count = u32::try_from(team.members.len()).unwrap_or(u32::MAX);
    }
    (teams, member_teams)
}
