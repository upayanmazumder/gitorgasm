import { fireEvent, render, screen, within } from '@testing-library/react';
import axe from 'axe-core';
import { describe, expect, it } from 'vitest';

import { ActivityHeatmap } from '../activity-heatmap';
import type { Heatmap } from '../data';

const state = {
  generation: 1,
  scored_generation: 1,
  last_ingested_at: '2026-12-01T00:00:00Z',
  last_scored_at: '2026-12-01T00:00:00Z',
  ingestion_failed: false,
  input_version: 1,
  data_as_of: '2026-12-01T00:00:00Z',
  pending_work: false,
  fresh: true,
  pending: false,
};

function heatmap(count: (index: number) => number, length = 365): Heatmap {
  const start = Date.UTC(2026, 0, 1);
  return {
    from: '2026-01-01T00:00:00Z',
    to: '2026-12-31T00:00:00Z',
    state,
    days: Array.from({ length }, (_, index) => ({
      date: new Date(start + index * 86_400_000).toISOString().slice(0, 10),
      count: count(index),
    })),
  };
}

async function violations(container: HTMLElement) {
  const results = await axe.run(container, { rules: { 'color-contrast': { enabled: false } } });
  return results.violations.map(violation => violation.id);
}

describe('ActivityHeatmap', () => {
  it('exposes exact dates and counts through the slider only', async () => {
    const { container } = render(<ActivityHeatmap heatmap={heatmap(index => index % 4)} />);
    const slider = screen.getByRole('slider', { name: 'Explore a day (UTC)' });
    expect(slider).toHaveAttribute('aria-valuetext', '2026-12-31 (UTC): 0 recorded events');

    fireEvent.change(slider, { target: { value: '1' } });
    expect(slider).toHaveAttribute('aria-valuetext', '2026-01-02 (UTC): 1 recorded event');
    expect(screen.getByText('2026-01-02 (UTC): 1 recorded event')).toBeInTheDocument();
    fireEvent.change(slider, { target: { value: '2' } });
    expect(slider).toHaveAttribute('aria-valuetext', '2026-01-03 (UTC): 2 recorded events');

    const region = screen.getByRole('region', { name: /Activity heatmap/ });
    expect(region).toHaveAttribute('tabindex', '0');
    expect(within(region).queryAllByRole('img')).toEqual([]);
    expect(within(region).queryAllByRole('listitem')).toEqual([]);
    expect(region.querySelector('ol')).toHaveAttribute('aria-hidden', 'true');
    expect(region.querySelectorAll('li')).toHaveLength(365);
    expect(screen.queryAllByRole('img')).toEqual([]);
    expect(await violations(container)).toEqual([]);
  });

  it('renders an all-zero year with an explanation and no violations', async () => {
    const { container } = render(<ActivityHeatmap heatmap={heatmap(() => 0)} />);
    expect(screen.getByText('No recorded events in these 365 days.')).toBeInTheDocument();
    expect(screen.getByRole('slider')).toHaveAttribute(
      'aria-valuetext',
      '2026-12-31 (UTC): 0 recorded events'
    );
    expect(await violations(container)).toEqual([]);
  });

  it('renders an empty heatmap without grid or slider', async () => {
    const { container } = render(<ActivityHeatmap heatmap={heatmap(() => 0, 0)} />);
    expect(
      screen.getByText('Daily activity will appear after ingestion completes.')
    ).toBeInTheDocument();
    expect(screen.queryByRole('slider')).not.toBeInTheDocument();
    expect(screen.queryByRole('region', { name: /Activity heatmap/ })).not.toBeInTheDocument();
    expect(await violations(container)).toEqual([]);
  });

  it('reports a failed first ingestion without claiming there is prior activity', () => {
    render(
      <ActivityHeatmap
        heatmap={{
          from: null,
          to: null,
          days: [],
          state: {
            ...state,
            generation: 0,
            scored_generation: 0,
            last_ingested_at: null,
            last_scored_at: null,
            data_as_of: null,
            ingestion_failed: true,
            fresh: false,
            pending: true,
          },
        }}
      />
    );
    expect(screen.getByRole('status')).toHaveTextContent(
      'Contribution ingestion failed. No activity has been published yet.'
    );
  });
});
