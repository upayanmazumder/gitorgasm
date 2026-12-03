'use client';

import { useEffect, useRef } from 'react';

import type { SyncStatus } from './schemas';

// Reloads published data when the scoring state changes, not for every repository checkpoint.
export function usePublicationRefetch(status: SyncStatus | undefined, refetch: () => unknown) {
  const revision = status ? JSON.stringify(status.scoring) : undefined;
  const previous = useRef(revision);
  useEffect(() => {
    if (previous.current === undefined) previous.current = revision;
    else if (revision && revision !== previous.current) {
      previous.current = revision;
      void refetch();
    }
  }, [revision, refetch]);
}
