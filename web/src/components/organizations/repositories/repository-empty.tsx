import { EmptyState } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { AFTER_FIRST_SYNC } from '@/lib/copy';
import { routes } from '@/lib/routes';

import type { SyncStatus } from '../sync';

interface Props {
  login: string;
  searching: boolean;
  status: SyncStatus | undefined;
}

export function RepositoryEmpty({ login, searching, status }: Props) {
  if (searching) {
    return (
      <EmptyState
        pose="search"
        title="No repositories match"
        description="Try a different name or filter."
        headingLevel={3}
      />
    );
  }
  if (status?.state === 'never' || status?.state === 'queued' || status?.state === 'running') {
    return (
      <EmptyState
        pose="sleep"
        title="No repositories yet"
        description={AFTER_FIRST_SYNC}
        headingLevel={3}
      />
    );
  }
  return (
    <EmptyState
      pose="shrug"
      title="No repositories found"
      description="The app can't see any repositories. Check its access, then sync again."
      headingLevel={3}
      action={
        <LinkButton variant="outline" href={routes.org(login).access}>
          Check access
        </LinkButton>
      }
    />
  );
}
