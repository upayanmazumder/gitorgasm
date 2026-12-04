import type { ScoreQuery } from '../data';

export interface ScoreFormValues {
  period: string;
  // RFC3339 UTC instants ('' when unset); the date range field converts local picks.
  start: string;
  end: string;
  category: string;
  search: string;
  repository: string;
  userId: string;
  kinds: string;
  excludeBots: boolean;
  rules: string;
  sourceQuery?: ScoreQuery;
}
