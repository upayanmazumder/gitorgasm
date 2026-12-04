import type { ReactNode } from 'react';

import { ErrorState, LoadingRows, Notice } from '@/components/common';
import { Button } from '@/components/ui';

import type { Capability } from '../data';
import { accessErrorMessage, blockedKind, definitiveBlock } from './access-copy';
import { BlockedNotice } from './blocked-notice';
import { ReadOnlyOwner } from './read-only-owner';
import { useAdministrationAccess } from './use-administration-access';

interface Props {
  login: string;
  children: (capability: Capability) => ReactNode;
}

export function AccessGate({ login, children }: Props) {
  const access = useAdministrationAccess(login);
  const { data, error } = access;
  const check = () => void access.refetch();
  const blocked = blockedKind(error, data);

  if (blocked) {
    return (
      <>
        <BlockedNotice
          kind={blocked}
          login={login}
          actorLogin={data?.actor.login ?? ''}
          checking={access.isFetching}
          onCheck={check}
        />
        {data && !data.can_manage && !definitiveBlock(error) && <ReadOnlyOwner login={login} />}
      </>
    );
  }
  if (!data) {
    if (access.isPending) return <LoadingRows rows={4} />;
    return (
      <ErrorState
        title={accessErrorMessage(error)}
        action={
          <Button variant="outline" onClick={check} disabled={access.isFetching}>
            Try again
          </Button>
        }
      />
    );
  }
  return (
    <>
      {access.isError && (
        <Notice tone="warning">
          Could not check your access again. Gitorgasm checks it again before any change.
        </Notice>
      )}
      {children(data)}
    </>
  );
}
