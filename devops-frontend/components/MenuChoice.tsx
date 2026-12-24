import { Card, Field } from '@infragate/ui';
import { chooseMenu, useMenuChoice } from '../lib/menuChoice';

/** Lets each person try the regrouped menu and go back (SHA-77). */
export default function MenuChoice() {
  const choice = useMenuChoice();
  return (
    <Card aria-labelledby="profile-menu">
      <h2 className="portal-surface__title" id="profile-menu">Menu</h2>
      <Field look="check" label="Use the menu grouped by work">
        <input type="checkbox" checked={choice === 'work'} onChange={(event) => chooseMenu(event.target.checked ? 'work' : 'today')} />
      </Field>
      <p className="access-hint">About 18 entries, with related pages as tabs at the top of the page. Page addresses and access stay the same. Turn this off to go back. This choice applies to this browser.</p>
    </Card>
  );
}
