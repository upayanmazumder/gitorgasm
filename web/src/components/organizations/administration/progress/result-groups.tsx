import { StatusBadge, type StatusTone } from '@/components/common';

import type { Operation, ResultStatus, TargetResult } from '../data';
import { groupResults } from './result-copy';

const TONES: Record<ResultStatus, StatusTone> = {
  succeeded: 'success',
  invited: 'success',
  unchanged: 'neutral',
  failed: 'error',
  unknown: 'warning',
  not_attempted: 'warning',
  running: 'working',
  queued: 'neutral',
};

function ResultRow({ result }: { result: TargetResult }) {
  return (
    <li className="space-y-0.5 py-2">
      <span className="font-medium wrap-anywhere">{result.login ?? result.target_ref}</span>
      {(result.result_id !== null || result.result_slug !== null) && (
        <span className="block text-sm text-muted-foreground">
          GitHub ID {result.result_id ?? 'not returned'}, slug{' '}
          {result.result_slug ?? 'not returned'}
        </span>
      )}
      {result.message && (
        <span className="block text-sm text-muted-foreground">{result.message}</span>
      )}
    </li>
  );
}

export function ResultGroups({ operation }: { operation: Operation }) {
  const groups = groupResults(operation);
  const plan = operation.mode === 'plan';

  return (
    <section aria-labelledby="people-results-heading" className="space-y-4">
      <h4 id="people-results-heading">{plan ? 'What the preview expects' : 'Results'}</h4>
      {plan && (
        <p className="text-sm text-muted-foreground">
          These are expectations. Applying checks the current state again.
        </p>
      )}
      {groups.map(group => (
        <div key={group.status} className="space-y-1 border-t pt-3">
          <h5 id={`people-result-${group.status}`} className="flex items-center gap-2">
            <StatusBadge tone={TONES[group.status]}>{group.label}</StatusBadge>
            <span className="text-sm text-muted-foreground tabular">{group.results.length}</span>
          </h5>
          <ul aria-labelledby={`people-result-${group.status}`} className="divide-y">
            {group.results.map(result => (
              <ResultRow key={`${result.target_kind}:${result.target_ref}`} result={result} />
            ))}
          </ul>
        </div>
      ))}
    </section>
  );
}
