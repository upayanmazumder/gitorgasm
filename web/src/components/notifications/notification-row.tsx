'use client';

import { Timestamp } from '@/components/common';
import { Badge } from '@/components/ui/badge';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu';
import { NewTabHint } from '@/components/ui/new-tab-hint';

import type { NotificationGroup } from './group-notifications';

interface Props {
  group: NotificationGroup;
  onOpen: (group: NotificationGroup) => void;
}

export function NotificationRow({ group, onOpen }: Props) {
  const { latest, count } = group;
  const unread = group.unreadIds.length > 0;
  const external = latest.url.startsWith('https://');
  return (
    <DropdownMenuItem className="items-start gap-2 py-1.5" onClick={() => onOpen(group)}>
      <span
        aria-hidden="true"
        className={unread ? 'mt-2 size-2 shrink-0 rounded-full bg-primary' : 'size-2 shrink-0'}
      />
      <span className="grid min-w-0 flex-1">
        <span className="flex min-w-0 items-center gap-2">
          <span className="truncate font-medium">
            {unread && <span className="sr-only">Unread: </span>}
            {latest.title}
            {external && <NewTabHint />}
          </span>
          {count > 1 && (
            <Badge variant="secondary" className="tabular">
              {count}
              <span className="sr-only"> updates</span>
            </Badge>
          )}
        </span>
        <span className="flex min-w-0 items-baseline gap-2 text-sm text-muted-foreground">
          {count === 1 && <span className="truncate">{latest.body}</span>}
          <Timestamp value={latest.created_at} className="shrink-0" />
        </span>
      </span>
    </DropdownMenuItem>
  );
}
