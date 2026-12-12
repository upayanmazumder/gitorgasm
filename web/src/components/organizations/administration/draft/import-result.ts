import type { ImportIssue, ImportResult } from './types';

// Largest accepted pasted text or file, in bytes of UTF-8.
export const MAX_IMPORT_BYTES = 65_536;

export const USERNAME_COLUMNS = ['login', 'username', 'github_username', 'github'] as const;

// Every valid entry is kept and every invalid entry is reported. Nothing disappears.
export function finishImport(logins: string[], invalid: ImportIssue[]): ImportResult {
  if (logins.length === 0 && invalid.length === 0) return { ok: false, error: 'empty' };
  return { ok: true, logins, invalid };
}
