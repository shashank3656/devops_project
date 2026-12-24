import { useSyncExternalStore } from 'react';

function subscribe(changed: () => void) {
  const watcher = new MutationObserver(changed);
  watcher.observe(document.documentElement, { attributeFilter: ['data-look'] });
  return () => watcher.disconnect();
}

/** True while the page shows the new look. The first render on the server says false. */
export function useNewLook(): boolean {
  return useSyncExternalStore(subscribe, () => document.documentElement.dataset.look === 'new', () => false);
}
