'use client';

import { useParams } from 'next/navigation';

export function useOrgLogin(): string | null {
  const login = useParams<{ login?: string }>()?.login;
  return login ? decodeURIComponent(login) : null;
}
