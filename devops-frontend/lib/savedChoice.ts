import { useSyncExternalStore } from 'react';

/** A choice kept in this browser, such as the menu or the look. Any other saved value counts as the default. */
export function savedChoice<T extends string>(key: string, options: readonly T[], standard: T) {
  const changed = `${key}-changed`;

  function read(): T {
    try {
      const saved = localStorage.getItem(key) as T;
      return options.includes(saved) ? saved : standard;
    } catch {
      return standard;
    }
  }

  function choose(choice: T) {
    try {
      localStorage.setItem(key, choice);
    } catch {
      // The choice could not be kept, so it stays as it was.
    }
    window.dispatchEvent(new Event(changed));
  }

  /** Runs `update` when the choice changes here or in another tab. */
  function subscribe(update: () => void) {
    window.addEventListener(changed, update);
    window.addEventListener('storage', update);
    return () => {
      window.removeEventListener(changed, update);
      window.removeEventListener('storage', update);
    };
  }

  /** The choice made in this browser. The server always draws the default. */
  const useChoice = () => useSyncExternalStore(subscribe, read, () => standard);

  return { read, choose, subscribe, useChoice };
}
