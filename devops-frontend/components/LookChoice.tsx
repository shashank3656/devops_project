import { Card, Field } from '@infragate/ui';
import { chooseLook, useLookChoice } from '../lib/lookChoice';

/** Lets each person try the new look and go back (SHA-88). */
export default function LookChoice() {
  const choice = useLookChoice();
  return (
    <Card aria-labelledby="profile-look">
      <h2 className="portal-surface__title" id="profile-look">Look</h2>
      <Field look="check" label="Use the new look">
        <input type="checkbox" checked={choice === 'new'} onChange={(event) => chooseLook(event.target.checked ? 'new' : 'today')} />
      </Field>
      <p className="access-hint">New colours, fonts and spacing. Some pages still show parts of the old look. Turn this off to go back. This choice applies to this browser.</p>
    </Card>
  );
}
