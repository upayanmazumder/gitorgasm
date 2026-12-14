// Chrome can fire beforeinstallprompt before React hydrates and attaches its listener.
// This inline <head> script keeps the event until ServiceWorkerProvider mounts and reads it.
export const EARLY_INSTALL_PROMPT_KEY = '__gitorgasmInstallPrompt';

export const EARLY_INSTALL_CAPTURE = `addEventListener('beforeinstallprompt',function(e){e.preventDefault();window.${EARLY_INSTALL_PROMPT_KEY}=e})`;
