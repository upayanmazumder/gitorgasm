import type { ImportError, ImportIssue } from '../draft';

export type ImportSource = { kind: 'paste' } | { kind: 'file'; name: string };

export type ImportOutcome =
  | { error: ImportError; row?: number }
  | { invalid: ImportIssue[]; added: number; duplicates: number; total: number; overflow: boolean };

export interface Option<T extends string> {
  value: T;
  label: string;
  description?: string;
}
