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
      view="contributors"
      onViewChange={vi.fn()}
      onReset={vi.fn()}
    />
  );
}

describe('ScoreResults early results under pending and stale copy', () => {
  it.each([
    ['pending', { pending: true }, 'Calculating new scores. Previous results stay visible.'],
    ['stale', { stale: true }, 'These results use older data. Choose Show scores to update them.'],
  ])(
    'keeps %s copy, adds the early-results notice, and lists checkpoints once',
    (_, flags, copy) => {
      show(flags);
      expect(screen.getAllByRole('status')).toHaveLength(1);
      expect(screen.getByRole('status')).toHaveTextContent(copy);
      expect(screen.getByRole('status')).toHaveTextContent('Final scores will replace them.');
      const group = screen.getByRole('group', { name: 'Repositories being collected now' });
      expect(screen.getByRole('status')).not.toContainElement(group);
      expect(group).toHaveTextContent('Pull requests');
      expect(screen.getByText('alice')).toBeInTheDocument();
    }
  );

  it('labels early results in the header badge', () => {
    show({});
    expect(screen.getByText('Early results')).toBeInTheDocument();
  });

  it('adds no provisional wording for non-provisional pending results', () => {
    show({ pending: true, provisional: false });
    expect(screen.getByRole('status')).not.toHaveTextContent(/early results/i);
    expect(screen.queryByText('Early results')).not.toBeInTheDocument();
    expect(screen.getByText('Updating')).toBeInTheDocument();
    expect(screen.getByRole('group', { name: 'Repositories being collected now' })).toBeVisible();
  });
});
