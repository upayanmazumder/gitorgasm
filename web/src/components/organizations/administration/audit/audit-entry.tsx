import { formatDateTime } from '@/utils';

import type { AuditEntry as Entry } from '../data/audit-schema';

interface Props {
  entry: Entry;
}

export function AuditEntry({ entry }: Props) {
  return (
    <li className="space-y-2 p-4 md:p-6">
      <p className="font-semibold wrap-anywhere">{entry.action}</p>
      <p className="text-sm text-muted-foreground">
        <time dateTime={entry.occurred_at}>{formatDateTime(entry.occurred_at)}</time>
        {' — '}
        {entry.actor_user_id === null
          ? 'Actor not recorded'
          : `Actor user ID ${entry.actor_user_id}`}
      </p>
      {entry.target && <p className="wrap-anywhere">Target: {entry.target}</p>}
      <details>
        <summary className="cursor-pointer">Event details</summary>
        <div className="mt-2 space-y-2">
          <p className="text-sm wrap-anywhere">Request ID: {entry.request_id ?? 'Not recorded'}</p>
          <pre className="overflow-x-auto text-sm">{JSON.stringify(entry.metadata, null, 2)}</pre>
        </div>
      </details>
    </li>
  );
}
