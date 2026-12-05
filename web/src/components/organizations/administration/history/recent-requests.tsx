'use client';

import {
  DataTable,
  LoadingRows,
  Pagination,
  SectionCard,
  StatusLabel,
  Timestamp,
  usePageParams,
} from '@/components/common';
import { pluralize } from '@/utils/text';

import { ReadError } from '../../feedback';
import { useRecentOperations, type Operation, type OperationSummary } from '../data';
import { people } from '../draft';
import { RequestLink, requestTitle, STATUS } from './request-cells';

interface Props {
  login: string;
  receipt: string | null;
  active: Operation | undefined;
  onOpen: (id: string) => void;
  register: (target: string) => (element: HTMLElement | null) => void;
}

const COUNTED_BY_TARGET = ['invitation_cancellation', 'team_create', 'team_update', 'team_delete'];

function who(row: OperationSummary) {
  if (!COUNTED_BY_TARGET.includes(row.kind)) return people(row.target_count);
  return `${row.target_count} ${pluralize(row.target_count, 'target')}`;
}

export function RecentRequests({ login, receipt, active, onOpen, register }: Props) {
  const { page, perPage, setPage, setPerPage } = usePageParams();
  const list = useRecentOperations(login, { page, per_page: perPage });
  const data = list.data;
  const statusOf = (row: OperationSummary) =>
    active && active.id === row.id ? active.status : row.status;

  return (
    <SectionCard
      title="Recent requests"
      description={`Your latest requests in ${login}, newest first. Open one to see its results.`}
    >
      <span tabIndex={-1} ref={register('history')} className="sr-only">
        Recent requests
      </span>
      {list.isPending && <LoadingRows rows={3} columns={4} />}
      {data && (
        <DataTable
          caption="Recent requests"
          rows={data.data}
          getKey={row => row.id}
          empty={
            <p className="text-muted-foreground">
              No requests yet. Requests you send show up here.
            </p>
          }
          columns={[
            {
              id: 'what',
              header: 'What',
              cell: row => (
                <RequestLink id={row.id} current={receipt === row.id} onOpen={onOpen}>
                  {requestTitle(row)}
                </RequestLink>
              ),
            },
            { id: 'who', header: 'Who', cell: who },
            {
              id: 'status',
              header: 'Status',
              cell: row => {
                const status = STATUS[statusOf(row)];
                return <StatusLabel tone={status.tone}>{status.label}</StatusLabel>;
              },
            },
            { id: 'created', header: 'Sent', cell: row => <Timestamp value={row.created_at} /> },
          ]}
        />
      )}
      {data && data.page.total_pages > 0 && (
        <Pagination info={data.page} onPageChange={setPage} onPerPageChange={setPerPage} />
      )}
      {list.isError && (
        <ReadError
          error={list.error}
          subject="recent requests"
          org={login}
          retrying={list.isFetching}
          onRetry={() => void list.refetch()}
        />
      )}
    </SectionCard>
  );
}
