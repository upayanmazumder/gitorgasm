import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';
import { SignInProvider } from '@/components/auth';
import { SidebarProvider } from '@/components/ui/sidebar';
import { TooltipProvider } from '@/components/ui/tooltip';

import { NavUser } from '../nav-user';

const push = vi.fn();
const toastError = vi.fn();
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push }),
  usePathname: () => '/organizations/acme',
  useSearchParams: () => new URLSearchParams('view=teams'),
}));
vi.mock('sonner', () => ({ toast: { error: (message: string) => toastError(message) } }));

const user = { github_id: 7, login: 'alice', name: 'Alice', avatar_url: null };
const organization = {
  login: 'acme',
  github_id: 11,
  avatar_url: null,
  repository_count: 2,
  suspended: false,
  last_synced_at: null,
};

beforeEach(() => {
  vi.stubGlobal('matchMedia', () => ({
    matches: false,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  push.mockReset();
  toastError.mockReset();
});

function setup() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <SignInProvider>
        <TooltipProvider>
          <SidebarProvider>
            <NavUser />
          </SidebarProvider>
        </TooltipProvider>
      </SignInProvider>
    </QueryClientProvider>
  );
  return client;
}

async function openMenu() {
  const events = userEvent.setup();
  await events.click(await screen.findByRole('button', { name: /Alice\s*@alice/ }));
  return events;
}

describe('NavUser sign-out', () => {
  it('exposes real installation and refresh links and removes private cache after logout', async () => {
    vi.spyOn(api, 'request').mockImplementation(async config => ({
      data:
        config.url === '/v1/me'
          ? user
          : config.url === '/v1/organizations'
            ? { data: [organization] }
            : undefined,
    }));
    const client = setup();
    const events = await openMenu();
    expect(await screen.findByRole('menuitem', { name: 'Install GitHub App' })).toHaveAttribute(
      'href',
      '/api/v1/auth/install'
    );
    expect(screen.getByRole('menuitem', { name: 'Refresh GitHub access' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login?return_to=%2Forganizations%2Facme%3Fview%3Dteams'
    );
    client.setQueryData(['scores', 'acme'], { private: true });
    await events.click(screen.getByRole('menuitem', { name: 'Sign out' }));

    await events.click(await screen.findByRole('button', { name: 'Sign in' }));
    expect(
      within(await screen.findByRole('dialog')).getByRole('link', { name: 'Sign in with GitHub' })
    ).toHaveAttribute('href', expect.stringMatching(/^\/api\/v1\/auth\/login\?return_to=/));
    expect(push).toHaveBeenCalledWith('/organizations');
    expect(client.getQueryData(['scores', 'acme'])).toBeUndefined();
  });

  it('keeps the account visible and reports the failure when logout fails', async () => {
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url === '/v1/auth/logout')
        throw new ApiError({ message: 'Unavailable', status: 503 });
      return { data: config.url === '/v1/me' ? user : { data: [organization] } };
    });
    setup();
    const events = await openMenu();
    await events.click(await screen.findByRole('menuitem', { name: 'Sign out' }));

    await waitFor(() => expect(toastError).toHaveBeenCalledWith('Could not sign out. Try again.'));
    expect(push).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: /Alice\s*@alice/ })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Sign in' })).not.toBeInTheDocument();
  });
});
