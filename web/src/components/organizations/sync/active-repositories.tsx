import { useId } from 'react';

import type { ActiveRepository } from './schemas';

const phaseLabel: Record<ActiveRepository['phase'], string> = {
  commits: 'Commits',
  pulls: 'Pull requests',
  issues: 'Issues',
  comments: 'Comments',
  review_comments: 'Review comments',
};

interface Props {
  repositories: ActiveRepository[];
}

// Outside the live region: each checkpoint changes these counts and must not re-announce.
export function ActiveRepositories({ repositories }: Props) {
  const headingId = useId();
  if (repositories.length === 0) return null;
  return (
    <div role="group" aria-labelledby={headingId} className="space-y-2">
      <p id={headingId} className="font-medium">
        Repositories being collected now
      </p>
      <p className="text-sm text-muted-foreground">
        Events collected are staged contribution events so far. They are not necessarily published
        yet, and the count is not a percentage or a time estimate.
      </p>
      <ul className="divide-y divide-border">
        {repositories.map(item => (
          <li key={item.repository} className="space-y-1 py-3 first:pt-0 last:pb-0">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span className="min-w-0 font-medium break-words">{item.repository}</span>
              <span className="rounded-control border border-input px-2 text-sm">
                {phaseLabel[item.phase]}
              </span>
            </div>
            <p className="text-sm text-muted-foreground">
              <span className="tabular-nums">{item.events_collected.toLocaleString()}</span>{' '}
              {item.events_collected === 1 ? 'event' : 'events'} collected.{' '}
              {item.checkpoint_at ? (
                <>
                  Last checkpoint (UTC):{' '}
                  <time dateTime={item.checkpoint_at}>{item.checkpoint_at}</time>.
                </>
              ) : (
                'No checkpoint time was recorded.'
              )}
            </p>
          </li>
        ))}
      </ul>
    </div>
  );
}
