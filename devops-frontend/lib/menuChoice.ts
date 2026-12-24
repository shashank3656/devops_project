import { savedChoice } from './savedChoice';

export type MenuChoice = 'today' | 'work';

/** The menu people get before they choose one. It changes to 'work' once the grouping is agreed (SHA-77). */
export const DEFAULT_MENU: MenuChoice = 'today';

export const { choose: chooseMenu, useChoice: useMenuChoice } = savedChoice<MenuChoice>('opstrellis-menu', ['today', 'work'], DEFAULT_MENU);
