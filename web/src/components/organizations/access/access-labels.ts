import type { InstallationAccess } from './schemas';

export type Requirement = InstallationAccess['requirements'][number];

export const FEATURE_LABELS: Record<Requirement['feature'], string> = {
  sync: 'Syncing repositories',
  ingest: 'Collecting activity',
  team_scores: 'Team scores',
  people: 'Changing people',
  directory_sync: 'Member and team list',
  incremental_ingest: 'Live activity updates',
};

export const EVENT_LABELS: Record<string, string> = {
  organization: 'Organization changes',
  membership: 'Team membership changes',
  member: 'Collaborator changes',
  team: 'Team changes',
  team_add: 'Teams added to repositories',
  pull_request_review_comment: 'Review comments',
  issue_comment: 'Issue and PR comments',
  issues: 'Issues',
  pull_request: 'Pull requests',
  pull_request_review: 'Reviews',
  push: 'Pushes',
  repository: 'Repository changes',
};

export function permissionLabel(key: string): string {
  const words = key.replaceAll('_', ' ');
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export function isEventRequirement(requirement: Requirement): boolean {
  return requirement.required === 'subscribed';
}

export function eventLabel(key: string): string {
  return EVENT_LABELS[key] ?? permissionLabel(key);
}
