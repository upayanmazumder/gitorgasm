import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { processingProgress } from '../../sync';
import { checkpoint, processing, syncStatus } from '../../sync/__tests__/fixtures';
import type { AnalyticsState } from '../data';
import { DataStatus } from '../display';

const state: AnalyticsState = {
  ...syncStatus().scoring,
  fresh: true,
  pending: false,
};

function show(overrides: Partial<AnalyticsState>, status = syncStatus()) {
  return render(
    <DataStatus
      login="acme"
      state={{ ...state, ...overrides }}
      processing={processingProgress(status)}
    />
  );
}

function expectUpdatedTime(container: HTMLElement) {
  expect(screen.getByText(/^Updated/)).toBeInTheDocument();
  expect(container.querySelector('time[datetime="2026-12-01T00:00:00.000Z"]')).toBeInTheDocument();
}

describe('Analytics DataStatus with queue progress', () => {
  it('shows the stored state and the update time without processing', () => {
    const { container } = show({ pending: true });
    expect(screen.getByRole('status')).toHaveTextContent(
      'An update is on the way. Showing the last ready activity.'
    );
    expectUpdatedTime(container);
  });

  it('lets running collection win over a historical failure and keeps the update time', () => {
    const { container } = show(
      { ingestion_failed: true, pending: true },
      syncStatus({
        processing: processing({
          ingestion: { state: 'running', retry_at: null },
          repositories: { completed: 2, total: 9 },
        }),
      })
    );
    expect(screen.getAllByRole('status')).toHaveLength(1);
    expect(screen.getByRole('status')).toHaveTextContent(
      'Collecting activity from GitHub. The last try failed. Showing the last ready activity.'
    );
    expect(screen.queryByText(/collection failed/)).not.toBeInTheDocument();
    expect(screen.getByText('2 of 9')).toBeInTheDocument();
    expectUpdatedTime(container);
  });

  it('keeps scoped ready activity visible while full collection runs', () => {
    const { container } = show(
      { last_ingested_at: null, fresh: false, pending: true },
      syncStatus({
        processing: processing({ ingestion: { state: 'running', retry_at: null } }),
      })
    );
    expect(screen.getByRole('status')).toHaveTextContent(
      'Collecting activity from GitHub. Showing the last ready activity.'
    );
    expectUpdatedTime(container);
  });

  it('lists the long-running repository beside the running message', () => {
    const { container } = show(
      { pending: true },
      syncStatus({
        processing: processing({
          ingestion: { state: 'running', retry_at: null },
          active_repositories: [checkpoint({ phase: 'issues' })],
        }),
      })
    );
    expect(screen.getAllByRole('status')).toHaveLength(1);
    expect(screen.getByText('acme/monolith')).toBeInTheDocument();
    expect(screen.getByText('Issues')).toBeInTheDocument();
    expectUpdatedTime(container);
  });

  it('does not claim full coverage after a scoped collection', () => {
    show({ last_ingested_at: null, fresh: false });
    expect(screen.getByRole('status')).toHaveTextContent(
      'Showing ready activity. Some repositories may not be collected yet.'
    );
  });

  it('says activity is up to date when fresh', () => {
    show({});
    expect(screen.getByRole('status')).toHaveTextContent('Activity is up to date.');
  });

  it('does not claim activity exists before the first collection and links stopped work to sync status', () => {
    const { container } = show(
      { last_ingested_at: null, data_as_of: null },
      syncStatus({
        processing: processing({ ingestion: { state: 'failed', retry_at: null } }),
      })
    );
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Collecting activity stopped after an error. No activity is ready yet.'
    );
    expect(screen.getByRole('link', { name: 'Check sync status' })).toHaveAttribute(
      'href',
      '/organizations/acme/repositories'
    );
    expect(screen.queryByText(/^Updated/)).not.toBeInTheDocument();
    expect(container.querySelector('time')).not.toBeInTheDocument();
  });
});
