import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import type { AxiosRequestConfig } from 'axios';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/api';
import { TooltipProvider } from '@/components/ui/tooltip';

import { AccessView } from '../access-view';

afterEach(() => vi.restoreAllMocks());

const access = {
  installation_id: 7,
  repository_selection: 'all',
  suspended: false,
  permissions: { contents: 'read' },
  events: ['push'],
  requirements: [
    { key: 'contents', required: 'read', granted: 'read', satisfied: true, feature: 'sync' },
    { key: 'issues', required: 'read', granted: '', satisfied: false, feature: 'ingest' },
    {
      key: 'pull_request',
      required: 'subscribed',
      granted: '',
      satisfied: false,
      feature: 'incremental_ingest',
    },
  ],
  capabilities: { sync: true, ingest: false, team_scores: false, people: false },
  checked_at: '2026-12-04T09:00:00Z',
};

const administration = {
  data: {
    organization: 'acme',
    actor: { github_id: 1, login: 'octo' },
    can_manage: false,
    reason: 'not_owner',
    max_batch_size: 50,
  },
};

function renderView() {
  vi.spyOn(api, 'request').mockImplementation(async (config: AxiosRequestConfig) => ({
    data: config.url?.endsWith('/administration') ? administration : access,
  }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <TooltipProvider delay={0}>
        <AccessView login="acme" />
      </TooltipProvider>
    </QueryClientProvider>
  );
}

describe('AccessView', () => {
  it('shows permissions, events, and what the app can do', async () => {
    renderView();
    const permissions = await screen.findByRole('region', { name: 'Permissions' });
    const issues = within(permissions).getByRole('row', { name: /Issues/ });
    expect(issues).toHaveTextContent('Collecting activity');
    expect(issues).toHaveTextContent('Missing');
    expect(within(permissions).getByRole('row', { name: /Contents/ })).toHaveTextContent('Granted');

    const events = screen.getByRole('region', { name: 'Events' });
    expect(events).toHaveTextContent('Pull requests');
    expect(events).toHaveTextContent('Not subscribed');
    expect(events).toHaveTextContent('Pushes');

    const capabilities = screen.getByRole('region', { name: 'What you can do' });
    expect(capabilities).toHaveTextContent('Needs Issues (read), has none.');
    expect(
      await within(capabilities).findByText('Only owners can change people.')
    ).toBeInTheDocument();
    expect(screen.getByText(/Checked/).querySelector('time')).toHaveAttribute(
      'datetime',
      '2026-12-04T09:00:00.000Z'
    );
  });
});
