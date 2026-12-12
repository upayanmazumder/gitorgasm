import { screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  choose,
  mockApi,
  operation,
  paste,
  peoplePage,
  renderPeople,
  review,
  selectOption,
} from '@/test/helpers/people-test-helpers';

afterEach(() => vi.restoreAllMocks());
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function listed(name: string) {
  return within(screen.getByRole('list', { name }))
    .getAllByRole('listitem')
    .map(item => item.textContent);
}

describe('People request review', () => {
  it('sends nothing until local review creates a no-write server plan with a key', async () => {
    const plan = operation({ mode: 'plan', status: 'planning' });
    const api = mockApi({
      'POST /operations': () => ({ data: plan }),
      'GET /operations/:id': () => ({ data: plan }),
    });
    const { user } = renderPeople();
    await paste(user, 'alice @Bob alice');
    await review(user);
    expect(listed('Exact targets in this request')).toEqual(['alice', 'Bob']);
    expect(screen.getByText('Invite 2 people to acme as members.')).toBeInTheDocument();
    expect(api.to('POST', '/operations')).toHaveLength(0);
    await user.click(screen.getByRole('button', { name: 'Create preview' }));
    await waitFor(() => expect(api.to('POST', '/operations')).toHaveLength(1));
    const [post] = api.to('POST', '/operations');
    expect(post.headers['Idempotency-Key']).toMatch(UUID);
    expect(post.data).toEqual({
      kind: 'invite',
      mode: 'plan',
      targets: [
        { kind: 'login', login: 'alice' },
        { kind: 'login', login: 'Bob' },
      ],
    });
    expect(api.to('POST', '/operations/:id/execute')).toHaveLength(0);
  });

  it('discards Owner acknowledgment on edit and requires it for both Owner role changes', async () => {
    const api = mockApi();
    const { user } = renderPeople();
    await choose(user, 'Change organization role');
    await paste(user, 'alice bob');
    await choose(user, 'Organization owner');
    await review(user);
    const ack = screen.getByRole('checkbox', {
      name: /I understand this changes full admin access/,
    });
    await user.click(screen.getByRole('button', { name: 'Create preview' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Select the confirmation box');
    await waitFor(() => expect(ack).toHaveFocus());
    await user.click(ack);
    await user.click(screen.getByRole('button', { name: 'Edit request' }));
    await choose(user, 'Member');
    await review(user);
    expect(
      screen.getByRole('checkbox', {
        name: /I understand this changes full admin access/,
      })
    ).not.toBeChecked();
    expect(api.to('POST', '/operations')).toHaveLength(0);
  });

  it.each(['Member', 'Organization owner'])(
    'warns that GitHub may invite someone who leaves during a role change to %s',
    async role => {
      const api = mockApi();
      const { user } = renderPeople();
      await choose(user, 'Change organization role');
      await paste(user, 'alice');
      await choose(user, role);
      await review(user);
      expect(
        screen.getByText(/GitHub may invite them back instead of changing their role/)
      ).toHaveTextContent('The request then stops, and people after them are not tried.');
      expect(api.to('POST', '/operations')).toHaveLength(0);
    }
  );

  it('acknowledges team membership that may invite unconfirmed members', async () => {
    const api = mockApi({
      'GET /members': () => ({
        data: [{ id: 11, login: 'alice', role: 'member' }],
        ...peoplePage(1),
      }),
    });
    const { user } = renderPeople();
    await choose(user, 'Add to a team');
    await selectOption(user, 'Team', 'Platform');
    await user.click(await screen.findByRole('checkbox', { name: 'alice' }));
    await paste(user, 'carol');
    await review(user);
    expect(listed('Exact targets in this request')).toEqual(['alice', 'carol']);
    expect(screen.getByText(/GitHub may invite carol to acme/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Create preview' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Select the confirmation box');
    expect(api.to('POST', '/operations')).toHaveLength(0);
  });

  it('blocks the actor from role changes and removal', async () => {
    const api = mockApi();
    const { user } = renderPeople();
    await choose(user, 'Remove from the organization');
    await paste(user, 'OWNER bob');
    await user.click(screen.getByRole('button', { name: 'Review request' }));
    expect(await screen.findByText('Fix these problems, then review again.')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Remove 1 person' }));
    expect(listed('Selected people')).toHaveLength(1);
    expect(api.to('POST', '/operations')).toHaveLength(0);
  });

  it('refuses to invite a selected current member', async () => {
    mockApi({
      'GET /members': () => ({
        data: [{ id: 11, login: 'alice', role: 'member' }],
        ...peoplePage(1),
      }),
    });
    const { user } = renderPeople();
    await choose(user, 'Add to a team');
    await user.click(await screen.findByRole('checkbox', { name: 'alice' }));
    await choose(user, 'Invite to the organization');
    await user.click(screen.getByRole('button', { name: 'Review request' }));
    expect(await screen.findByText('Fix these problems, then review again.')).toBeInTheDocument();
  });
});
