'use client';

import { useEffect, useState } from 'react';

import { LoadingRows, SectionCard } from '@/components/common';
import { Button } from '@/components/ui';

import { ReadError } from '../feedback';
import type { SyncStatus } from '../sync';
import { RepositoryEmpty } from './repository-empty';
import { RepositorySearch } from './repository-search';
import { RepositoryTable } from './repository-table';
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
  const debouncing = text !== query.q;
  const updating = debouncing || repositories.isFetching || repositories.isPlaceholderData;
  const nextCursor = data?.next_cursor ?? null;

  const pager = (query.cursor || nextCursor) && (
    <>
      {query.cursor && (
        <Button
          variant="outline"
          size="sm"
          disabled={updating}
          onClick={() => setQuery(current => ({ ...current, cursor: null }))}
        >
          First page
        </Button>
      )}
      {nextCursor && (
        <Button
          variant="outline"
          size="sm"
          disabled={updating}
          onClick={() => {
            // A placeholder cursor belongs to the previous query and is never consumed.
            if (!repositories.isPlaceholderData) {
              setQuery(current => ({ ...current, cursor: nextCursor }));
            }
          }}
        >
          Next page
        </Button>
      )}
    </>
  );

  return (
    <SectionCard title="Repository list" description="Sorted by name." footer={pager || undefined}>
      <div className="space-y-6">
        <RepositorySearch
          value={text}
          updating={updating && !repositories.isPending}
          onChange={setText}
          onClear={() => {
            setText('');
            setQuery({ q: '', cursor: null });
          }}
        />
        {repositories.isPending && <LoadingRows columns={3} />}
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
            <RepositoryTable repositories={data.data} />
          ) : (
            !repositories.isPlaceholderData && (
              <RepositoryEmpty
                login={login}
                searching={query.q.trim().length > 0}
                paged={query.cursor !== null}
                status={status}
              />
            )
          ))}
      </div>
    </SectionCard>
  );
}
