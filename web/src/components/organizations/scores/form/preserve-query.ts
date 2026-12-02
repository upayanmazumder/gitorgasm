import type { ScoreQuery } from '../data';
import type { ScoreFormValues } from './types';

export function preserveQuery(
  form: ScoreFormValues,
  baseline: ScoreFormValues,
  edited: ScoreQuery
): ScoreQuery {
  const query = structuredClone(form.sourceQuery ?? edited);
  if (
    form.period !== baseline.period ||
    form.start !== baseline.start ||
    form.end !== baseline.end
  ) {
    query.period = edited.period;
  }
  const fields = [
    ['category', 'preset'],
    ['search', 'search'],
    ['repository', 'repositories'],
    ['userId', 'users'],
    ['kinds', 'kinds'],
    ['excludeBots', 'excludeBots'],
  ] as const;
  for (const [field, key] of fields) {
    if (form[field] !== baseline[field]) {
      query.filter = { ...query.filter, [key]: edited.filter?.[key] };
    }
  }
  if (form.rules !== baseline.rules) {
    if (edited.rules) query.rules = edited.rules;
    else delete query.rules;
  }
  return query;
}
