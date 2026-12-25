import Head from 'next/head';
import { useState } from 'react';
import { Button, ButtonLink, Card, Dialog, EvidenceCard, Field, FilterBar, MoreDetails, NothingFound, PageHead, Status, TabLinks, Tabs, useNewLook, type FilterField } from '@infragate/ui';
import DevOpsLayout from '../components/DevOpsLayout';

const TABS = [
  { id: 'first', label: 'First' },
  { id: 'second', label: 'Second' },
  { id: 'off', label: 'Not available', disabled: true },
];

/** Every shared part in every state (SHA-78). For people who build pages: it is not in the menu and holds no records. */
export default function UiPartsPage() {
  const [tab, setTab] = useState('first');
  const [dialog, setDialog] = useState(false);
  const newLook = useNewLook();
  const [words, setWords] = useState('');
  const [state, setState] = useState('open');
  const [team, setTeam] = useState('');
  const fields: FilterField[] = [
    { key: 'state', label: 'State', value: state, onChange: setState, multiple: true, options: [{ value: 'open', label: 'Open', count: 4 }, { value: 'closed', label: 'Closed', count: 9 }] },
    { key: 'team', label: 'Team', value: team, onChange: setTeam, options: [{ value: 'payments', label: 'Payments', count: 3 }] },
  ];
  const clear = () => { setWords(''); setState(''); setTeam(''); };
  return (
    <DevOpsLayout>
      <Head>
        <title>Shared parts - OpsTrellis</title>
      </Head>
      <div className="portal-page">
        <PageHead eyebrow="For builders" title="Shared parts" subtitle="New and rebuilt pages use only these. The samples are made up." actions={<ButtonLink href="/dashboard">Back to overview</ButtonLink>} />

        <Card aria-labelledby="parts-buttons">
          <h2 className="portal-surface__title" id="parts-buttons">Button</h2>
          <div className="portal-form-actions">
            <Button look="primary">Primary</Button>
            <Button>Secondary</Button>
            <Button look="ghost">Ghost</Button>
            <Button look="danger">Danger</Button>
            <Button small>Small</Button>
            <Button disabled>Disabled</Button>
            <Button look="primary" busy>Saving…</Button>
          </div>
        </Card>

        <Card aria-labelledby="parts-status">
          <h2 className="portal-surface__title" id="parts-status">Status</h2>
          <div className="portal-form-actions">
            <Status level="critical">Critical</Status>
            <Status level="warning">Due soon</Status>
            <Status level="healthy">Healthy</Status>
            <Status level="info">In review</Status>
            <Status level="unknown">Unknown</Status>
          </div>
        </Card>

        {newLook ? (
          <Card aria-labelledby="parts-filters">
            <h2 className="portal-surface__title" id="parts-filters">Filter bar</h2>
            <FilterBar noun="sample" count={0} search={{ value: words, onChange: setWords, placeholder: 'Search samples' }} fields={fields} onClear={clear} old={null} />
            <NothingFound nouns="samples" search={{ value: words, onChange: setWords }} fields={fields} onClear={clear} />
          </Card>
        ) : null}

        <Card aria-labelledby="parts-fields">
          <h2 className="portal-surface__title" id="parts-fields">Field</h2>
          <div className="portal-form-grid">
            <Field label="Name" required hint="Use the name people know.">
              <input className="input" required />
            </Field>
            <Field label="Region" error="Choose a region from the list.">
              <select className="input" aria-invalid="true">
                <option>Choose a region</option>
              </select>
            </Field>
            <Field label="Owner">
              <input className="input" value="Set by policy" disabled readOnly />
            </Field>
            <Field look="check" label="Tell the team">
              <input type="checkbox" />
            </Field>
          </div>
          <MoreDetails note="Region, cost centre">
            <Field label="Cost centre">
              <input className="input" />
            </Field>
          </MoreDetails>
        </Card>

        <Card aria-labelledby="parts-tabs">
          <h2 className="portal-surface__title" id="parts-tabs">Tabs</h2>
          <Tabs items={TABS} current={tab} onSelect={setTab} label="Example tabs" />
          <p>The {tab} part is open.</p>
          <TabLinks items={[{ href: '/ui-parts', label: 'This page' }, { href: '/dashboard', label: 'Overview' }]} current="/ui-parts" label="Example pages" />
        </Card>

        <Card aria-label="Loading card" loading />
        <Card aria-label="Failed card" error="The records could not be read. Try again." />

        <Card aria-labelledby="parts-evidence">
          <h2 className="portal-surface__title" id="parts-evidence">Evidence card</h2>
          <div className="approval-evidence__cards">
            <EvidenceCard title="Plan" state="Passed" tone="ok" summary="Adds 2 resources." details={['1 queue', '1 alarm']} />
            <EvidenceCard title="Cost" state="Missing" tone="medium" summary="No estimate was made." />
            <EvidenceCard title="Policy" loading />
            <EvidenceCard title="Tests" error="The result could not be read." />
          </div>
        </Card>

        <Card aria-labelledby="parts-dialog">
          <h2 className="portal-surface__title" id="parts-dialog">Dialog</h2>
          <Button onClick={() => setDialog(true)}>Open the dialog</Button>
        </Card>
        {dialog ? (
          <Dialog
            title="Remove this sample?"
            describedBy="parts-dialog-text"
            onClose={() => setDialog(false)}
            error="An error is shown here, next to the buttons."
            actions={
              <>
                <Button onClick={() => setDialog(false)}>Cancel</Button>
                <Button look="danger" onClick={() => setDialog(false)}>Remove</Button>
              </>
            }
          >
            <p id="parts-dialog-text" className="ig-confirm__message">Nothing is removed. This is only an example.</p>
          </Dialog>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
