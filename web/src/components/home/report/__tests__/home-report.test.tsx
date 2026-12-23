import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';

import { HomeReport } from '../home-report';

const push = vi.fn();
const toastError = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));
vi.mock('sonner', () => ({ toast: { error: (message: string) => toastError(message) } }));

const status = (state: string) => ({
  status: state,
  error_code: null,
  requested_at: '2026-12-05T10:00:00Z',
  finished_at: null,
  data_as_of: null,
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  push.mockReset();
  toastError.mockReset();
});

function setup() {
  const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <HomeReport />
    </QueryClientProvider>
  );
  return userEvent.setup();
}

async function start(text: string) {
  const events = setup();
  if (text) await events.type(screen.getByLabelText('GitHub organization'), text);
  await events.click(screen.getByRole('button', { name: 'Get report' }));
}

function requested(login: string) {
  return expect.objectContaining({
    method: 'POST',
    url: `/v1/public/organizations/${login}/report`,
  });
}

describe('home report form', () => {
  it.each([
    ['@acme', 'acme'],
    ['https://github.com/acme/', 'acme'],
    ['https://github.com/acme/web?tab=readme', 'acme'],
    ['  acme  ', 'acme'],
  ])('normalizes %s and opens the organization', async (text, login) => {
    const request = vi.spyOn(api, 'request').mockResolvedValue({ data: status('queued') });
    await start(text);
    await waitFor(() => expect(push).toHaveBeenCalledWith(`/organizations/${login}`));
    expect(request).toHaveBeenCalledWith(requested(login));
  });

  it.each(['', 'a b', '-acme', 'acme-', 'a--b', 'a'.repeat(40)])(
    'rejects %j without a request',
    async text => {
      const request = vi.spyOn(api, 'request');
      await start(text);
      expect(await screen.findByText('Enter a GitHub organization name.')).toBeInTheDocument();
      expect(request).not.toHaveBeenCalled();
      expect(push).not.toHaveBeenCalled();
    }
  );

  it('navigates when the report is already fresh', async () => {
    vi.spyOn(api, 'request').mockResolvedValue({ data: status('ready') });
    await start('acme');
    await waitFor(() => expect(push).toHaveBeenCalledWith('/organizations/acme'));
  });

  it('navigates when the organization is installed', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(
      new ApiError({ message: 'Installed', status: 409, code: 'organization_installed' })
    );
    await start('acme');
    await waitFor(() => expect(push).toHaveBeenCalledWith('/organizations/acme'));
  });

  it('shows a field error when rate limited', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(
      new ApiError({ message: 'Slow down', status: 429, code: 'public_report_rate_limited' })
    );
    await start('acme');
    expect(await screen.findByText('Too many report requests. Try again later.')).toBeVisible();
    expect(screen.getByLabelText('GitHub organization')).toHaveFocus();
    expect(push).not.toHaveBeenCalled();
  });

  it('shows a field error when reports are disabled', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(
      new ApiError({ message: 'Off', status: 503, code: 'public_reports_disabled' })
    );
    await start('acme');
    expect(await screen.findByText("Public reports aren't available right now.")).toBeVisible();
  });

  it('toasts other failures', async () => {
    vi.spyOn(api, 'request').mockRejectedValue(new ApiError({ message: 'Boom', status: 500 }));
    await start('acme');
    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith('Could not request a report. Try again.')
    );
    expect(push).not.toHaveBeenCalled();
  });
});
