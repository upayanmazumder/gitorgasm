import { LoadingRows, Notice } from '@/components/common';
import { Button } from '@/components/ui';

import { useOwnerAccess } from '../../authorization';
import { PeopleTabs } from '../workspace';

export function ReadOnlyOwner({ login }: { login: string }) {
  const owner = useOwnerAccess(login);
  if (owner.isPending) return <LoadingRows rows={3} />;
  if (owner.isError)
    return (
      <Notice
        tone="error"
        title="Could not check whether you're an owner."
        action={
          <Button
            variant="outline"
            size="sm"
            disabled={owner.isFetching}
            onClick={() => void owner.refetch()}
          >
            Re-check access
          </Button>
        }
      />
    );
  if (owner.data !== true) return null;
  return (
    <>
      <Notice tone="info">You can view people but not change them.</Notice>
      <PeopleTabs login={login} />
    </>
  );
}
