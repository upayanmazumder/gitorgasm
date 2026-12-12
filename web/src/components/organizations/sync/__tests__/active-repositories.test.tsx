import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { checkpoint, processing, settled, syncStatus } from '@/test/fixtures/sync';

import { processingProgress } from '../processing';
import { ProcessingNotice } from '../processing-notice';
import { processingSchema, syncStatusSchema } from '../schemas';
import { SyncActivity } from '../sync-activity';
import type { ActiveRepository, Processing } from '../types';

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

  it('lists repository, phase, count, and the checkpoint instant outside the live message', () => {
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
    const [, first, second] = within(group).getAllByRole('row');
    expect(first).toHaveTextContent('acme/monolith');
    expect(first).toHaveTextContent('Commits');
    expect(first).toHaveTextContent('35,214');
    expect(first!.querySelector('time')).toHaveAttribute('datetime', '2026-12-03T05:00:00.000Z');
    expect(second).toHaveTextContent('Review comments');
    expect(second!.querySelector('time')).toHaveAttribute('datetime', '2026-12-03T06:15:00.000Z');
    expect(screen.getByRole('status')).not.toContainElement(group);
    expect(group.closest('[aria-live]')).toBeNull();
    expect(group).toHaveTextContent(
      'Events found so far. They show up in scores after processing.'
    );
    expect(group.textContent).not.toMatch(/ETA|remaining|%|UTC/);
  });

  it('shows a null checkpoint count without inventing a time', () => {
    show([checkpoint({ checkpoint_at: null, events_collected: 0 })]);
    const [, row] = screen.getAllByRole('row');
    expect(row).toHaveTextContent('0');
    expect(row).toHaveTextContent('Not recorded');
    expect(row!.querySelector('time')).toBeNull();
  });

  it('renders no group without entries', () => {
    show([]);
    expect(screen.queryByRole('group')).not.toBeInTheDocument();
  });
});

describe('ProcessingNotice states', () => {
  it('shows working progress with coverage for running collection', () => {
    render(
      <ProcessingNotice
        progress={progressFor({ ingestion: running, repositories: { completed: 3, total: 9 } })}
        subject="activity"
        published={false}
      />
    );
    expect(screen.getByRole('status')).toHaveTextContent(
      'Collecting activity from GitHub. No activity is ready yet.'
    );
    expect(screen.getByText('3 of 9')).toBeInTheDocument();
  });

  it('turns stopped work into an error with a link to sync status', () => {
    render(
      <ProcessingNotice
        progress={progressFor({ ingestion: { state: 'failed', retry_at: null } })}
        subject="scores"
        published
        login="acme"
      />
    );
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Collecting activity stopped after an error. Showing the last ready scores.'
    );
    expect(screen.getByRole('link', { name: 'Check sync status' })).toHaveAttribute(
      'href',
      '/organizations/acme/repositories'
    );
  });
});

describe('Repositories sync activity with active repositories', () => {
  it('shows the current checkpoint after an interrupted retry', () => {
    render(
      <SyncActivity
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
      'Collecting activity is resuming after an interruption.'
    );
    const [, row] = screen.getAllByRole('row');
    expect(row).toHaveTextContent('Pull requests');
    expect(row).toHaveTextContent('12,000');
  });
});
