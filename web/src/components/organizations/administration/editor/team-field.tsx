import { LoadingRows, Notice } from '@/components/common';
import {
  Button,
  Field,
  FieldLabel,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui';

import { ReadError } from '../../feedback';
import { useTeams } from '../data';
import type { Team } from '../draft';

interface Props {
  login: string;
  team: Team | null;
  onChange: (team: Team | null) => void;
}

export function TeamField({ login, team, onChange }: Props) {
  const teams = useTeams(login);
  const loaded = teams.data?.pages.flatMap(page => page.data) ?? [];

  if (teams.isPending) return <LoadingRows rows={1} columns={1} />;
  if (teams.isError && loaded.length === 0) {
    return (
      <ReadError
        error={teams.error}
        subject="teams"
        org={login}
        retrying={teams.isFetching}
        onRetry={() => void teams.refetch()}
      />
    );
  }
  if (loaded.length === 0) {
    return (
      <Notice
        tone="info"
        title={`${login} has no teams.`}
        action={
          <Button
            variant="outline"
            size="sm"
            onClick={() => void teams.refetch()}
            disabled={teams.isFetching}
          >
            Reload teams
          </Button>
        }
      >
        Create a team on GitHub, then reload the teams.
      </Notice>
    );
  }

  // A retried draft names its team by slug, which can sit on a page that is not loaded yet.
  const items = loaded.map(item => ({ value: item.slug, label: item.name }));
  if (team && !items.some(item => item.value === team.slug)) {
    items.unshift({ value: team.slug, label: team.name });
  }
  return (
    <div className="max-w-md space-y-3">
      <Field>
        <FieldLabel htmlFor="people-team">Team</FieldLabel>
        <Select
          items={items}
          value={team?.slug ?? null}
          onValueChange={value => {
            const chosen = items.find(item => item.value === value);
            onChange(chosen ? { slug: chosen.value, name: chosen.label } : null);
          }}
        >
          <SelectTrigger id="people-team" className="w-full">
            <SelectValue placeholder="Choose a team" />
          </SelectTrigger>
          <SelectContent>
            {items.map(item => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      {teams.isError && (
        <ReadError
          error={teams.error}
          subject="teams"
          org={login}
          retrying={teams.isFetching}
          onRetry={() =>
            void (teams.isFetchNextPageError ? teams.fetchNextPage() : teams.refetch())
          }
        />
      )}
      {teams.hasNextPage && (
        <Button
          variant="outline"
          size="sm"
          onClick={() => void teams.fetchNextPage()}
          disabled={teams.isFetchingNextPage}
        >
          Show more teams
        </Button>
      )}
    </div>
  );
}
