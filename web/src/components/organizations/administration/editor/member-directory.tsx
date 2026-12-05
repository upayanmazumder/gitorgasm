import { useState } from 'react';

import { LoadingRows } from '@/components/common';
import { Button, ScrollArea } from '@/components/ui';

import { ReadError } from '../../feedback';
import { useMemberPicker, type Kind, type MemberRole } from '../data';
import { blockedReason, togglePerson, type Actor, type Person } from '../draft';
import { roleLabel } from '../model';
import { LimitNotice } from './limit-notice';
import { PersonCheckRow } from './person-check-row';
import { RoleFilter } from './role-filter';

interface Props {
  login: string;
  kind: Kind;
  actor: Actor;
  people: readonly Person[];
  max: number;
  onChange: (people: Person[]) => void;
}

export function MemberDirectory({ login, kind, actor, people, max, onChange }: Props) {
  const [role, setRole] = useState<MemberRole>('all');
  const members = useMemberPicker(login, role);
  const rows = members.data?.pages.flatMap(page => page.data) ?? [];
  const full = people.length >= max;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h4>Current members</h4>
        <RoleFilter label="Show" value={role} onChange={setRole} />
      </div>
      {members.isPending && <LoadingRows rows={3} columns={2} />}
      {!members.isPending && rows.length === 0 && !members.isError && (
        <p className="text-muted-foreground">
          {role === 'all' ? 'No members to show.' : 'No people match this filter.'}
        </p>
      )}
      {rows.length > 0 && (
        <ScrollArea className="max-h-80 rounded-lg border">
          <ul aria-label="Current members" className="divide-y">
            {rows.map(row => {
              const incoming = { login: row.login, id: row.id, member: true };
              const key = row.login.toLowerCase();
              const isSelf = blockedReason({ ...incoming, key }, kind, actor) === 'self';
              const checked = people.some(person => person.key === key);
              return (
                <PersonCheckRow
                  key={row.id}
                  login={row.login}
                  githubId={row.id}
                  label={row.id === actor.github_id ? `${row.login} (you)` : row.login}
                  checked={checked}
                  disabled={isSelf || (!checked && full)}
                  help={isSelf ? 'You cannot change your own role or remove yourself.' : undefined}
                  meta={
                    <span className="text-sm text-muted-foreground">{roleLabel(row.role)}</span>
                  }
                  onCheckedChange={next => onChange(togglePerson(people, incoming, next, max))}
                />
              );
            })}
          </ul>
        </ScrollArea>
      )}
      {members.isError && (
        <ReadError
          error={members.error}
          subject="members"
          org={login}
          retrying={members.isFetching}
          onRetry={() =>
            void (members.isFetchNextPageError ? members.fetchNextPage() : members.refetch())
          }
        />
      )}
      {members.hasNextPage && (
        <Button
          variant="outline"
          size="sm"
          onClick={() => void members.fetchNextPage()}
          disabled={members.isFetchingNextPage}
        >
          Show more members
        </Button>
      )}
      {full && <LimitNotice max={max} />}
    </div>
  );
}
