import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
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
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Your access to acme changed.');
    expect(within(alert).getByRole('link', { name: 'Refresh GitHub access' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login'
    );
  });

  it('keeps unknown failures generic', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(new Error('internal stack'));
    renderView();
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Could not load organization access. Try again.');
    expect(within(alert).getByRole('button', { name: 'Try again' })).toBeEnabled();
    expect(screen.queryByText(/internal stack/)).not.toBeInTheDocument();
  });

  it('keeps the install and refresh links available', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(new Error('internal stack'));
    renderView();
    await screen.findByRole('alert');
    const install = screen.getByRole('link', {
      name: /^Install GitHub App\s*\(opens in a new tab\)$/,
    });
    expect(install).toHaveAttribute('href', '/api/v1/auth/install');
    expect(install).toHaveAttribute('target', '_blank');
    expect(screen.getByRole('heading', { level: 1, name: 'Access' })).toBeInTheDocument();
  });
});
