'use client';

import { useEffect, useState } from 'react';
import { parseAsInteger, parseAsString, useQueryStates } from 'nuqs';

const DEBOUNCE_MS = 300;

// The URL carries only the committed search, so typing never refetches until it pauses.
export function useSearchParam() {
  const [params, setParams] = useQueryStates(
    { q: parseAsString.withDefault(''), page: parseAsInteger.withDefault(1) },
    { history: 'replace' }
  );
  const [text, setText] = useState(params.q);

  useEffect(() => {
    if (text === params.q) return;
    const timer = window.setTimeout(
      () => void setParams({ q: text === '' ? null : text, page: null }),
      DEBOUNCE_MS
    );
    return () => window.clearTimeout(timer);
  }, [text, params.q, setParams]);

  return {
    text,
    q: params.q,
    pending: text !== params.q,
    setText,
    clear: () => {
      setText('');
      void setParams({ q: null, page: null });
    },
  };
}
