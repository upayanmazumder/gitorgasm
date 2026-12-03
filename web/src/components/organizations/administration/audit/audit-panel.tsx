'use client';

import { Button, panelVariants, StatusMessage } from '@/components/ui';

import { ReadError } from '../../feedback';
import { useAudit } from '../data/use-audit';
import { AuditEntry } from './audit-entry';

interface Props {
  login: string;
}

export function AuditPanel({ login }: Props) {
  const audit = useAudit(login);
  const entries = audit.data?.pages.flatMap(page => page.data) ?? [];
  return (
    <section aria-labelledby="people-audit-heading" className="min-w-0 space-y-4">
      <h2 id="people-audit-heading">Audit history</h2>
      <p className="max-w-[60ch] text-muted-foreground">
        Owner-only history for {login}, newest first. Events include the actor, target, and request
        details recorded by Gitorgasm.
      </p>
      {audit.isPending && <StatusMessage role="status">Loading audit history…</StatusMessage>}
      {audit.isSuccess && entries.length === 0 && <p>No audit events recorded yet.</p>}
      {entries.length > 0 && (
        <ul className={panelVariants({ padding: 'none', className: 'divide-y divide-border' })}>
          {entries.map(entry => (
            <AuditEntry key={entry.id} entry={entry} />
          ))}
        </ul>
      )}
      {audit.isError && (
        <ReadError
          error={audit.error}
          subject="audit history"
          org={login}
          retrying={audit.isFetching}
          onRetry={() =>
            void (audit.isFetchNextPageError ? audit.fetchNextPage() : audit.refetch())
          }
        />
      )}
      <div className="flex flex-wrap gap-3">
        {audit.hasNextPage && (
          <Button
            variant="outline"
            disabled={audit.isFetching}
            onClick={() => void audit.fetchNextPage()}
          >
            {audit.isFetchingNextPage ? 'Loading older events…' : 'Show older events'}
          </Button>
        )}
        {audit.isSuccess && (
          <Button
            variant="outline"
            disabled={audit.isFetching}
            onClick={() => void audit.refetch()}
          >
            Refresh audit history
          </Button>
        )}
      </div>
    </section>
  );
}
