import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';

import { ContributorView } from '../contributor-view';

afterEach(() => vi.restoreAllMocks());

function renderView() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <NuqsTestingAdapter>
      <QueryClientProvider client={client}>
        <ContributorView login="acme" userID="9" />
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
}

describe('ContributorView read failures', () => {
  it('asks a signed-out visitor to sign in', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(new ApiError({ message: 'raw', status: 401 }));
    renderView();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Your session ended. Sign in again.'
    );
    expect(screen.getByRole('link', { name: 'Sign in again' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login'
    );
  });

  it('offers access recovery when the organization is no longer visible', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(new ApiError({ message: 'raw', status: 404 }));
    renderView();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.getByRole('link', { name: 'Refresh GitHub access' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login'
    );
  });

  it('describes outages without upstream text', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(
      new ApiError({ message: 'proxy detail', code: 'ERR_BAD_RESPONSE', status: 502 })
    );
    renderView();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not load contributor activity. The service may be temporarily unavailable. Try again in a moment.'
    );
    expect(screen.queryByText(/proxy detail/)).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeEnabled();
  });
});
