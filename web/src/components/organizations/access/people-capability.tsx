'use client';

import { Notice } from '@/components/common';
import { Button } from '@/components/ui';

import { useAdministrationAccess } from '../administration/access/use-administration-access';
import type { Capability } from '../administration/data';
import { CapabilityRow } from './capability-row';

const REASONS: Record<NonNullable<Capability['reason']>, string> = {
  not_owner: 'Only owners can change people.',
  members_permission_required: 'The app needs write access to members.',
  unsupported_account: 'This account is not a GitHub organization.',
  installation_suspended: 'The app is suspended in this organization.',
};

const LABEL = 'Your people access';

export function PeopleCapability({ login }: { login: string }) {
  const query = useAdministrationAccess(login);
  if (query.isPending) {
    return <CapabilityRow label={LABEL} available={null} status="Checking your role…" />;
  }
  if (query.isError) {
    return (
      <li className="list-none">
        <Notice
          tone="error"
          title="We couldn't check your role"
          action={
            <Button
              variant="outline"
              size="sm"
              disabled={query.isFetching}
              onClick={() => void query.refetch()}
            >
              {query.isFetching ? 'Checking…' : 'Re-check access'}
            </Button>
          }
        >
          Until it works, you can only view people.
        </Notice>
      </li>
    );
  }
  const { can_manage: canManage, reason } = query.data;
  return (
    <CapabilityRow
      label={LABEL}
      available={canManage}
      status={canManage ? 'Available. You own this organization.' : 'Not available'}
      reason={canManage ? undefined : reason ? REASONS[reason] : 'You are not allowed to.'}
    />
  );
}
