import { useSyncExternalStore } from 'react';

const subscribe = () => () => {};

/**
 * False on the server and during the browser's first render of a server page, true afterwards.
 * Anything shown from browser storage must wait for it, or React throws the server page away.
 */
export default function useHydrated(): boolean {
  return useSyncExternalStore(subscribe, () => true, () => false);
}
