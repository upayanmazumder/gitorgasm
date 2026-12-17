import { screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { renderWithProviders as render } from '@/test/render';

import { defaultForm } from '../form-query';
import { ScoreFilters } from '../score-filters';

describe('ScoreFilters', () => {
  it('has no Apply button: filters apply on their own', () => {
    render(<ScoreFilters login="acme" form={defaultForm} onChange={vi.fn()} pending={false} />);
    expect(screen.queryByRole('button', { name: /Apply|Calculating/ })).not.toBeInTheDocument();
  });

  it('labels the period, explains UTC named periods, and keeps extra filters collapsed', () => {
    render(
      <ScoreFilters
        login="acme"
        form={{ ...defaultForm, period: 'today' }}
        onChange={vi.fn()}
        pending={false}
      />
    );
    expect(screen.getByLabelText('Period')).toHaveTextContent('Today');
    expect(screen.getByText('Named periods use UTC days.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Code' })).toHaveAttribute('aria-pressed', 'false');
    expect(screen.queryByText('Scoring rules')).not.toBeInTheDocument();
  });

  it('opens More filters when a loaded view sets them', () => {
    render(
      <ScoreFilters
        login="acme"
        form={{ ...defaultForm, repositories: ['acme/api'] }}
        onChange={vi.fn()}
        pending={false}
      />
    );
    expect(screen.getByRole('button', { name: 'More filters' })).toHaveAttribute(
      'aria-expanded',
      'true'
    );
    expect(screen.getByText('acme/api')).toBeInTheDocument();
  });
});
