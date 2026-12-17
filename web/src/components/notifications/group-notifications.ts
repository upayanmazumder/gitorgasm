import type { Notification } from './data';

export interface NotificationGroup {
  key: string;
  latest: Notification;
  /** Unread notification ids in this group; opening the group marks them all read. */
  unreadIds: number[];
  count: number;
}

/**
 * Merges unread notifications that share an organization and category into one group, newest
 * first. Read notifications stay one per row. The input is ordered newest first.
 */
export function groupNotifications(items: readonly Notification[]): NotificationGroup[] {
  const groups: NotificationGroup[] = [];
  const unread = new Map<string, NotificationGroup>();
  for (const n of items) {
    if (n.read_at !== null) {
      groups.push({ key: `n${n.id}`, latest: n, unreadIds: [], count: 1 });
      continue;
    }
    const key = `${n.organization ?? ''}:${n.category}`;
    const group = unread.get(key);
    if (group) {
      group.unreadIds.push(n.id);
      group.count += 1;
      continue;
    }
    const created = { key: `g${n.id}`, latest: n, unreadIds: [n.id], count: 1 };
    unread.set(key, created);
    groups.push(created);
  }
  return groups;
}
