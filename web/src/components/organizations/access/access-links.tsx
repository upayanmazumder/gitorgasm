'use client';

import { useCurrentPath } from '@/components/auth';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

export function AccessLinks() {
  const currentPath = useCurrentPath();
  return (
    <>
      <LinkButton external href={routes.auth.install} variant="outline">
        Install GitHub App
      </LinkButton>
      <LinkButton native href={routes.auth.login(currentPath)} variant="outline">
        Refresh GitHub access
      </LinkButton>
    </>
  );
}
