import { useId } from 'react';

import { LoadingRows } from '@/components/common';
import { Button, RadioGroup, ScrollArea } from '@/components/ui';

import { ReadError } from '../../feedback';
import type { Invitation } from '../data/schemas';
import { useInvitations } from '../data/use-invitations';
import { InvitationRow } from './invitation-row';

interface Props {
  login: string;
  selected?: Pick<Invitation, 'id' | 'invitee_login'> | null;
  // When set, each row is a choice. Otherwise the list is read-only.
  onChange?: (invitation: Invitation) => void;
}

export function InvitationDirectory({ login, selected, onChange }: Props) {
  const prefix = useId();
  const query = useInvitations(login);
  const rows = query.data?.pages.flatMap(page => page.data) ?? [];
  const items = rows.map(row => (
    <InvitationRow key={row.id} invitation={row} idPrefix={prefix} selectable={!!onChange} />
  ));

  return (
    <div className="space-y-4">
      {query.isPending && <LoadingRows rows={3} columns={2} />}
      {!query.isPending && !query.isError && rows.length === 0 && (
        <p className="text-muted-foreground">No pending invitations.</p>
      )}
      {rows.length > 0 && (
        <ScrollArea className="max-h-80 rounded-lg border">
          {onChange ? (
            <RadioGroup
              aria-label="Pending invitations"
              value={selected ? String(selected.id) : null}
              onValueChange={value => {
                const chosen = rows.find(row => String(row.id) === value);
                if (chosen) onChange(chosen);
              }}
              className="gap-0 divide-y"
            >
              {items}
            </RadioGroup>
          ) : (
            <ul aria-label="Pending invitations" className="divide-y">
              {items}
            </ul>
          )}
        </ScrollArea>
      )}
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
          size="sm"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          Show more invitations
        </Button>
      )}
    </div>
  );
}
