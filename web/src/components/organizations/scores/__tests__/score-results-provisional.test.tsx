import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { processingProgress } from '../../sync';
import { checkpoint, processing, syncStatus } from '../../sync/__tests__/fixtures';
import { ScoreResults } from '../results';
import { daily } from './fixtures';

const progress = processingProgress(
  syncStatus({
    processing: processing({
      ingestion: { state: 'running', retry_at: null },
      active_repositories: [checkpoint({ phase: 'pulls' })],
    }),
  })
);

function show(overrides: { pending?: boolean; stale?: boolean; provisional?: boolean }) {
  render(
    <ScoreResults
      login="acme"
      result={{ ...daily, fresh: false, provisional: overrides.provisional ?? true }}
      processing={progress}
      stale={overrides.stale ?? false}
      pending={overrides.pending ?? false}
      exporting={false}
      onExport={vi.fn()}
      onReset={vi.fn()}
    />
  );
}

describe('ScoreResults provisional snapshots under pending and stale copy', () => {
  it.each([
    ['pending', { pending: true }, 'Calculating new scores. Previous results remain visible.'],
    [
      'stale',
      { stale: true },
      'These custom results use an earlier scoring generation. Choose Show scores to update this view.',
    ],
  ])('keeps %s copy, adds the provisional notice, and lists checkpoints once', (_, flags, copy) => {
    show(flags);
    expect(screen.getAllByRole('status')).toHaveLength(1);
    expect(screen.getByRole('status')).toHaveTextContent(copy);
    expect(screen.getByRole('status')).toHaveTextContent('Final scores will replace them.');
    const group = screen.getByRole('group', { name: 'Repositories being collected now' });
    expect(screen.getByRole('status')).not.toContainElement(group);
    expect(group).toHaveTextContent('Pull requests');
    expect(screen.getByText('alice')).toBeInTheDocument();
  });

  it('adds no provisional wording for non-provisional pending results', () => {
    show({ pending: true, provisional: false });
    expect(screen.getByRole('status')).not.toHaveTextContent(/provisional/i);
    expect(screen.queryByText('Provisional')).not.toBeInTheDocument();
    expect(screen.getByRole('group', { name: 'Repositories being collected now' })).toBeVisible();
  });
});
