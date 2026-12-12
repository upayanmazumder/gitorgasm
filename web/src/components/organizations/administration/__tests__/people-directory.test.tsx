import { screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  mockApi,
  peoplePage,
  renderPeople,
  selectOption,
} from '@/test/helpers/people-test-helpers';

afterEach(() => vi.restoreAllMocks());

const members = [
  { id: 11, login: 'alice', role: 'member' },
  { id: 21, login: 'zed', role: 'admin' },
];

function directory() {
  return screen.getByRole('table', { name: 'Members of acme' });
}

describe('members directory', () => {
  it('links each login to its contributor profile and shows plain-text roles', async () => {
    mockApi({ 'GET /members': () => ({ data: members, ...peoplePage(2) }) });
    renderPeople();
    const link = await within(await screen.findByRole('table')).findByRole('link', {
      name: 'alice',
    });
    expect(link).toHaveAttribute('href', '/organizations/acme/contributors/11');
    expect(within(directory()).getByText('Owner')).toBeInTheDocument();
    expect(screen.queryByRole('columnheader', { name: 'GitHub ID' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Show more members' })).not.toBeInTheDocument();
  });

  it('pages through the server and resets to page one when searching', async () => {
    const api = mockApi({
      'GET /members': ({ params }) => ({
        data: members,
        ...peoplePage(2),
        page: { page: Number(params.page ?? 1), per_page: 25, total_items: 60, total_pages: 3 },
      }),
    });
    const { user } = renderPeople({ search: '?page=2' });
    await screen.findByRole('link', { name: 'alice' });
    expect(api.to('GET', '/members')[0].params).toMatchObject({
      sort: 'role',
      order: 'asc',
      page: 2,
      per_page: 25,
    });

    await user.type(screen.getByRole('searchbox', { name: 'Search members' }), 'al');
    expect(api.to('GET', '/members')).toHaveLength(1);
    await waitFor(() =>
      expect(api.to('GET', '/members').at(-1)?.params).toMatchObject({ q: 'al', page: 1 })
    );
  });

  it('filters by role from the URL, sorts by a column, and resets to page one', async () => {
    const api = mockApi({
      'GET /members': ({ params }) => ({
        data: members,
        ...peoplePage(2),
        page: { page: Number(params.page ?? 1), per_page: 25, total_items: 60, total_pages: 3 },
      }),
    });
    const { user } = renderPeople({ search: '?page=2&role=admin' });
    await screen.findByRole('link', { name: 'alice' });
    expect(api.to('GET', '/members')[0].params).toMatchObject({
      role: 'admin',
      sort: 'role',
      order: 'asc',
      page: 2,
    });
    expect(screen.getByRole('columnheader', { name: 'Role' })).toHaveAttribute(
      'aria-sort',
      'ascending'
    );

    await user.click(screen.getByRole('button', { name: 'Member' }));
    await waitFor(() =>
      expect(api.to('GET', '/members').at(-1)?.params).toEqual({
        role: 'admin',
        sort: 'login',
        order: 'asc',
        page: 1,
        per_page: 25,
      })
    );
    expect(screen.getByRole('columnheader', { name: 'Member' })).toHaveAttribute(
      'aria-sort',
      'ascending'
    );

    await selectOption(user, 'Role', 'All roles');
    await waitFor(() =>
      expect(api.to('GET', '/members').at(-1)?.params).toEqual({
        sort: 'login',
        order: 'asc',
        page: 1,
        per_page: 25,
      })
    );
  });
});
