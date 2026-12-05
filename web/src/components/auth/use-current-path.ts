'use client';

import { usePathname, useSearchParams } from 'next/navigation';

// Path plus query for a re-authorization link, so GitHub returns the user to this page.
export function useCurrentPath(): string | undefined {
  const pathname = usePathname();
  const search = useSearchParams()?.toString();
  if (!pathname) return undefined;
  return search ? `${pathname}?${search}` : pathname;
}
