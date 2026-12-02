import { LinkButton } from '@/components/ui';

import type { Repository } from './schemas';

interface Props {
  repositories: Repository[];
}

export function RepositoryList({ repositories }: Props) {
  return (
    <ul className="divide-y divide-border">
      {repositories.map(repository => (
        <li key={repository.github_id} className="space-y-3 py-6 first:pt-0 last:pb-0">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h3 className="min-w-0 break-words">{repository.full_name}</h3>
            <LinkButton
              native
              variant="outline"
              href={`https://github.com/${repository.full_name.split('/').map(encodeURIComponent).join('/')}`}
            >
              View on GitHub<span className="sr-only">: {repository.full_name}</span>
            </LinkButton>
          </div>
          {repository.description && <p className="break-words">{repository.description}</p>}
          <p className="text-sm text-muted-foreground">
            {repository.visibility ?? (repository.private ? 'private' : 'public')}
            {' · '}
            {repository.language ?? 'No language reported'}
            {' · '}
            {repository.stargazers} stars
            {repository.fork && ' · Fork'}
            {repository.archived && ' · Archived'}
          </p>
          <dl className="grid gap-3 text-sm md:grid-cols-2">
            <div>
              <dt className="font-medium">Default branch</dt>
              <dd className="break-words">{repository.default_branch ?? 'Not reported'}</dd>
            </div>
            <div>
              <dt className="font-medium">Last pushed (UTC)</dt>
              <dd>
                {repository.pushed_at
                  ? new Date(repository.pushed_at).toISOString()
                  : 'Not reported'}
              </dd>
            </div>
            <div>
              <dt className="font-medium">Metadata synced (UTC)</dt>
              <dd>{new Date(repository.synced_at).toISOString()}</dd>
            </div>
          </dl>
        </li>
      ))}
    </ul>
  );
}
