import { describe, expect, it } from 'vitest';

import type { Notification } from '../data';
import { groupNotifications } from '../group-notifications';

const note = (id: number, patch: Partial<Notification> = {}): Notification => ({
  id,
  category: 'org_scores_ready',
  organization: 'acme',
  title: `Scores changed ${id}`,
  body: 'Rankings moved since the last update.',
  url: '/organizations/acme/scores',
  created_at: '2026-12-01T00:00:00Z',
  read_at: null,
  ...patch,
});

describe('groupNotifications', () => {
  it('merges unread rows of one organization and category, newest first', () => {
    const groups = groupNotifications([note(3), note(2), note(1)]);
    expect(groups).toHaveLength(1);
    expect(groups[0]).toMatchObject({ count: 3, unreadIds: [3, 2, 1] });
    expect(groups[0]?.latest.id).toBe(3);
  });

  it('keeps other organizations, other categories and read rows apart', () => {
    const groups = groupNotifications([
      note(4),
      note(3, { organization: 'globex' }),
      note(2, { category: 'org_sync_failed' }),
      note(1, { read_at: '2026-12-02T00:00:00Z' }),
    ]);
    expect(groups.map(g => [g.latest.id, g.count, g.unreadIds])).toEqual([
      [4, 1, [4]],
      [3, 1, [3]],
      [2, 1, [2]],
      [1, 1, []],
    ]);
  });
});
