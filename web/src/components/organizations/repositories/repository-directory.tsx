'use client';

import { useState } from 'react';

import { Button, Field, Input, panelVariants, StatusMessage } from '@/components/ui';

import { ReadError } from '../feedback';
import type { SyncStatus } from '../sync';
import { RepositoryList } from './repository-list';
import { useRepositories } from './use-repositories';

interface Props {
  login: string;
  status: SyncStatus | undefined;
}

export function RepositoryDirectory({ login, status }: Props) {
  const [page, setPage] = useState<{ q: string; cursor: string | null }>({ q: '', cursor: null });
  const query = useRepositories(login, page.q, page.cursor, status?.succeeded_at ?? null);
  const data = !query.isError ? query.data : undefined;
  const searching = page.q.trim().length > 0;
  return (
    <section className={panelVariants({ className: 'space-y-6 p-6' })}>
      <h2>Repository directory</h2>
      <Field label="Search repositories">
        <Input
          id="repository-search"
          aria-describedby="repository-search-hint"
          type="search"
          maxLength={100}
          value={page.q}
          onChange={event => setPage({ q: event.target.value, cursor: null })}
        />
      </Field>
      <p id="repository-search-hint" className="text-sm text-muted-foreground">
        Case-insensitive literal name search. Percent and underscore are ordinary characters, not
        wildcards.
      </p>
      {query.isPending && <StatusMessage role="status">Loading repositories…</StatusMessage>}
      {query.isError && (
        <ReadError
          error={query.error}
          subject="repositories"
          org={login}
          retrying={query.isFetching}
          onRetry={() => void query.refetch()}
        />
      )}
      {data &&
        (data.data.length ? (
          <>
            <p className="text-sm text-muted-foreground">
              {data.data.length} repositories on this page, ordered by name.
            </p>
            <RepositoryList repositories={data.data} />
          </>
        ) : (
          <StatusMessage role="status">
            {searching
              ? 'No repositories match this literal search.'
              : page.cursor
                ? 'No more repositories on this page. Return to the first page to refresh the directory.'
                : status?.state === 'never'
                  ? 'Repository metadata has not been synced yet. Use Sync now to populate the directory.'
                  : status?.state === 'queued' || status?.state === 'running'
                    ? 'The repository directory is empty while metadata sync is pending.'
                    : 'The repository directory is empty. No repositories are currently available in this installation. Check repository selection on the Access page or sync again.'}
          </StatusMessage>
        ))}
      <div className="flex flex-wrap gap-3">
        {(page.cursor || searching) && (
          <Button variant="outline" onClick={() => setPage({ q: '', cursor: null })}>
            Reset search and pagination
          </Button>
        )}
        {page.cursor && (
          <Button
            variant="outline"
            onClick={() => setPage(current => ({ ...current, cursor: null }))}
          >
            First page
          </Button>
        )}
        {data?.next_cursor && (
          <Button
            variant="outline"
            disabled={query.isFetching}
            onClick={() => setPage(current => ({ ...current, cursor: data.next_cursor }))}
          >
            Next page
          </Button>
        )}
        <Button variant="outline" disabled={query.isFetching} onClick={() => void query.refetch()}>
          Refresh directory
        </Button>
      </div>
    </section>
  );
}
