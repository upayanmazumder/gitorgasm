'use client';

import { useEffect } from 'react';
import { toast } from 'sonner';

import { usePwa } from './service-worker-provider';

const TOAST_ID = 'install-app';
const MANUAL_TOAST_ID = 'install-app-manual';
const DISMISSED_KEY = 'gitorgasm:install-dismissed-at';
const QUIET_MS = 14 * 24 * 60 * 60 * 1000;

function recentlyDismissed() {
  try {
    const at = Number(localStorage.getItem(DISMISSED_KEY));
    return at > 0 && Date.now() - at < QUIET_MS;
  } catch {
    // Storage is blocked: show the prompt rather than never.
    return false;
  }
}

function rememberDismissal() {
  try {
    localStorage.setItem(DISMISSED_KEY, String(Date.now()));
  } catch {
    // Storage is blocked: the prompt returns on the next visit.
  }
}

// iOS browsers fire no beforeinstallprompt. The only way to install is Share, then Add to Home Screen.
function needsManualInstall() {
  const nav = navigator as Navigator & { standalone?: boolean };
  const ios =
    /iPad|iPhone|iPod/.test(nav.userAgent) ||
    (nav.userAgent.includes('Macintosh') && nav.maxTouchPoints > 1);
  return ios && !nav.standalone && !window.matchMedia('(display-mode: standalone)').matches;
}

export function InstallPrompt() {
  const { installPrompt, promptInstall } = usePwa();

  useEffect(() => {
    if (!installPrompt) {
      toast.dismiss(TOAST_ID);
      return;
    }
    if (recentlyDismissed()) return;
    toast('Install Gitorgasm', {
      id: TOAST_ID,
      description:
        'Open it from your home screen or dock, with saved pages offline and push alerts.',
      duration: Infinity,
      action: { label: 'Install', onClick: () => void promptInstall() },
      cancel: { label: 'Not now', onClick: rememberDismissal },
      onDismiss: rememberDismissal,
    });
  }, [installPrompt, promptInstall]);

  useEffect(() => {
    if (!needsManualInstall() || recentlyDismissed()) return;
    toast('Install Gitorgasm', {
      id: MANUAL_TOAST_ID,
      description: 'Tap Share, then Add to Home Screen.',
      duration: Infinity,
      cancel: { label: 'Not now', onClick: rememberDismissal },
      onDismiss: rememberDismissal,
    });
  }, []);

  return null;
}
