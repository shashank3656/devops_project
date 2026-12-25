import { savedChoice } from './savedChoice';

export type MenuChoice = 'today' | 'work';

/** The menu people get before they choose one. A choice already made in this browser stays (SHA-77). */
export const DEFAULT_MENU: MenuChoice = 'work';

export const { choose: chooseMenu, useChoice: useMenuChoice } = savedChoice<MenuChoice>('opstrellis-menu', ['today', 'work'], DEFAULT_MENU);
