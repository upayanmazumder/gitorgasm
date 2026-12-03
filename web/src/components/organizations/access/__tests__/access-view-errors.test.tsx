import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';

import { AccessView } from '../access-view';

afterEach(() => vi.restoreAllMocks());

function renderView() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <AccessView login="acme" />
    </QueryClientProvider>
  );
}

describe('AccessView read failures', () => {
  it('offers access recovery on 403', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(new ApiError({ message: 'raw', status: 403 }));
    renderView();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.getAllByRole('link', { name: 'Refresh GitHub access' }).length).toBeGreaterThan(
      0
    );
  });

  it('keeps unknown failures generic', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(new Error('internal stack'));
    renderView();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not load organization access. Try again.'
    );
    expect(screen.queryByText(/internal stack/)).not.toBeInTheDocument();
  });
});
