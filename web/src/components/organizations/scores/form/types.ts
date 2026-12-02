import type { ScoreQuery } from '../data';

export interface ScoreFormValues {
  period: string;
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
