'use client';

import {
  CopyButton,
  DataTable,
  FilterSelect,
  KeyValueList,
  LoadingRows,
  Pagination,
  SectionCard,
  TableToolbar,
  Timestamp,
  usePageParams,
} from '@/components/common';
import { Button } from '@/components/ui';

import { ReadError } from '../../feedback';
import type { AuditEntry } from '../data/audit-schema';
import { useAudit } from '../data/use-audit';
import { ACTION_OPTIONS } from './audit-actions';
import { useAuditFilters } from './use-audit-filters';

function Details({ entry }: { entry: AuditEntry }) {
  const hasMetadata = Object.keys(entry.metadata).length > 0;
  const json = JSON.stringify(entry.metadata, null, 2);
  return (
    <div className="space-y-3">
      <KeyValueList items={[{ label: 'Request ID', value: entry.request_id ?? 'Not recorded' }]} />
      {hasMetadata && (
        <div className="flex items-start gap-2">
          <pre className="min-w-0 flex-1 overflow-x-auto rounded-lg bg-muted p-4 text-sm">
            {json}
          </pre>
          <CopyButton value={json} label="Copy event details" />
        </div>
      )}
    </div>
  );
}

export function AuditPanel({ login }: { login: string }) {
  const { page, perPage, setPage, setPerPage } = usePageParams();
  const filters = useAuditFilters();
  const { action, order } = filters;
  const audit = useAudit(login, {
    page,
    per_page: perPage,
    ...(action !== 'all' ? { action } : {}),
    ...(order !== 'desc' ? { order } : {}),
  });
  const data = audit.data;

  return (
    <SectionCard
      title="Audit history"
      description={`Owner-only history for ${login}.`}
      footer={
        audit.isSuccess && (
          <Button
            variant="ghost"
            size="sm"
            disabled={audit.isFetching}
            onClick={() => void audit.refetch()}
          >
            Refresh
          </Button>
        )
      }
    >
      <div className="pb-4">
        <TableToolbar>
          <FilterSelect
            label="Action"
            value={action}
            options={ACTION_OPTIONS}
            onChange={filters.setAction}
          />
        </TableToolbar>
      </div>
      {audit.isPending && <LoadingRows rows={4} columns={4} />}
      {data && (
        <DataTable
          caption="Audit history"
          rows={data.data}
          getKey={entry => String(entry.id)}
          rowLabel={entry => entry.action}
          sort={{ key: 'occurred', order, onSortChange: filters.setSort }}
          empty={
            <p className="text-muted-foreground">
              {action === 'all' ? 'No audit events yet.' : 'No audit events match this action.'}
            </p>
          }
          rowExpansion={entry => <Details entry={entry} />}
          columns={[
            {
              id: 'action',
              header: 'Event',
              cell: entry => <span className="font-medium">{entry.action}</span>,
            },
            {
              id: 'when',
              header: 'Occurred',
              sortKey: 'occurred',
              sortFirst: 'desc',
              cell: entry => <Timestamp value={entry.occurred_at} />,
            },
            {
              id: 'actor',
              header: 'By',
              cell: entry =>
                entry.actor_user_id === null ? 'Not recorded' : `User ID ${entry.actor_user_id}`,
            },
            { id: 'target', header: 'Target', cell: entry => entry.target ?? '—' },
          ]}
        />
      )}
      {data && data.page.total_pages > 0 && (
        <Pagination info={data.page} onPageChange={setPage} onPerPageChange={setPerPage} />
      )}
      {audit.isError && (
        <ReadError
          error={audit.error}
          subject="audit history"
          org={login}
          retrying={audit.isFetching}
          onRetry={() => void audit.refetch()}
        />
      )}
    </SectionCard>
  );
}
