import { Button, StatusMessage } from '@/components/ui';

import { useOwnerAccess } from '../../authorization';
import { AuditPanel } from '../audit';
import { PeopleDirectory } from '../workspace/people-directory';

export function ReadOnlyOwner({ login }: { login: string }) {
  const owner = useOwnerAccess(login);
  if (owner.isPending)
    return <StatusMessage role="status">Checking read-only directory access…</StatusMessage>;
  if (owner.isError)
    return (
      <div className="space-y-3">
        <StatusMessage role="alert" tone="error">
          Could not verify read-only Owner access.
        </StatusMessage>
        <Button variant="outline" disabled={owner.isFetching} onClick={() => void owner.refetch()}>
          Check directory access
        </Button>
      </div>
    );
  if (owner.data !== true) return null;
  return (
    <>
      <PeopleDirectory login={login} />
      <AuditPanel login={login} />
    </>
  );
}
