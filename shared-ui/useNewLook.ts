import { useSyncExternalStore } from 'react';

function subscribe(changed: () => void) {
  const watcher = new MutationObserver(changed);
  watcher.observe(document.documentElement, { attributeFilter: ['data-look'] });
  return () => watcher.disconnect();
}

/** True while the page shows the new look. The server draws the look people get by default (lib/lookChoice.ts). */
export function useNewLook(): boolean {
  return useSyncExternalStore(subscribe, () => document.documentElement.dataset.look === 'new', () => true);
}
