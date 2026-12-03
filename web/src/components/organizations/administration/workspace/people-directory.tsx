import { useState } from 'react';

import { Button, Field, NativeSelect, panelVariants, StatusMessage } from '@/components/ui';

import { ReadError } from '../../feedback';
import { useMemberDirectory, type MemberRole } from '../data';
import { InvitationDirectory } from '../editor/invitation-directory';

export function PeopleDirectory({ login }: { login: string }) {
  const [role, setRole] = useState<MemberRole>('all');
  const query = useMemberDirectory(login, role);
  const rows = query.data?.pages.flatMap(page => page.data) ?? [];
  return (
    <section
      className={panelVariants({ className: 'space-y-6' })}
      aria-labelledby="people-directory-heading"
    >
      <h2 id="people-directory-heading">Organization member directory</h2>
      <p className="text-sm text-muted-foreground">
        Synced GitHub memberships and invitations. This directory is read-only and may lag live
        GitHub state.
      </p>
      <Field label="Directory role" className="max-w-xs">
        <NativeSelect value={role} onChange={event => setRole(event.target.value as MemberRole)}>
          <option value="all">All roles</option>
          <option value="member">Members</option>
          <option value="admin">Owners</option>
        </NativeSelect>
      </Field>
      {query.isPending && (
        <StatusMessage role="status">Loading the member directory…</StatusMessage>
      )}
      {!query.isPending && !query.isError && rows.length === 0 && (
        <p>No synced members match this role.</p>
      )}
      <ul className="divide-y divide-border">
        {rows.map(row => (
          <li key={row.id} className="py-2">
            <span className="font-semibold wrap-anywhere">{row.login}</span> ·{' '}
            {row.role === 'admin' ? 'Owner' : 'Member'} · GitHub ID {row.id}
          </li>
        ))}
      </ul>
      {query.isError && (
        <ReadError
          error={query.error}
          subject="members"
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
          Show more directory members
        </Button>
      )}
      <InvitationDirectory login={login} />
    </section>
  );
}
