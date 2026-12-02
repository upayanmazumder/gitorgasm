import { panelVariants } from '@/components/ui';

import { eventTotal } from '../analytics/display';
import type { Repository } from './data';

interface Props {
  repositories: Repository[];
  ingested: boolean;
}

export function ProfileRepositories({ repositories, ingested }: Props) {
  return (
    <section
      aria-labelledby="profile-repositories-heading"
      className={panelVariants({ className: 'min-w-0 space-y-4' })}
    >
      <h2 id="profile-repositories-heading">Repository activity</h2>
      {repositories.length ? (
        <div
          className="max-w-full overflow-x-auto"
          role="region"
          aria-label="Contributor repository activity"
          tabIndex={0}
        >
          <table className="w-full min-w-[34rem] text-left">
            <caption className="sr-only">
              Recorded events and line totals by repository in the contributor period
            </caption>
            <thead>
              <tr className="border-b border-border">
                <th scope="col" className="p-3">
                  Repository
                </th>
                <th scope="col" className="p-3 text-right">
                  Events
                </th>
                <th scope="col" className="p-3 text-right">
                  Lines added
                </th>
                <th scope="col" className="p-3 text-right">
                  Lines deleted
                </th>
              </tr>
            </thead>
            <tbody>
              {repositories.map(repository => (
                <tr key={repository.repository_id} className="border-b border-border last:border-0">
                  <th scope="row" className="max-w-64 p-3 font-normal wrap-anywhere">
                    <a
                      className="underline underline-offset-4"
                      href={`https://github.com/${repository.full_name.split('/').map(encodeURIComponent).join('/')}`}
                    >
                      {repository.full_name}
                    </a>
                  </th>
                  <td className="p-3 text-right tabular-nums">{eventTotal(repository.counts)}</td>
                  <td className="p-3 text-right tabular-nums">{repository.additions}</td>
                  <td className="p-3 text-right tabular-nums">{repository.deletions}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <p className="text-muted-foreground">
          {ingested
            ? 'No repository activity in this period.'
            : 'Repository activity has not been ingested yet.'}
        </p>
      )}
    </section>
  );
}
