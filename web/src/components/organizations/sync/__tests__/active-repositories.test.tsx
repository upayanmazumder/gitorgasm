import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { processingProgress } from '../processing';
import { ProcessingNotice } from '../processing-notice';
import {
  processingSchema,
  syncStatusSchema,
  type ActiveRepository,
  type Processing,
} from '../schemas';
import { SyncDetails } from '../sync-details';
import { checkpoint, processing, settled, syncStatus } from './fixtures';

const running = { state: 'running', retry_at: null } as const;
const phases = ['commits', 'pulls', 'issues', 'comments', 'review_comments'] as const;

function progressFor(overrides: Partial<Processing>) {
  return processingProgress(syncStatus({ processing: processing(overrides) }))!;
}

describe('active repository contract', () => {
  it('accepts every phase, a null checkpoint, and servers without the field', () => {
    const entries = phases.map((phase, index) =>
      checkpoint({ phase, repository: `acme/r${index}`, ...(index ? { checkpoint_at: null } : {}) })
    );
    const parsed = processingSchema.parse({ ...processing(), active_repositories: entries });
    expect(parsed.active_repositories).toHaveLength(5);
    expect(processingSchema.parse(processing()).active_repositories).toBeUndefined();
    expect(
      syncStatusSchema.parse(syncStatus({ processing: processing() })).processing
    ).toBeTruthy();
  });

  it('rejects unknown phases, fractional or negative counts, and non-UTC-parsable times', () => {
    for (const bad of [
      checkpoint({ phase: 'releases' as never }),
      checkpoint({ events_collected: -1 }),
      checkpoint({ events_collected: 1.5 }),
      checkpoint({ checkpoint_at: 'yesterday' }),
    ]) {
      expect(
        processingSchema.safeParse({ ...processing(), active_repositories: [bad] }).success
      ).toBe(false);
    }
  });

  it('caps the list at eight, keeps server order, and normalizes checkpoint times to UTC', () => {
    const many = Array.from({ length: 11 }, (_, i) =>
      checkpoint({ repository: `acme/r${i}`, ...(i === 1 ? { checkpoint_at: null } : {}) })
    );
    const { activeRepositories } = progressFor({ ingestion: running, active_repositories: many });
    expect(activeRepositories.map(item => item.repository)).toEqual(
      many.slice(0, 8).map(item => item.repository)
    );
    expect(activeRepositories[0]?.checkpoint_at).toBe('2026-12-03T05:00:00.000Z');
    expect(activeRepositories[1]?.checkpoint_at).toBeNull();
  });

  it('shows entries for every working ingestion state but never for stopped or scoring work', () => {
    const active = [checkpoint()];
    for (const state of ['queued', 'running', 'retrying', 'recovering'] as const) {
      const progress = progressFor({
        ingestion: { state, retry_at: null },
        active_repositories: active,
      });
      expect(progress.activeRepositories).toHaveLength(1);
    }
    expect(
      progressFor({
        ingestion: { state: 'failed', retry_at: null },
        active_repositories: active,
      }).activeRepositories
    ).toEqual([]);
    expect(
      progressFor({ ingestion: settled, scoring: running, active_repositories: active })
        .activeRepositories
    ).toEqual([]);
  });
});

describe('ProcessingNotice with active repositories', () => {
  function show(entries: ActiveRepository[]) {
    render(
      <ProcessingNotice
        progress={progressFor({ ingestion: running, active_repositories: entries })}
        subject="scores"
        published
      />
    );
  }

  it('lists repository, phase, localized count, and the UTC checkpoint outside the live message', () => {
    show([
      checkpoint(),
      checkpoint({
        repository: 'acme/docs',
        phase: 'review_comments',
        events_collected: 1,
        checkpoint_at: '2026-12-03T06:15:00Z',
      }),
    ]);
    const group = screen.getByRole('group', { name: 'Repositories being collected now' });
    const [first, second] = within(group).getAllByRole('listitem');
    expect(first).toHaveTextContent('acme/monolith');
    expect(first).toHaveTextContent('Commits');
    expect(first).toHaveTextContent(`${(35_214).toLocaleString()} events collected`);
    expect(first).toHaveTextContent('Last checkpoint (UTC): 2026-12-03T05:00:00.000Z');
    expect(within(first!).getByText('2026-12-03T05:00:00.000Z')).toHaveAttribute(
      'datetime',
      '2026-12-03T05:00:00.000Z'
    );
    expect(second).toHaveTextContent('Review comments');
    expect(second).toHaveTextContent('1 event collected');
    expect(screen.getByRole('status')).not.toContainElement(group);
    expect(group.closest('[aria-live]')).toBeNull();
    expect(group).toHaveTextContent(/not necessarily published/);
    expect(group).toHaveTextContent(/not a percentage or a time estimate/);
    expect(group.textContent).not.toMatch(/ETA|remaining|%/);
  });

  it('shows a null checkpoint count without inventing a time', () => {
    show([checkpoint({ checkpoint_at: null, events_collected: 0 })]);
    const item = screen.getByRole('listitem');
    expect(item).toHaveTextContent('0 events collected. No checkpoint time was recorded.');
    expect(item.querySelector('time')).toBeNull();
  });

  it('renders no group without entries', () => {
    show([]);
    expect(screen.queryByRole('group')).not.toBeInTheDocument();
  });
});

describe('Repositories sync details with active repositories', () => {
  it('shows the current checkpoint after an interrupted retry', () => {
    render(
      <SyncDetails
        status={syncStatus({
          processing: processing({
            ingestion: { state: 'recovering', retry_at: null },
            active_repositories: [checkpoint({ phase: 'pulls', events_collected: 12_000 })],
          }),
        })}
      />
    );
    expect(screen.getAllByRole('status')).toHaveLength(1);
    expect(screen.getByRole('status')).toHaveTextContent(
      'Contribution ingestion is recovering from an interruption.'
    );
    expect(screen.getByRole('listitem')).toHaveTextContent('Pull requests');
    expect(screen.getByRole('listitem')).toHaveTextContent(
      `${(12_000).toLocaleString()} events collected`
    );
  });
});
