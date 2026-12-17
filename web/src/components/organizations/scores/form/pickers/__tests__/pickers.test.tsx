import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import axe from 'axe-core';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/api';
import { renderWithProviders } from '@/test/render';
import { unhandled } from '@/test/unhandled';

import { ContributorPicker, KindChips } from '..';

afterEach(() => vi.restoreAllMocks());

const contributors = [
  { user_id: 11, user_login: 'alice', event_count: 9 },
  { user_id: 12, user_login: 'alicia', event_count: 3 },
];

describe('ContributorPicker', () => {
  it('searches by login and filters by GitHub user ID', async () => {
    const spy = vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url !== '/v1/organizations/acme/contributors') return unhandled(config);
      return { data: { data: contributors } };
    });
    const onChange = vi.fn();
    renderWithProviders(<ContributorPicker login="acme" value={[]} onChange={onChange} />);
    expect(spy).not.toHaveBeenCalled();
    const user = userEvent.setup();
    await user.click(screen.getByLabelText('Contributors'));
    await user.keyboard('ali');
    await waitFor(() =>
      expect(spy).toHaveBeenLastCalledWith(expect.objectContaining({ params: { q: 'ali' } }))
    );
    await user.click(await screen.findByRole('option', { name: 'alicia' }));
    expect(onChange).toHaveBeenLastCalledWith(['12']);
  });

  it('shows the login of a picked contributor and lets it be removed', async () => {
    vi.spyOn(api, 'request').mockResolvedValue({ data: { data: contributors } });
    const onChange = vi.fn();
    renderWithProviders(
      <ContributorPicker login="acme" value={['11', '99']} onChange={onChange} />
    );
    expect(screen.getByText('User 99')).toBeInTheDocument();
    const user = userEvent.setup();
    await user.click(screen.getByLabelText('Contributors'));
    expect(
      await screen.findByText('alice', { selector: '[data-slot=combobox-chip]' })
    ).toBeInTheDocument();
    await user.keyboard('{Escape}');
    await user.click(screen.getAllByRole('button', { name: 'Remove' })[1]!);
    expect(onChange).toHaveBeenLastCalledWith(['11']);
  });
});

describe('KindChips', () => {
  it('toggles kinds as pressed buttons and keeps a stable order', async () => {
    const onChange = vi.fn();
    const { container } = renderWithProviders(<KindChips value={['review']} onChange={onChange} />);
    expect(screen.getByRole('button', { name: 'Reviews' })).toHaveAttribute('aria-pressed', 'true');
    await userEvent.setup().click(screen.getByRole('button', { name: 'Commits' }));
    expect(onChange).toHaveBeenLastCalledWith(['commit', 'review']);
    const results = await axe.run(container, { rules: { 'color-contrast': { enabled: false } } });
    expect(results.violations).toEqual([]);
  });
});
