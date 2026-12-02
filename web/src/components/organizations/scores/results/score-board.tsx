import Link from 'next/link';

import type { ContributorScore, RepositoryScore, TeamScore } from '../data';
import { ScoreDetails } from './score-details';

interface Props {
  login: string;
  title: string;
  rows: ContributorScore[] | RepositoryScore[] | TeamScore[];
}

export function ScoreBoard({ login, title, rows }: Props) {
  return (
    <section aria-label={title} className="min-w-0 space-y-4">
      <h3>{title}</h3>
      {rows.length === 0 ? (
        <p className="text-muted-foreground">No activity in this period.</p>
      ) : (
        <div
          className="max-w-full overflow-x-auto"
          tabIndex={0}
          role="region"
          aria-label={`${title} score table`}
        >
          <table className="w-full text-left text-sm">
            <thead>
              <tr className="border-b border-border">
                <th scope="col" className="p-3">
                  Rank
                </th>
                <th scope="col" className="p-3">
                  {title === 'Contributors'
                    ? 'Contributor'
                    : title === 'Teams'
                      ? 'Team'
                      : 'Repository'}
                </th>
                <th scope="col" className="p-3">
                  Points
                </th>
                <th scope="col" className="p-3">
                  Lines added
                </th>
                <th scope="col" className="p-3">
                  Lines deleted
                </th>
                <th scope="col" className="p-3">
                  Contribution details
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map(row => (
                <tr
                  key={
                    'userId' in row ? row.userId : 'repoName' in row ? row.repoName : row.teamSlug
                  }
                  className="border-b border-border last:border-b-0"
                >
                  <td className="p-3 align-top tabular-nums">{row.rank}</td>
                  <th scope="row" className="p-3 align-top font-normal">
                    {'userId' in row ? (
                      <Link
                        className="underline underline-offset-4"
                        href={`/organizations/${encodeURIComponent(login)}/contributors/${row.userId}`}
                      >
                        {row.userLogin || `User ${row.userId}`}
                      </Link>
                    ) : 'repoName' in row ? (
                      row.repoName
                    ) : (
                      <>
                        <span>{row.teamName || row.teamSlug}</span>
                        <span className="block text-muted-foreground">
                          {row.memberCount} members
                        </span>
                      </>
                    )}
                  </th>
                  <td className="p-3 align-top tabular-nums">{Number(row.score.toFixed(2))}</td>
                  <td className="p-3 align-top tabular-nums">{row.additions}</td>
                  <td className="p-3 align-top tabular-nums">{row.deletions}</td>
                  <td className="p-3 align-top">
                    <ScoreDetails row={row} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
