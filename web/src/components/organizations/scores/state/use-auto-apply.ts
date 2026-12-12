import { useEffect, useRef, useState } from 'react';

import { canonical, type ScoreQuery } from '../data';
import type { Draft } from './types';

const AUTO_APPLY_MS = 500;

// Every filter applies on its own once typing pauses. An invalid draft reports its reason instead.
// While held, changes wait and apply when the hold ends.
export function useAutoApply(
  draft: Draft,
  apply: (query: ScoreQuery) => void,
  invalid: (reason: string) => void,
  held: boolean
) {
  const key = 'query' in draft ? canonical(draft.query) : `error:${draft.error}`;
  const [settled, setSettled] = useState(key);
  const latest = useRef({ draft, apply, invalid });
  useEffect(() => {
    latest.current = { draft, apply, invalid };
  });
  useEffect(() => {
    if (key === settled || held) return;
    const timer = setTimeout(() => {
      setSettled(key);
      const { draft: current, apply: run, invalid: report } = latest.current;
      if ('query' in current) run(current.query);
      else report(current.error);
    }, AUTO_APPLY_MS);
    return () => clearTimeout(timer);
  }, [key, settled, held]);
  return key !== settled;
}
