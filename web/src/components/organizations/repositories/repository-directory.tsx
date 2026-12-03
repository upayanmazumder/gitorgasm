'use client';

import { useEffect, useState } from 'react';

import { Button, Field, Input, panelVariants, StatusMessage } from '@/components/ui';

import { ReadError } from '../feedback';
import type { SyncStatus } from '../sync';
import { RepositoryList } from './repository-list';
import { useRepositories } from './use-repositories';

const SEARCH_DEBOUNCE_MS = 300;

interface Props {
  login: string;
  status: SyncStatus | undefined;
}

export function RepositoryDirectory({ login, status }: Props) {
  const [text, setText] = useState('');
  const [query, setQuery] = useState<{ q: string; cursor: string | null }>({
    q: '',
    cursor: null,
  });
  useEffect(() => {
    if (text === query.q) return;
    const timer = window.setTimeout(() => setQuery({ q: text, cursor: null }), SEARCH_DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [text, query.q]);

  const repositories = useRepositories(login, query.q, query.cursor, status?.succeeded_at ?? null);
  const data = !repositories.isError ? repositories.data : undefined;
  const searching = query.q.trim().length > 0;
  const debouncing = text !== query.q;
  const updating = debouncing || repositories.isFetching || repositories.isPlaceholderData;
  return (
    <section className={panelVariants({ className: 'space-y-6 p-6' })}>
      <h2>Repository directory</h2>
      <Field label="Search repositories">
        <Input
          id="repository-search"
          aria-describedby={
            updating ? 'repository-search-hint repository-search-status' : 'repository-search-hint'
          }
          type="search"
          maxLength={100}
          value={text}
          onChange={event => setText(event.target.value)}
        />
      </Field>
      <p id="repository-search-hint" className="text-sm text-muted-foreground">
        Case-insensitive literal name search. Percent and underscore are ordinary characters, not
        wildcards.
      </p>
      {updating && (
        <div id="repository-search-status">
          <StatusMessage role="status">
            {repositories.isPending ? 'Loading repositories…' : 'Updating the repository list…'}
          </StatusMessage>
        </div>
      )}
      {repositories.isError && (
        <ReadError
          error={repositories.error}
          subject="repositories"
          org={login}
          retrying={repositories.isFetching}
          onRetry={() => void repositories.refetch()}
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
          !repositories.isPlaceholderData && (
            <StatusMessage role="status">
              {searching
                ? 'No repositories match this literal search.'
                : query.cursor
                  ? 'No more repositories on this page. Return to the first page to refresh the directory.'
                  : status?.state === 'never'
                    ? 'Repository metadata has not been synced yet. Use Sync now to populate the directory.'
                    : status?.state === 'queued' || status?.state === 'running'
                      ? 'The repository directory is empty while metadata sync is pending.'
                      : 'The repository directory is empty. No repositories are currently available in this installation. Check repository selection on the Access page or sync again.'}
            </StatusMessage>
          )
        ))}
      <div className="flex flex-wrap gap-3">
        {(query.cursor || text !== '' || searching) && (
          <Button
            variant="outline"
            onClick={() => {
              setText('');
              setQuery({ q: '', cursor: null });
            }}
          >
            Reset search and pagination
          </Button>
        )}
        {query.cursor && (
          <Button
            variant="outline"
            disabled={updating}
            onClick={() => setQuery(current => ({ ...current, cursor: null }))}
          >
            First page
          </Button>
        )}
        {data?.next_cursor && (
          <Button
            variant="outline"
            disabled={updating}
            onClick={() => {
              // A placeholder cursor belongs to the previous query and is never consumed.
              if (!repositories.isPlaceholderData) {
                setQuery(current => ({ ...current, cursor: data.next_cursor }));
              }
            }}
          >
            Next page
          </Button>
        )}
        <Button
          variant="outline"
          disabled={repositories.isFetching}
          onClick={() => void repositories.refetch()}
        >
          Refresh directory
        </Button>
      </div>
    </section>
  );
}
