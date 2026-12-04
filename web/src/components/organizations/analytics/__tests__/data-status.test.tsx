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
  render(
    <DataStatus
      login="acme"
      state={{ ...state, ...overrides }}
      processing={processingProgress(status)}
    />
  );
}

describe('Analytics DataStatus with queue progress', () => {
  it('keeps legacy copy and publication time without processing', () => {
    show({ pending: true });
    expect(screen.getByRole('status')).toHaveTextContent(
      'An update is pending. Showing previously published activity.'
    );
    expect(screen.getByText(/Data as of 2026-12-01T00:00:00.000Z \(UTC\)/)).toBeInTheDocument();
  });

  it('lets running ingestion win over a historical failure and keeps the data boundary', () => {
    show(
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
      'Contribution ingestion is running. The previous attempt failed. Showing previously published activity.'
    );
    expect(screen.getByText(/2 of 9 tracked repositories handled/)).toBeInTheDocument();
    expect(screen.getByText(/Data as of 2026-12-01T00:00:00.000Z/)).toBeInTheDocument();
  });

  it('keeps a scoped publication visible while full collection runs', () => {
    show(
      { last_ingested_at: null, fresh: false, pending: true },
      syncStatus({
        processing: processing({ ingestion: { state: 'running', retry_at: null } }),
      })
    );
    expect(screen.getByRole('status')).toHaveTextContent(
      'Contribution ingestion is running. Showing previously published activity.'
    );
    expect(screen.getByText(/Data as of 2026-12-01T00:00:00.000Z/)).toBeInTheDocument();
  });

  it('lists the long-running repository beside the running message and keeps the data boundary', () => {
    show(
      { pending: true },
      syncStatus({
        processing: processing({
          ingestion: { state: 'running', retry_at: null },
          active_repositories: [checkpoint({ phase: 'issues' })],
        }),
      })
    );
    expect(screen.getAllByRole('status')).toHaveLength(1);
    const item = screen.getByRole('listitem');
    expect(item).toHaveTextContent('acme/monolith');
    expect(item).toHaveTextContent('Issues');
    expect(screen.getByText(/Data as of 2026-12-01T00:00:00.000Z/)).toBeInTheDocument();
  });

  it('does not claim full coverage after a scoped publication', () => {
    show({ last_ingested_at: null, fresh: false });
    expect(screen.getByRole('status')).toHaveTextContent(
      'Showing published activity. Full organization coverage is not confirmed.'
    );
  });

  it('does not claim activity exists before the first ingestion and links stopped work to its sync status', () => {
    show(
      { last_ingested_at: null, data_as_of: null },
      syncStatus({
        processing: processing({ ingestion: { state: 'failed', retry_at: null } }),
      })
    );
    expect(screen.getByRole('status')).toHaveTextContent(
      'Contribution ingestion stopped after a failure. No activity has been published yet.'
    );
    expect(screen.getByRole('link', { name: 'Review sync status' })).toHaveAttribute(
      'href',
      '/organizations/acme/repositories'
    );
  });
});
