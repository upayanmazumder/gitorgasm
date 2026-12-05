import { useState } from 'react';
import Link from 'next/link';

import {
  DataTable,
  EmptyState,
  LoadingRows,
  Pagination,
  SectionCard,
  usePageParams,
  UserAvatar,
  useSearchParam,
  type Column,
} from '@/components/common';
import { routes } from '@/lib';

import { ReadError } from '../../feedback';
import { useMemberDirectory, type MemberRole } from '../data';
import { RoleFilter } from '../editor/role-filter';
import { roleLabel } from '../model';
import { MemberSearch } from './member-search';

interface Member {
  id: number;
  login: string;
  role: 'member' | 'admin';
}

function columns(org: string): Column<Member>[] {
  return [
    {
      id: 'member',
      header: 'Member',
      cell: row => (
        <span className="flex items-center gap-3">
          <UserAvatar login={row.login} githubId={row.id} size="sm" />
          <Link
            href={routes.org(org).contributor(row.id)}
            className="font-medium wrap-anywhere underline-offset-4 hover:underline"
          >
            {row.login}
          </Link>
        </span>
      ),
    },
    { id: 'role', header: 'Role', cell: row => roleLabel(row.role) },
  ];
}

export function PeopleDirectory({ login }: { login: string }) {
  const [role, setRole] = useState<MemberRole>('all');
  const { page, perPage, setPage, setPerPage } = usePageParams();
  const search = useSearchParam();
  const query = useMemberDirectory(login, {
    role,
    page,
    per_page: perPage,
    ...(search.q ? { q: search.q } : {}),
  });
  const data = query.data;

  return (
    <SectionCard
      title="Members"
      description="Members from the last sync. Recent changes on GitHub can take a moment to show up."
      actions={
        <RoleFilter
          label="Role"
          value={role}
          onChange={next => {
            setRole(next);
            void setPage(1);
          }}
        />
      }
    >
      <div className="space-y-4">
        <MemberSearch value={search.text} onChange={search.setText} onClear={search.clear} />
        {query.isPending && <LoadingRows columns={2} />}
        {data && (
          <DataTable
            caption={`Members of ${login}`}
            columns={columns(login)}
            rows={data.data}
            getKey={row => String(row.id)}
            empty={<EmptyState pose="search" title="No members match" headingLevel={3} />}
          />
        )}
        {data && data.page.total_pages > 0 && (
          <Pagination info={data.page} onPageChange={setPage} onPerPageChange={setPerPage} />
        )}
        {query.isError && (
          <ReadError
            error={query.error}
            subject="members"
            org={login}
            retrying={query.isFetching}
            onRetry={() => void query.refetch()}
          />
        )}
      </div>
    </SectionCard>
  );
}
