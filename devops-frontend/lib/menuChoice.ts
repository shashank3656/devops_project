import { useSyncExternalStore } from 'react';

export type MenuChoice = 'today' | 'work';

/** The menu people get before they choose one. It changes to 'work' once the grouping is agreed (SHA-77). */
export const DEFAULT_MENU: MenuChoice = 'today';

const KEY = 'opstrellis-menu';
const CHANGED = 'opstrellis-menu-changed';

function read(): MenuChoice {
  try {
    const saved = localStorage.getItem(KEY);
    return saved === 'work' || saved === 'today' ? saved : DEFAULT_MENU;
  } catch {
    return DEFAULT_MENU;
  }
}

export function chooseMenu(choice: MenuChoice) {
  try {
    localStorage.setItem(KEY, choice);
  } catch {
    // The choice could not be kept, so the menu stays as it is.
  }
  window.dispatchEvent(new Event(CHANGED));
}

function subscribe(update: () => void) {
  window.addEventListener(CHANGED, update);
  window.addEventListener('storage', update);
  return () => {
    window.removeEventListener(CHANGED, update);
    window.removeEventListener('storage', update);
  };
}

/** The menu this person chose on this browser. The server always draws the default. */
export function useMenuChoice(): MenuChoice {
  return useSyncExternalStore(subscribe, read, () => DEFAULT_MENU);
}
