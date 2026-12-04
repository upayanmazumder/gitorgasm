import { useState } from 'react';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

import { DateRangeField } from '../date-range-field';

let previousZone: string | undefined;

beforeAll(() => {
  previousZone = process.env.TZ;
  process.env.TZ = 'Asia/Kolkata';
  // Only the clock is faked, so the calendar opens on January 2026 and user events still run.
  vi.useFakeTimers({ toFake: ['Date'], shouldAdvanceTime: true });
  vi.setSystemTime(new Date(2026, 0, 15, 12));
  vi.stubGlobal(
    'matchMedia',
    vi.fn(() => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  );
});

afterAll(() => {
  process.env.TZ = previousZone;
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function Harness({ onChange }: { onChange: (start: string, end: string) => void }) {
  const [range, setRange] = useState({ start: '', end: '' });
  return (
    <DateRangeField
      start={range.start}
      end={range.end}
      onChange={(start, end) => {
        setRange({ start, end });
        onChange(start, end);
      }}
    />
  );
}

describe('DateRangeField', () => {
  it('turns picked local days into UTC instants, with optional times', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup({ delay: null });
    render(<Harness onChange={onChange} />);

    await user.click(screen.getByRole('button', { name: /Pick dates/ }));
    await user.click(screen.getByRole('button', { name: /January 1st, 2026/ }));
    await user.click(screen.getByRole('button', { name: /January 3rd, 2026/ }));
    expect(onChange).toHaveBeenLastCalledWith(
      '2025-12-31T18:30:00.000Z',
      '2026-01-03T18:30:00.000Z'
    );
    expect(screen.getByText(/Times are in your time zone \(.*GMT\+5:30\)/)).toBeInTheDocument();

    await user.click(screen.getByRole('switch', { name: 'Set times' }));
    const endTime = screen.getByRole('group', { name: 'End time' });
    expect(within(endTime).getByRole('combobox', { name: 'End time hour' })).toHaveTextContent('5');
    expect(within(endTime).getByRole('button', { name: 'PM' })).toHaveAttribute(
      'aria-pressed',
      'true'
    );
    expect(onChange).toHaveBeenLastCalledWith(
      '2026-01-01T03:30:00.000Z',
      '2026-01-03T11:30:00.000Z'
    );

    await user.click(within(endTime).getByRole('combobox', { name: 'End time hour' }));
    await user.click(await screen.findByRole('option', { name: '6' }));
    expect(onChange).toHaveBeenLastCalledWith(
      '2026-01-01T03:30:00.000Z',
      '2026-01-03T12:30:00.000Z'
    );
  });
});
