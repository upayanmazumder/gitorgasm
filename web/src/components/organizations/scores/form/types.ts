import type { ScoreQuery } from '../data';

export interface ScoreFormValues {
  period: string;
  // RFC3339 UTC instants ('' when unset); the date range field converts local picks.
  start: string;
  end: string;
  category: string;
  search: string;
  // Full repository names, GitHub user IDs as text, and activity kinds; empty means all.
  repositories: string[];
  users: string[];
  kinds: string[];
  excludeBots: boolean;
  rules: string;
  sourceQuery?: ScoreQuery;
}
