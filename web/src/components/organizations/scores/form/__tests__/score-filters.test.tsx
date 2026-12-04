import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import { defaultForm } from '../form-query';
import { ScoreFilters } from '../score-filters';

function setup(props: { disabled?: boolean; pending?: boolean } = {}) {
  const onSubmit = vi.fn();
  render(
    <ScoreFilters
      form={defaultForm}
      onChange={vi.fn()}
      onSubmit={onSubmit}
      disabled={props.disabled ?? false}
      pending={props.pending ?? false}
    />
  );
  return onSubmit;
}

describe('ScoreFilters', () => {
  it('calls onSubmit once when Show scores is pressed', async () => {
    const onSubmit = setup();

    await userEvent.setup().click(screen.getByRole('button', { name: 'Show scores' }));

    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  it('stays disabled and does not submit while pending', async () => {
    const onSubmit = setup({ pending: true });
    const button = screen.getByRole('button', { name: 'Calculating…' });

    expect(button).toBeDisabled();
    await userEvent.setup().click(button);

    expect(onSubmit).not.toHaveBeenCalled();
  });

  it('labels the period, explains UTC named periods, and keeps extra filters collapsed', () => {
    render(
      <ScoreFilters
        form={{ ...defaultForm, period: 'today' }}
        onChange={vi.fn()}
        onSubmit={vi.fn()}
        disabled={false}
        pending={false}
      />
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
        onSubmit={vi.fn()}
        disabled={false}
        pending={false}
      />
    );
    expect(screen.getByLabelText('Repository')).toHaveValue('acme/api');
  });
});
