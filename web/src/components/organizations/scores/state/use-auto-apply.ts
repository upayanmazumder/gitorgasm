import { useEffect, useRef, useState } from 'react';

import type { ScoreQuery } from '../data';
import type { ScoreFormValues } from '../form';
import type { Draft } from './draft';

const AUTO_APPLY_MS = 400;

// Period, dates, activity and bots apply on their own; text filters wait for Apply.
export function useAutoApply(
  form: ScoreFormValues,
  draft: Draft,
  apply: (query: ScoreQuery) => void
) {
  const key = JSON.stringify([form.period, form.start, form.end, form.category, form.excludeBots]);
  const [settled, setSettled] = useState(key);
  const latest = useRef({ draft, apply });
  useEffect(() => {
    latest.current = { draft, apply };
  });
  useEffect(() => {
    if (key === settled) return;
    const timer = setTimeout(() => {
      setSettled(key);
      const { draft: current, apply: run } = latest.current;
      if ('query' in current) run(current.query);
    }, AUTO_APPLY_MS);
    return () => clearTimeout(timer);
  }, [key, settled]);
  return key !== settled;
}
