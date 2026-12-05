import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import axe from 'axe-core';
import { describe, expect, it, vi } from 'vitest';

import { ApiError } from '@/api';
import { SignInProvider } from '@/components/auth';

import { isReadDenied, ReadError } from '../read-error';

function renderError(error: unknown, props: Partial<Parameters<typeof ReadError>[0]> = {}) {
  const onRetry = vi.fn();
  render(
    <SignInProvider>
      <main>
        <ReadError
          error={error}
          subject="activity"
          org="acme"
          retrying={false}
          onRetry={onRetry}
          {...props}
        />
      </main>
    </SignInProvider>
  );
  return onRetry;
}

describe('ReadError', () => {
  it.each([
    ['a 401', new ApiError({ message: 'raw', status: 401 }), 'Your session ended. Sign in again.'],
    [
      'a reauthentication code',
      new ApiError({ message: 'raw', code: 'github_reauthentication_required', status: 403 }),
      'Your GitHub authorization expired. Sign in with GitHub again.',
    ],
  ])('offers only a sign-in dialog for %s', async (_name, error, message) => {
    renderError(error);
    expect(screen.getByRole('alert')).toHaveTextContent(message);
    expect(screen.queryByRole('link', { name: 'Refresh GitHub access' })).not.toBeInTheDocument();
    expect(screen.getAllByRole('button')).toHaveLength(1);
    await userEvent.setup().click(screen.getByRole('button', { name: 'Sign in again' }));
    expect(
      within(await screen.findByRole('dialog')).getByRole('link', { name: 'Sign in with GitHub' })
    ).toHaveAttribute('href', expect.stringMatching(/^\/api\/v1\/auth\/login\?return_to=/));
  });

  it.each([403, 404])('offers access recovery for a %i', status => {
    renderError(new ApiError({ message: 'raw', status }));
    expect(screen.getByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.getByRole('link', { name: 'Refresh GitHub access' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login'
    );
    expect(screen.queryByRole('link', { name: 'Sign in again' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('shows the supplied rate-limit copy and no recovery links', () => {
    renderError(new ApiError({ message: 'upstream detail', status: 429 }), {
      rateLimited: 'Wait a minute.',
    });
    expect(screen.getByRole('alert')).toHaveTextContent('Wait a minute.');
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
  });

  it('never renders upstream or thrown text', () => {
    for (const error of [
      new ApiError({ message: 'boom upstream', code: 'ERR_BAD_RESPONSE', status: 503 }),
      new ApiError({ message: 'boom upstream', status: 400 }),
      new Error('boom'),
    ]) {
      const { unmount } = render(
        <ReadError error={error} subject="things" org="acme" retrying={false} onRetry={vi.fn()} />
      );
      expect(screen.getByRole('alert').textContent).toMatch(/^Could not load things\./);
      expect(document.body).not.toHaveTextContent('boom');
      unmount();
    }
  });

  it('retries once when enabled and disables the retry while retrying', async () => {
    const onRetry = renderError(new Error('x'), { retryLabel: 'Check progress' });
    await userEvent.setup().click(screen.getByRole('button', { name: 'Check progress' }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it('keeps the retry button mounted but disabled while retrying', async () => {
    const onRetry = renderError(new Error('x'), { retrying: true });
    const retry = screen.getByRole('button', { name: 'Trying again…' });
    expect(retry).toBeDisabled();
    await userEvent.setup().click(retry);
    expect(onRetry).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toBeInTheDocument();
  });

  it('has no accessibility violations in the denied state', async () => {
    renderError(new ApiError({ message: 'raw', status: 403 }));
    const results = await axe.run(screen.getByRole('main'), {
      rules: { 'color-contrast': { enabled: false } },
    });
    expect(results.violations).toEqual([]);
  });
});

describe('isReadDenied', () => {
  it('guards stale rows for 401, 403, and 404 only', () => {
    for (const status of [401, 403, 404]) {
      expect(isReadDenied(new ApiError({ message: 'x', status }))).toBe(true);
    }
    expect(isReadDenied(new ApiError({ message: 'x', status: 500 }))).toBe(false);
    expect(isReadDenied(new Error('x'))).toBe(false);
  });
});
