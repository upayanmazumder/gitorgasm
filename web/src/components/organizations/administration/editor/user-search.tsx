import { useState } from 'react';
import * as z from 'zod';

import { LoadingRows, Notice } from '@/components/common';
import {
  Button,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  Input,
  ScrollArea,
} from '@/components/ui';
import { useZodForm } from '@/hooks';

import { ReadError } from '../../feedback';
import { useUserSearch } from '../data';
import { togglePerson, type Person } from '../draft';
import { LimitNotice } from './limit-notice';
import { PersonCheckRow } from './person-check-row';

// Mirrors the q parameter of searchAdministrationUsers in contracts/openapi/paths/administration.yaml.
const searchSchema = z.object({
  q: z
    .string()
    .trim()
    .min(1, 'Enter a username or name.')
    .min(2, 'Enter at least 2 characters.')
    .max(64, 'Enter at most 64 characters.')
    .regex(/^[A-Za-z0-9_ -]+$/, 'Use letters, numbers, spaces, hyphens, and underscores only.'),
});

interface Props {
  login: string;
  people: readonly Person[];
  max: number;
  onChange: (people: Person[]) => void;
}

export function UserSearch({ login, people, max, onChange }: Props) {
  const [submitted, setSubmitted] = useState<string | null>(null);
  const form = useZodForm(searchSchema, { defaultValues: { q: '' } });
  const search = useUserSearch(login, submitted);
  const rows = search.data?.pages.flatMap(page => page.data) ?? [];
  const partial = search.data?.pages.some(page => page.incomplete_results) ?? false;
  const error = form.formState.errors.q?.message;

  return (
    <div className="space-y-4">
      <h4>Search public GitHub users</h4>
      <form
        role="search"
        aria-label="Public GitHub users"
        onSubmit={form.handleSubmit(values => setSubmitted(values.q))}
        className="flex flex-col gap-3 md:flex-row md:items-end"
      >
        <Field data-invalid={error ? true : undefined} className="md:flex-1">
          <FieldLabel htmlFor="people-search-q">Username or name</FieldLabel>
          <Input
            id="people-search-q"
            {...form.register('q')}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? 'people-search-error' : 'people-search-help'}
          />
        </Field>
        <Button type="submit" variant="outline">
          Search
        </Button>
      </form>
      <FieldError id="people-search-error">{error}</FieldError>
      <FieldDescription id="people-search-help">
        Search finds public accounts only. Paste usernames for private or managed accounts.
      </FieldDescription>
      {submitted !== null && search.isPending && <LoadingRows rows={3} columns={2} />}
      {search.isSuccess && rows.length === 0 && (
        <Notice tone="info">No public GitHub users match “{submitted}”.</Notice>
      )}
      {partial && (
        <Notice tone="warning">GitHub returned partial results. Some people may be missing.</Notice>
      )}
      {rows.length > 0 && (
        <ScrollArea className="max-h-80 rounded-lg border">
          <ul aria-label="Search results" className="divide-y">
            {rows.map(row => {
              const checked = people.some(person => person.key === row.login.toLowerCase());
              return (
                <PersonCheckRow
                  key={row.id}
                  login={row.login}
                  githubId={row.id}
                  label={row.login}
                  checked={checked}
                  disabled={!checked && people.length >= max}
                  onCheckedChange={next =>
                    onChange(
                      togglePerson(
                        people,
                        { login: row.login, id: row.id, member: false },
                        next,
                        max
                      )
                    )
                  }
                />
              );
            })}
          </ul>
        </ScrollArea>
      )}
      {search.isError && (
        <ReadError
          error={search.error}
          subject="search results"
          org={login}
          retrying={search.isFetching}
          onRetry={() =>
            void (search.isFetchNextPageError ? search.fetchNextPage() : search.refetch())
          }
          rateLimited="GitHub search limit reached. Wait a minute, then search again. You can paste usernames instead."
        />
      )}
      {search.hasNextPage && (
        <Button
          variant="outline"
          size="sm"
          onClick={() => void search.fetchNextPage()}
          disabled={search.isFetchingNextPage}
        >
          Show more results
        </Button>
      )}
      {people.length >= max && <LimitNotice max={max} />}
    </div>
  );
}
