import { useSyncExternalStore } from 'react';
import { focusManager } from '@tanstack/react-query';

function subscribe(notify: () => void) {
  document.addEventListener('visibilitychange', notify);
  const unsubscribe = focusManager.subscribe(notify);
  return () => {
    document.removeEventListener('visibilitychange', notify);
    unsubscribe();
  };
}

// Background tabs must not poll or hold streams open.
export function usePageVisible() {
  return useSyncExternalStore(
    subscribe,
    () => document.visibilityState !== 'hidden' && focusManager.isFocused(),
    () => false
  );
}
