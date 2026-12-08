import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { defaultForm } from '../form-query';
import { ScoreFilters } from '../score-filters';

describe('ScoreFilters', () => {
  it('has no Apply button: filters apply on their own', () => {
    render(<ScoreFilters form={defaultForm} onChange={vi.fn()} pending={false} />);
    expect(screen.queryByRole('button', { name: /Apply|Calculating/ })).not.toBeInTheDocument();
  });

  it('labels the period, explains UTC named periods, and keeps extra filters collapsed', () => {
    render(
      <ScoreFilters form={{ ...defaultForm, period: 'today' }} onChange={vi.fn()} pending={false} />
    );
    expect(screen.getByLabelText('Period')).toHaveTextContent('Today');
    expect(screen.getByText('Named periods use UTC days.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Code' })).toHaveAttribute('aria-pressed', 'false');
    expect(screen.queryByLabelText('Scoring rules (JSON)')).not.toBeInTheDocument();
  });

  it('opens More filters when a loaded view sets them', () => {
    render(
      <ScoreFilters
        form={{ ...defaultForm, repository: 'acme/api' }}
        onChange={vi.fn()}
        pending={false}
      />
    );
    expect(screen.getByLabelText('Repository')).toHaveValue('acme/api');
  });
});
