import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { syncStatusSchema, type SyncStatus } from '../schemas';
import { SyncDetails } from '../sync-details';
import { peopleSyncPending, syncStatusPending } from '../use-sync-status';

const complete: SyncStatus = {
  state: 'succeeded',
  requested_at: '2026-12-01T00:00:00Z',
  started_at: '2026-12-01T00:00:01Z',
  finished_at: '2026-12-01T00:00:02Z',
  succeeded_at: '2026-12-01T00:00:02Z',
  repositories_seen: 2,
  error: null,
  people: {
    last_started_at: '2026-12-01T00:00:01Z',
    last_succeeded_at: '2026-12-01T00:00:02Z',
    last_finished_at: '2026-12-01T00:00:02Z',
    last_error_code: null,
  },
  scoring: {
    generation: 2,
    scored_generation: 2,
    last_ingested_at: '2026-12-01T00:00:02Z',
    last_scored_at: '2026-12-01T00:00:03Z',
    ingestion_failed: false,
    input_version: 2,
    data_as_of: '2026-12-01T00:00:00Z',
    pending_work: false,
  },
};

describe('independent organization sync state', () => {
  it('validates all three published stages', () => {
    expect(syncStatusSchema.parse(complete)).toEqual(complete);
    expect(syncStatusSchema.safeParse({ ...complete, scoring: { generation: 1 } }).success).toBe(
      false
    );
    expect(syncStatusSchema.safeParse({ ...complete, error: 'upstream secret' }).success).toBe(
      false
    );
  });

  it('stops pending detection after every stage settles', () => {
    expect(syncStatusPending(complete)).toBe(false);
    expect(syncStatusPending({ ...complete, state: 'failed', error: 'github_forbidden' })).toBe(
      false
    );
  });

  it('keeps metadata and score generation work independent', () => {
    expect(syncStatusPending({ ...complete, state: 'queued' })).toBe(true);
    expect(syncStatusPending({ ...complete, state: 'running' })).toBe(true);
    expect(
      syncStatusPending({ ...complete, scoring: { ...complete.scoring, pending_work: true } })
    ).toBe(true);
    expect(
      syncStatusPending({ ...complete, scoring: { ...complete.scoring, scored_generation: 1 } })
    ).toBe(true);
  });

  it('recognizes a new People sync even when the previous finish exists', () => {
    const people = { ...complete.people, last_started_at: '2026-12-02T00:00:00Z' };
    expect(peopleSyncPending(people)).toBe(true);
    expect(syncStatusPending({ ...complete, people })).toBe(true);
    expect(peopleSyncPending({ ...people, last_finished_at: '2026-12-02T00:00:01Z' })).toBe(false);
  });

  it.each([
    [0, 'Contribution ingestion failed. No scores have been published yet.'],
    [2, 'Contribution ingestion failed. Previously published scores remain available.'],
  ])('reports whether a failed ingestion has published scores (%i)', (generation, message) => {
    const { getByRole } = render(
      <SyncDetails
        status={{
          ...complete,
          scoring: {
            ...complete.scoring,
            generation,
            scored_generation: generation,
            last_ingested_at: generation ? complete.scoring.last_ingested_at : null,
            last_scored_at: generation ? complete.scoring.last_scored_at : null,
            data_as_of: generation ? complete.scoring.data_as_of : null,
            ingestion_failed: true,
          },
        }}
      />
    );
    expect(getByRole('alert')).toHaveTextContent(message);
  });

  it('converts database offsets to UTC across metadata, directory, and scoring status', () => {
    const { container } = render(
      <SyncDetails
        status={{
          ...complete,
          succeeded_at: '2026-12-01T05:30:02+05:30',
          people: {
            ...complete.people,
            last_succeeded_at: '2026-12-02T05:30:02+05:30',
          },
          scoring: {
            ...complete.scoring,
            data_as_of: '2026-12-03T05:30:02+05:30',
          },
        }}
      />
    );

    expect(container).not.toHaveTextContent('+05:30');
    expect(container).toHaveTextContent('2026-12-01T00:00:02.000Z');
    expect(container).toHaveTextContent('2026-12-02T00:00:02.000Z');
    expect(container).toHaveTextContent('2026-12-03T00:00:02.000Z');
  });
});
