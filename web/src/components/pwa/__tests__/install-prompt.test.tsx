import { act, render } from '@testing-library/react';
import { toast, type Action } from 'sonner';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { InstallPrompt } from '../install-prompt';
import { ServiceWorkerProvider } from '../service-worker-provider';

vi.mock('sonner', () => ({ toast: Object.assign(vi.fn(), { dismiss: vi.fn() }) }));

const DISMISSED_KEY = 'gitorgasm:install-dismissed-at';
const show = vi.mocked(toast);

function renderPrompt() {
  return render(
    <ServiceWorkerProvider>
      <InstallPrompt />
    </ServiceWorkerProvider>
  );
}

function fireInstallEvent() {
  const prompt = vi.fn(async () => {});
  const event = Object.assign(new Event('beforeinstallprompt', { cancelable: true }), {
    prompt,
    userChoice: Promise.resolve({ outcome: 'accepted' as const }),
  });
  act(() => {
    window.dispatchEvent(event);
  });
  return prompt;
}

function shown(id: string) {
  return show.mock.calls.filter(([, options]) => options?.id === id).map(([, options]) => options!);
}

afterEach(() => {
  localStorage.clear();
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

describe('InstallPrompt', () => {
  it('offers to install when the browser allows it and opens the native dialog', async () => {
    renderPrompt();
    expect(shown('install-app')).toHaveLength(0);

    const prompt = fireInstallEvent();
    const [options] = shown('install-app');
    expect(options).toBeDefined();

    await act(async () => (options!.action as Action).onClick({} as never));
    expect(prompt).toHaveBeenCalledOnce();
    // The event is spent after one prompt, so the pop-up goes away.
    expect(toast.dismiss).toHaveBeenCalledWith('install-app');
  });

  it('stays quiet for two weeks after "Not now"', () => {
    const { unmount } = renderPrompt();
    fireInstallEvent();
    (shown('install-app')[0]!.cancel as Action).onClick({} as never);
    expect(Number(localStorage.getItem(DISMISSED_KEY))).toBeGreaterThan(0);
    unmount();
    show.mockClear();

    renderPrompt();
    fireInstallEvent();
    expect(shown('install-app')).toHaveLength(0);
  });

  it('returns once the quiet period has passed', () => {
    localStorage.setItem(DISMISSED_KEY, String(Date.now() - 15 * 24 * 60 * 60 * 1000));
    renderPrompt();
    fireInstallEvent();
    expect(shown('install-app')).toHaveLength(1);
  });

  it('tells iPhone Safari users how to add it to the home screen', () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(
      'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1'
    );
    renderPrompt();
    const [options] = shown('install-app-manual');
    expect(options?.description).toBe('Tap Share, then Add to Home Screen.');
    expect(options?.action).toBeUndefined();
  });

  it('says nothing on a desktop browser that cannot install', () => {
    renderPrompt();
    expect(show).not.toHaveBeenCalled();
  });
});
