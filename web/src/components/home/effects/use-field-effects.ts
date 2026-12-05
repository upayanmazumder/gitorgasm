'use client';

import { useMediaQuery } from '@/hooks';

const query =
  '(min-width: 768px) and (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference)';

export function useFieldEffects() {
  return useMediaQuery(query);
}
