import { useMemo } from 'react';

import { canonical, type ScoreQuery } from '../data';
import { defaultForm, toQuery, type ScoreFormValues } from '../form';

export type Draft = { query: ScoreQuery } | { error: string };

export const DEFAULT_KEY = canonical(toQuery(defaultForm));

// The query behind the form, or the reason it cannot be sent yet.
export function useDraft(form: ScoreFormValues, applied: ScoreQuery | null) {
  const draft = useMemo<Draft>(() => {
    try {
      return { query: toQuery(form) };
    } catch (e) {
      return { error: (e as Error).message };
    }
  }, [form]);
  const dirty =
    'query' in draft && canonical(draft.query) !== (applied ? canonical(applied) : DEFAULT_KEY);
  return { draft, dirty };
}
