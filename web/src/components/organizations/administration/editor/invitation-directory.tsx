import { useId } from 'react';

import { Button, RadioField, StatusMessage } from '@/components/ui';
import { formatDateTime } from '@/utils';

import { ReadError } from '../../feedback';
import type { Invitation } from '../data/schemas';
import { useInvitations } from '../data/use-invitations';

interface Props {
  login: string;
  selected?: Pick<Invitation, 'id' | 'invitee_login'> | null;
  onChange?: (invitation: Invitation) => void;
}

export function InvitationDirectory({ login, selected, onChange }: Props) {
  const heading = useId();
  const query = useInvitations(login);
  const rows = query.data?.pages.flatMap(page => page.data) ?? [];
  return (
    <section className="space-y-4" aria-labelledby={heading}>
      <h3 id={heading}>Pending invitations</h3>
      {query.isPending && <StatusMessage role="status">Loading invitations…</StatusMessage>}
      {!query.isPending && !query.isError && rows.length === 0 && (
        <p>No pending invitations in the synced directory.</p>
      )}
      <ul className="divide-y divide-border">
        {rows.map(row => {
          const label = `${row.invitee_login ?? 'Unresolved invitee'} · invitation ${row.id}`;
          return (
            <li key={row.id} className="space-y-1 py-3">
              {onChange ? (
                <RadioField
                  name="people-invitation"
                  label={label}
                  checked={selected?.id === row.id}
                  onChange={() => onChange(row)}
                />
              ) : (
                <p className="font-semibold wrap-anywhere">{label}</p>
              )}
              <p className="text-sm text-muted-foreground">
                Role: {row.role}. Invited {formatDateTime(row.invited_at)}. {row.team_count} teams.
                GitHub ID: {row.invitee_id ?? 'unresolved'}.
              </p>
            </li>
          );
        })}
      </ul>
      {query.isError && (
        <ReadError
          error={query.error}
          subject="invitations"
          org={login}
          retrying={query.isFetching}
          onRetry={() =>
            void (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch())
          }
        />
      )}
      {query.hasNextPage && (
        <Button
          variant="outline"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          Show more invitations
        </Button>
      )}
    </section>
  );
}
