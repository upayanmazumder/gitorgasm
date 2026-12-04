import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { TooltipProvider } from '@/components/ui/tooltip';

import { Timestamp } from '../timestamp';

let previous: string | undefined;

beforeAll(() => {
  previous = process.env.TZ;
  process.env.TZ = 'Asia/Kolkata';
});

afterAll(() => {
  process.env.TZ = previous;
});

describe('Timestamp', () => {
  it('marks up the UTC instant and shows the exact local time on focus', async () => {
    const user = userEvent.setup();
    const { container } = render(
      <TooltipProvider delay={0}>
        <Timestamp value="2026-12-04T14:30:00+05:30" />
      </TooltipProvider>
    );

    const time = container.querySelector('time');
    expect(time).toHaveAttribute('datetime', '2026-12-04T09:00:00.000Z');

    await user.tab();
    expect(time).toHaveFocus();
    expect(await screen.findByText(/GMT\+5:30/)).toBeInTheDocument();
  });

  it('renders the fallback for a missing value', () => {
    render(<Timestamp value={null} fallback="Not reported" />);
    expect(screen.getByText('Not reported')).toBeInTheDocument();
  });
});
