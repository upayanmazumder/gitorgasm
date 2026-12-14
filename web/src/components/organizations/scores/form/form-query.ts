import { normalizeInstant, parseInstant, toServerInstant } from '@/utils/time';

import { parseScoreQuery, type ScoreQuery } from '../data';
import { preserveQuery } from './preserve-query';
import type { ScoreFormValues } from './types';

export const defaultForm: ScoreFormValues = {
  period: 'last30_days',
  start: '',
  end: '',
  category: 'all',
  search: '',
  repository: '',
  userId: '',
  kinds: '',
  excludeBots: true,
  rules: '',
};

export function fromQuery(query: ScoreQuery): ScoreFormValues {
  const { period, filter } = query;
  return {
    period:
      period?.kind === 'custom'
        ? 'custom'
        : period?.kind === 'preset'
          ? (period.preset ?? 'all')
          : 'all',
    start: period?.kind === 'custom' ? (normalizeInstant(period.start) ?? '') : '',
    end: period?.kind === 'custom' ? (normalizeInstant(period.end) ?? '') : '',
    category: filter?.preset ?? 'all',
    search: filter?.search ?? '',
    repository: filter?.repositories?.[0] ?? '',
    userId: filter?.users?.[0]?.toString() ?? '',
    kinds: filter?.kinds?.join(', ') ?? '',
    excludeBots: filter?.excludeBots ?? true,
    rules: query.rules ? JSON.stringify(query.rules, null, 2) : '',
    sourceQuery: query,
  };
}

// Named periods carry no anchor; the server uses the latest ingest.
export function toQuery(form: ScoreFormValues): ScoreQuery {
  const userId = form.userId.trim();
  if (userId && !(Number.isSafeInteger(Number(userId)) && Number(userId) > 0)) {
    throw new Error('Enter a valid GitHub user ID.');
  }
  let period: object;
  if (form.period === 'all') {
    period = { kind: 'all' };
  } else if (form.period === 'custom') {
    const start = parseInstant(form.start);
    const end = parseInstant(form.end);
    if (!start || !end || start >= end) throw new Error('Pick a start before the end.');
    period = { kind: 'custom', start: toServerInstant(start), end: toServerInstant(end) };
  } else {
    period = { kind: 'preset', preset: form.period };
  }
  let rules: Record<string, unknown> | undefined;
  if (form.rules.trim()) {
    let parsed: unknown;
    try {
      parsed = JSON.parse(form.rules);
    } catch {
      throw new Error('Scoring rules must be valid JSON.');
    }
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
      throw new Error('Scoring rules must be a JSON object.');
    }
    rules = parsed as Record<string, unknown>;
  }
  const edited = parseScoreQuery(
    JSON.stringify({
      period,
      filter: {
        preset: form.category,
        search: form.search.trim() || null,
        repositories: form.repository.trim() ? [form.repository.trim()] : [],
        users: userId ? [Number(userId)] : [],
        kinds: form.kinds
          .split(',')
          .map(value => value.trim())
          .filter(Boolean),
        excludeBots: form.excludeBots,
      },
      ...(rules !== undefined ? { rules } : {}),
    })
  );
  return form.sourceQuery ? preserveQuery(form, fromQuery(form.sourceQuery), edited) : edited;
}
