import { savedChoice } from './savedChoice';

export type LookChoice = 'today' | 'new';

/** The look people get before they choose one. It must match public/theme-boot.js and the server's answer in shared-ui/useNewLook.ts (SHA-97). */
export const DEFAULT_LOOK: LookChoice = 'new';

const look = savedChoice<LookChoice>('opstrellis-look', ['today', 'new'], DEFAULT_LOOK);

export const { choose: chooseLook, useChoice: useLookChoice } = look;

/** Puts the chosen look on the page and keeps it in step, also with other tabs. public/theme-boot.js does the same before the first paint. */
export function followLook() {
  const apply = () => {
    if (look.read() === 'new') document.documentElement.setAttribute('data-look', 'new');
    else document.documentElement.removeAttribute('data-look');
  };
  apply();
  return look.subscribe(apply);
}
