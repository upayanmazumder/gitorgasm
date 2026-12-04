import { EmptyState } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

import type { SyncStatus } from '../sync';

interface Props {
  login: string;
  searching: boolean;
  paged: boolean;
  status: SyncStatus | undefined;
}

export function RepositoryEmpty({ login, searching, paged, status }: Props) {
  if (searching) {
    return (
      <EmptyState
        pose="search"
        title="No repositories match"
        description="Try a shorter or different name."
        headingLevel={3}
      />
    );
  }
  if (paged) {
    return <EmptyState pose="idle" title="That's the last page." headingLevel={3} />;
  }
  if (status?.state === 'never' || status?.state === 'queued' || status?.state === 'running') {
    return (
      <EmptyState
        pose="sleep"
        title="No repositories yet"
        description="They show up after the first sync."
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
