import Head from 'next/head';
import { useCallback, useEffect, useState } from 'react';
import { Button, ButtonLink, Card, DataTable, EmptyState, Field, LoadState, MoreDetails, PageHead, Status, type DataTableColumn, type LoadFailure } from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import { When } from '../../components/appCheck';
import { useApiUrl } from '../../context/ApiUrlContext';
import { answerError } from '../../lib/appCheck';
import { amountText, isOpenSaving, isReading, nextStep, riskLevel, savingState, type CutAccount, type CutCost, type Saving, type SavingAction } from '../../lib/cutCost';
import { vulnRequest } from '../../lib/securityVuln';

const FAILED = { status: 0, body: {} as Record<string, unknown> };

export default function CutCostPage() {
  const apiUrl = useApiUrl();
  const [data, setData] = useState<CutCost | null>(null);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [openID, setOpenID] = useState(0);
  const [show, setShow] = useState('open');
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [question, setQuestion] = useState('');
  const [answer, setAnswer] = useState<{ answer: string; note: string } | null>(null);

  const load = useCallback(async () => {
    const got = await vulnRequest(apiUrl, '/api/cost/cut').catch(() => FAILED);
    if (got.status !== 200) {
      setFailure({ label: 'your cloud cost', status: got.status || undefined, message: answerError(got.body, 'request failed') });
      return;
    }
    setFailure(null);
    setData(got.body as unknown as CutCost);
  }, [apiUrl]);

  const reading = data?.accounts.some(isReading) || false;
  useEffect(() => {
    void load();
    if (!reading) return undefined;
    const timer = setInterval(() => void load(), 10000);
    return () => clearInterval(timer);
  }, [load, reading]);

  const send = async (name: string, path: string, body: unknown) => {
    setBusy(name);
    setError('');
    const got = await vulnRequest(apiUrl, path, 'POST', body).catch(() => FAILED);
    setBusy('');
    if (got.status !== 200) {
      setError(answerError(got.body, 'That did not work. Try again.'));
      return null;
    }
    return got.body;
  };
  const read = async (accounts: CutAccount[]) => {
    for (const account of accounts) {
      const known = account.state !== 'never';
      if (!(await send('read', '/api/cost/cut/read', { account_id: account.id, daily: known ? account.daily : true, weekly_message: known ? account.weekly_message : true, now: true }))) break;
    }
    await load();
  };
  const step = async (saving: Saving, action: SavingAction, note = '') => {
    if (await send(action, `/api/cost/cut/savings/${saving.id}`, { action, note })) await load();
  };

  const readable = data?.accounts.filter((account) => account.can_read) || [];
  const bill = data?.bill;
  const currency = bill?.currency || 'USD';
  const rows = (data?.savings || []).filter((saving) => show === 'all' || (show === 'open') === isOpenSaving(saving));
  const open = data?.savings.find((saving) => saving.id === openID);

  const columns: DataTableColumn<Saving>[] = [
    { id: 'title', header: 'Saving', cell: (row) => <div className="app-check__cell"><button type="button" className="btn-link" aria-expanded={openID === row.id} onClick={() => setOpenID(openID === row.id ? 0 : row.id)}>{row.title}</button><small>{row.name || row.resource}{row.region ? `, ${row.region}` : ''}</small></div> },
    { id: 'month', header: 'Less each month', cell: (row) => amountText(row.proven_monthly ?? row.monthly, row.currency) },
    { id: 'risk', header: 'Risk', cell: (row) => <Status level={riskLevel(row.risk)}>{row.risk === 'high' ? 'High' : row.risk === 'medium' ? 'Medium' : 'Low'}</Status> },
    { id: 'owner', header: 'Owner', cell: (row) => row.owner || 'No owner' },
    { id: 'state', header: 'State', cell: (row) => { const state = savingState(row.state); return <Status level={state.level}>{state.text}</Status>; } },
  ];

  return (
    <DevOpsLayout>
      <Head><title>Cut my cloud cost - OpsTrellis</title></Head>
      <div className="portal-page app-check">
        <PageHead
          eyebrow="Cost"
          title="Cut my cloud cost"
          subtitle="See what you can save, make the change, and check it on the next bill."
          actions={readable.length ? <Button look="primary" busy={busy === 'read' || reading} disabled={busy !== '' || reading} onClick={() => void read(readable)}>{reading ? 'Reading the account…' : 'Read the bill now'}</Button> : null}
        />
        <LoadState failure={failure} onRetry={() => void load()} />
        {!data && !failure ? <Card aria-label="Cloud cost" loading /> : null}
        {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
        {data && !data.accounts.length ? <EmptyState title="No cloud account yet" body="Connect an account with access that can only read." action={<ButtonLink look="primary" href="/cloud-accounts/new">Connect an account</ButtonLink>} /> : null}
        {data?.accounts.length ? (
          <>
            <section className="portal-surface" aria-labelledby="bill">
              <h2 className="portal-surface__title" id="bill">Your bill</h2>
              {data.other_currencies?.length ? <p className="alert alert-warning">Amounts in {data.other_currencies.join(', ')} are not in these numbers, because two currencies can't be added.</p> : null}
              {bill?.known ? (
                <>
                  <dl className="cut-cost__numbers">
                    <div><dt>Last 30 days</dt><dd>{amountText(bill.total, currency)}</dd></div>
                    <div><dt>This month, expected</dt><dd>{amountText(bill.forecast, currency)}</dd></div>
                    <div><dt>You could save each month</dt><dd>{data.possible_monthly ? amountText(data.possible_monthly, currency) : 'Unknown'}</dd></div>
                    <div><dt>Saved and proven</dt><dd>{amountText(data.proven_monthly, currency)}</dd></div>
                  </dl>
                  {bill.rises.map((rise) => <p className="alert alert-warning" key={rise.service}>{rise.service} cost {amountText(rise.amount, currency)} on {rise.day}. The usual amount is about {amountText(rise.usual, currency)} a day.</p>)}
                  <MoreDetails title="What costs the most" note={`${bill.from} to ${bill.to}`}>
                    <ul className="cut-cost__services">{bill.services.slice(0, 10).map((service) => <li key={service.name}><span>{service.name}</span><span>{amountText(service.amount, currency)}</span></li>)}</ul>
                  </MoreDetails>
                </>
              ) : <p>{reading ? 'The bill is being read. This takes a few minutes.' : 'No bill has been read yet, so all amounts are unknown.'}</p>}
            </section>
            {data.savings.length ? (
              <section className="portal-surface" aria-labelledby="savings">
                <div className="app-check__head">
                  <h2 className="portal-surface__title" id="savings">Savings, the biggest on top</h2>
                  <Field label="Show"><select className="input" value={show} onChange={(event) => setShow(event.target.value)}><option value="open">To do</option><option value="done">Done or not wanted</option><option value="all">All</option></select></Field>
                </div>
                {rows.length ? <DataTable label="Savings" columns={columns} rows={rows} rowKey={(row) => row.id} /> : <p>Nothing in this list.</p>}
              </section>
            ) : bill?.known && !reading ? <p className="portal-surface">The last read found no savings. It looks for known kinds of waste only.</p> : null}
            {open ? <SavingCard key={open.id} saving={open} busy={busy} canOperate={data.can_operate} onStep={step} /> : null}
            {bill?.known ? (
              <section className="portal-surface" aria-labelledby="ask">
                <h2 className="portal-surface__title" id="ask">Ask about your bill</h2>
                <form className="app-check__form" onSubmit={(event) => { event.preventDefault(); void send('ask', '/api/cost/cut/ask', { question }).then((got) => got && setAnswer(got as unknown as { answer: string; note: string })); }}>
                  <Field label="Your question"><input className="input" maxLength={500} required value={question} placeholder="Why did the bill go up this week?" onChange={(event) => setQuestion(event.target.value)} /></Field>
                  <div><Button type="submit" busy={busy === 'ask'} disabled={busy !== ''}>{busy === 'ask' ? 'Asking…' : 'Ask'}</Button></div>
                </form>
                {answer ? <div role="status"><p>{answer.answer}</p>{answer.note ? <p className="alert-hint">{answer.note}</p> : null}</div> : null}
              </section>
            ) : null}
            <section className="portal-surface" aria-labelledby="accounts">
              <h2 className="portal-surface__title" id="accounts">Accounts</h2>
              <ul className="ai-areas">{data.accounts.map((account) => <AccountRow key={account.id} account={account} busy={busy !== ''} onSave={async (daily, weekly) => { if (await send('save', '/api/cost/cut/read', { account_id: account.id, daily, weekly_message: weekly, now: false })) await load(); }} />)}</ul>
              <p className="alert-hint">OpsTrellis only reads your account. It looks for savings in AWS only. AWS asks 0.01 USD for each page of the bill, which is a few cents a day.</p>
            </section>
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}

function AccountRow({ account, busy, onSave }: { account: CutAccount; busy: boolean; onSave: (daily: boolean, weekly: boolean) => Promise<void> }) {
  const state = isReading(account) ? 'Reading now' : account.state === 'failed' ? 'The last read failed' : account.read_at ? 'Read' : 'Not read yet';
  return (
    <li>
      <div>
        <h3>{account.name}</h3>
        <p><Status level={account.state === 'failed' ? 'critical' : account.missed?.length ? 'warning' : account.read_at ? 'healthy' : 'unknown'}>{state}</Status> {account.read_at ? <When value={account.read_at} /> : null}</p>
        {account.provider === 'gcp' ? <p>The bill of Google Cloud is read only when it is exported to BigQuery. Help says how.</p> : null}
        {account.problem ? <p>{account.problem}</p> : null}
        {account.missed?.length ? <MoreDetails title="Not everything could be read" note={`${account.missed.length}`}><ul>{account.missed.map((item) => <li key={item}>{item}</li>)}</ul></MoreDetails> : null}
      </div>
      {account.can_read ? (
        <div className="ai-areas__form">
          <label><input type="checkbox" checked={account.daily} disabled={busy} onChange={(event) => void onSave(event.target.checked, account.weekly_message)} /> Read every day</label>
          <label><input type="checkbox" checked={account.weekly_message} disabled={busy} onChange={(event) => void onSave(account.daily, event.target.checked)} /> Weekly message to managers</label>
        </div>
      ) : null}
    </li>
  );
}

function SavingCard({ saving, busy, canOperate, onStep }: { saving: Saving; busy: string; canOperate: boolean; onStep: (saving: Saving, action: SavingAction, note?: string) => Promise<void> }) {
  const [reason, setReason] = useState('');
  const next = nextStep(saving);
  return (
    <section className="portal-surface" aria-labelledby="one-saving">
      <h2 className="portal-surface__title" id="one-saving">{saving.title}</h2>
      <p>{saving.why}</p>
      <dl className="cut-cost__numbers">
        <div><dt>Less each month</dt><dd>{amountText(saving.monthly, saving.currency)}</dd></div>
        <div><dt>Resource</dt><dd><code>{saving.resource}</code></dd></div>
        <div><dt>Account</dt><dd>{saving.account}</dd></div>
      </dl>
      <p className="alert-hint">{saving.counted}</p>
      <h3>What to do</h3>
      <p>{saving.steps}</p>
      {saving.code ? <pre className="app-check__code" tabIndex={0} aria-label="Commands or code for this change">{saving.code}</pre> : null}
      <h3>How to go back</h3>
      <p>{saving.undo}</p>
      {saving.planned_by ? <p>Asked by {saving.planned_by}{saving.approved_by ? `, approved by ${saving.approved_by}` : ''}.</p> : null}
      {saving.changed_at ? <p>Changed <When value={saving.changed_at} />. {saving.proof || 'The bill needs seven full days after the change.'}{saving.proven_monthly !== null ? ` Saved: ${amountText(saving.proven_monthly, saving.currency)} a month.` : ''}</p> : null}
      {saving.note ? <p>Note: {saving.note}</p> : null}
      {canOperate ? (
        <>
          {next?.blocked ? <p className="alert-hint">{next.blocked}</p> : null}
          <div className="app-check__line">
            {next ? <Button busy={busy === next.action} disabled={busy !== '' || Boolean(next.blocked)} onClick={() => void onStep(saving, next.action)}>{next.label}</Button> : null}
            {['changed', 'proven', 'not proven'].includes(saving.state) ? <Button disabled={busy !== ''} onClick={() => void onStep(saving, 'undo')}>I took the change back</Button> : null}
            {['planned', 'approved', 'dismissed'].includes(saving.state) ? <Button disabled={busy !== ''} onClick={() => void onStep(saving, 'reopen')}>Back to new</Button> : null}
          </div>
          {['found', 'planned', 'approved', 'not proven'].includes(saving.state) ? (
            <MoreDetails title="We don't want this saving" note="Say why">
              <form className="app-check__form" onSubmit={(event) => { event.preventDefault(); void onStep(saving, 'dismiss', reason); }}>
                <Field label="Reason" required><input className="input" required value={reason} onChange={(event) => setReason(event.target.value)} /></Field>
                <div><Button type="submit" disabled={busy !== ''}>Remove from the list</Button></div>
              </form>
            </MoreDetails>
          ) : null}
        </>
      ) : <p className="alert-hint">You can look, but not change. Ask for cost access to this project.</p>}
    </section>
  );
}
