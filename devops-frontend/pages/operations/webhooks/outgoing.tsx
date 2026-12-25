import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { type FormEvent, useEffect, useState } from 'react';
import { CheckList, EmptyState, PageHeader } from '@infragate/ui';
import DevOpsLayout from '../../../components/DevOpsLayout';
import { useApiUrl } from '../../../context/ApiUrlContext';

const TOKEN_KEY = 'devops_token';
const USER_KEY = 'devops_user';

type Webhook = { id: number; url: string; events: string; enabled: boolean; has_secret: boolean };
type EventChoice = { id: string; label: string; hint: string };
type Form = { id: number; url: string; secret: string; events: string[] };

const splitEvents = (events: string) => events.split(',').map((event) => event.trim()).filter(Boolean);

export default function OutgoingWebhooksPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const [webhooks, setWebhooks] = useState<Webhook[]>([]);
  const [choices, setChoices] = useState<EventChoice[]>([]);
  const [loading, setLoading] = useState(true);
  const [form, setForm] = useState<Form | null>(null);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  async function call(path = '', method = 'GET', body?: unknown): Promise<Record<string, unknown> | null> {
    const token = localStorage.getItem(TOKEN_KEY);
    const response = token
      ? await fetch(`${apiUrl}/api/devops/outbound-webhooks${path}`, {
          method,
          headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
          body: body ? JSON.stringify(body) : undefined,
        })
      : null;
    if (!response || response.status === 401) {
      localStorage.removeItem(TOKEN_KEY);
      localStorage.removeItem(USER_KEY);
      void router.replace('/login');
      return null;
    }
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(typeof data.error === 'string' ? data.error : 'That did not work. Try again.');
    return data;
  }

  async function load() {
    const data = await call();
    if (!data) return;
    setWebhooks(Array.isArray(data.webhooks) ? data.webhooks : []);
    setChoices(Array.isArray(data.events) ? data.events : []);
  }

  async function run(name: string, work: () => Promise<void>) {
    setBusy(name);
    setError('');
    setNotice('');
    try {
      await work();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'That did not work. Try again.');
    } finally {
      setBusy('');
    }
  }

  useEffect(() => {
    void run('load', load).finally(() => setLoading(false));
  }, [apiUrl]);

  function save(event: FormEvent) {
    event.preventDefault();
    if (!form) return;
    void run('save', async () => {
      const body = { url: form.url.trim(), secret: form.secret.trim(), events: form.events.join(',') };
      if (!(await call(form.id ? `/${form.id}` : '', form.id ? 'PATCH' : 'POST', body))) return;
      setForm(null);
      setNotice('Webhook saved. Send a test to check that it arrives.');
      await load();
    });
  }

  const sendTest = (webhook: Webhook) => run(`test ${webhook.id}`, async () => {
    const data = await call(`/${webhook.id}/test`, 'POST');
    if (!data) return;
    if (data.delivered) setNotice(String(data.message));
    else setError(String(data.message));
  });

  const turn = (webhook: Webhook) => run(`turn ${webhook.id}`, async () => {
    if (await call(`/${webhook.id}`, 'PATCH', { enabled: !webhook.enabled })) await load();
  });

  const remove = (webhook: Webhook) => {
    if (!window.confirm('Remove this webhook? The other tool gets no more messages from OpsTrellis.')) return;
    void run(`remove ${webhook.id}`, async () => {
      if (await call(`/${webhook.id}`, 'DELETE')) await load();
    });
  };

  const add = () => setForm({ id: 0, url: '', secret: '', events: ['approved', 'rejected', 'pr_created', 'assigned'] });
  const label = (id: string) => choices.find((choice) => choice.id === id)?.label || id;
  const failed = Boolean(error) && webhooks.length === 0;

  return (
    <DevOpsLayout>
      <Head><title>Outgoing webhooks - OpsTrellis</title></Head>
      <div className="portal-page">
        <PageHeader
          eyebrow="Operations"
          title="Outgoing webhooks"
          subtitle="OpsTrellis sends a message to your tool when something happens here."
          actions={(
            <>
              <Link href="/operations/webhooks" className="btn btn-secondary">Incoming webhooks</Link>
              {!form && webhooks.length ? <button type="button" className="btn btn-primary" onClick={add}>Add webhook</button> : null}
            </>
          )}
        />
        {error ? <div className="alert alert-error" role="alert">{error}</div> : null}
        {notice ? <div className="alert alert-success" role="status">{notice}</div> : null}

        {form ? (
          <form className="portal-surface portal-form-grid" onSubmit={save}>
            <label className="label">
              Address
              <input className="input" type="url" required value={form.url} placeholder="https://tool.example.com/hooks/opstrellis" onChange={(event) => setForm({ ...form, url: event.target.value })} />
            </label>
            <label className="label">
              Secret (optional)
              <input
                className="input"
                type="password"
                autoComplete="new-password"
                value={form.secret}
                placeholder={form.id ? 'Leave empty to keep the saved one' : 'Used to sign each message'}
                onChange={(event) => setForm({ ...form, secret: event.target.value })}
              />
              <span className="chg-detail__hint">Your tool can check the X-Webhook-Signature header with it. It is never shown again.</span>
            </label>
            <CheckList
              label="Events"
              hint="Tick what this tool needs."
              choices={choices.map((choice) => ({ value: choice.id, label: choice.label, hint: choice.hint }))}
              value={form.events}
              onChange={(events) => setForm({ ...form, events })}
            />
            <div style={{ gridColumn: '1 / -1', display: 'flex', gap: 8 }}>
              <button type="submit" className="btn btn-primary" disabled={busy === 'save' || form.events.length === 0}>{busy === 'save' ? 'Saving...' : 'Save webhook'}</button>
              <button type="button" className="btn btn-secondary" onClick={() => setForm(null)}>Cancel</button>
            </div>
          </form>
        ) : null}

        {form && webhooks.length === 0 ? null : (
          <section className="portal-surface portal-surface--table">
            {loading ? <div className="empty-state">Loading webhooks...</div> : failed ? (
              <EmptyState title="Webhooks could not be loaded" body="Try again in a moment." action={<button type="button" className="btn btn-secondary" onClick={() => void run('load', load)}>Try again</button>} />
            ) : webhooks.length === 0 ? (
              <EmptyState title="No outgoing webhooks yet" body="Add one to tell another tool about approvals, changes or incidents." action={<button type="button" className="btn btn-primary" onClick={add}>Add webhook</button>} />
            ) : (
              <div style={{ overflowX: 'auto' }}>
                <table className="templates-table">
                  <thead><tr><th>Address</th><th>Events</th><th>Signed</th><th>Status</th><th><span className="ig-sr-only">Actions</span></th></tr></thead>
                  <tbody>
                    {webhooks.map((webhook) => (
                      <tr key={webhook.id}>
                        <td><code style={{ overflowWrap: 'anywhere' }}>{webhook.url}</code></td>
                        <td>{splitEvents(webhook.events).map(label).join(', ')}</td>
                        <td>{webhook.has_secret ? 'Yes' : 'No'}</td>
                        <td>{webhook.enabled ? 'On' : 'Off'}</td>
                        <td>
                          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
                            <button type="button" className="btn btn-secondary btn-sm" disabled={Boolean(busy)} onClick={() => void sendTest(webhook)}>{busy === `test ${webhook.id}` ? 'Sending...' : 'Send a test'}</button>
                            <button type="button" className="btn btn-secondary btn-sm" disabled={Boolean(busy)} onClick={() => setForm({ id: webhook.id, url: webhook.url, secret: '', events: splitEvents(webhook.events) })}>Edit</button>
                            <button type="button" className="btn btn-secondary btn-sm" disabled={Boolean(busy)} onClick={() => void turn(webhook)}>{webhook.enabled ? 'Turn off' : 'Turn on'}</button>
                            <button type="button" className="btn btn-secondary btn-sm" disabled={Boolean(busy)} onClick={() => remove(webhook)}>Remove</button>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        )}
      </div>
    </DevOpsLayout>
  );
}
