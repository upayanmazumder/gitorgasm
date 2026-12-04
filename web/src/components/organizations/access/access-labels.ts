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

export function permissionLabel(key: string): string {
  const words = key.replaceAll('_', ' ');
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export function isEventRequirement(requirement: Requirement): boolean {
  return requirement.required === 'subscribed';
}
