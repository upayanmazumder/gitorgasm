import { LinkButton } from '@/components/ui';

import type { Operation } from '../data';
import { groupResults } from './result-copy';

export function ResultGroups({ operation }: { operation: Operation }) {
  if (operation.mode === 'plan')
    return (
      <section className="space-y-3" aria-labelledby="people-predictions-heading">
        <h3 id="people-predictions-heading">Server plan predictions</h3>
        <p className="text-sm text-muted-foreground">
          Predictions are not execution results. Current state is checked again during execution.
        </p>
        <ul className="divide-y divide-border">
          {operation.results.map(result => (
            <li key={`${result.target_kind}:${result.target_ref}`} className="space-y-1 py-3">
              <p className="font-semibold wrap-anywhere">
                {result.target_kind}: {result.login ?? result.target_ref}
              </p>
              <p>
                Predicted outcome: {result.predicted_status ?? 'not checked yet'}
                {result.predicted_code ? ` (${result.predicted_code})` : ''}
              </p>
              {result.message && <p className="text-sm text-muted-foreground">{result.message}</p>}
            </li>
          ))}
        </ul>
      </section>
    );
  const groups = groupResults(operation);
  return (
    <>
      <nav aria-label="Result groups" className="flex flex-wrap gap-x-6 gap-y-2">
        {groups.map(group => (
          <LinkButton
            key={group.status}
            href={`#people-result-${group.status}`}
            native
            variant="link"
            className="tabular-nums"
          >
            {group.results.length} {group.label}
          </LinkButton>
        ))}
      </nav>
      {groups.map(group => (
        <div key={group.status} className="space-y-2 border-t border-border pt-6">
          <h3 id={`people-result-${group.status}`} tabIndex={-1}>
            {group.label} ({group.results.length})
          </h3>
          <ul aria-labelledby={`people-result-${group.status}`}>
            {group.results.map(result => (
              <li key={`${result.target_kind}:${result.target_ref}`} className="py-2">
                <span className="font-semibold wrap-anywhere">
                  {result.login ?? result.target_ref}
                </span>
                {(result.result_id !== null || result.result_slug !== null) && (
                  <span className="block text-sm text-muted-foreground">
                    Returned ID: {result.result_id ?? 'not returned'}; slug:{' '}
                    {result.result_slug ?? 'not returned'}
                  </span>
                )}
                {result.message && (
                  <span className="block text-sm text-muted-foreground">{result.message}</span>
                )}
              </li>
            ))}
          </ul>
        </div>
      ))}
    </>
  );
}
