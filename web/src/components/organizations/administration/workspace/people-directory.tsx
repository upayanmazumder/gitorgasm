import { useState } from 'react';

import {
  DataTable,
  EmptyState,
  LoadingRows,
  SectionCard,
  UserAvatar,
  type Column,
} from '@/components/common';
import { Badge, Button } from '@/components/ui';

import { ReadError } from '../../feedback';
import { useMemberDirectory, type MemberRole } from '../data';
import { RoleFilter } from '../editor/role-filter';

interface Member {
  id: number;
  login: string;
  role: 'member' | 'admin';
}

const COLUMNS: Column<Member>[] = [
  {
    id: 'member',
    header: 'Member',
    cell: row => (
      <span className="flex items-center gap-3">
        <UserAvatar login={row.login} size="sm" />
        <span className="font-medium wrap-anywhere">{row.login}</span>
      </span>
    ),
  },
  {
    id: 'role',
    header: 'Role',
    cell: row => (
      <Badge variant={row.role === 'admin' ? 'secondary' : 'outline'}>
        {row.role === 'admin' ? 'Owner' : 'Member'}
      </Badge>
    ),
  },
  { id: 'id', header: 'GitHub ID', align: 'end', cell: row => row.id },
];

export function PeopleDirectory({ login }: { login: string }) {
  const [role, setRole] = useState<MemberRole>('all');
  const query = useMemberDirectory(login, role);
  const rows = query.data?.pages.flatMap(page => page.data) ?? [];
  return (
    <SectionCard
      title="Members"
      description="Members from the last sync. Recent changes on GitHub can take a moment to show up."
      actions={<RoleFilter label="Role" value={role} onChange={setRole} />}
      footer={
        query.hasNextPage && (
          <Button
            variant="outline"
            size="sm"
            disabled={query.isFetchingNextPage}
            onClick={() => void query.fetchNextPage()}
          >
            Show more members
          </Button>
        )
      }
    >
      <div className="space-y-4">
        {query.isPending ? (
          <LoadingRows columns={3} />
        ) : (
          (rows.length > 0 || !query.isError) && (
            <DataTable
              caption={`Members of ${login}`}
              columns={COLUMNS}
              rows={rows}
              getKey={row => String(row.id)}
              empty={
                <EmptyState pose="search" title="No members match this role" headingLevel={3} />
              }
            />
          )
        )}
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
      </div>
    </SectionCard>
  );
}
