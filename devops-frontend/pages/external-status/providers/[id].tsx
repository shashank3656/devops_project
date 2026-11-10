import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import DevOpsLayout from '../../../components/DevOpsLayout';
import { useApiUrl } from '../../../context/ApiUrlContext';
import {
  ExternalProvider,
  ExternalSubscription,
  ago,
  collectionHealthLabel,
  componentLabel,
  monitoredScopeLabel,
  regionLabel,
} from '../../../lib/externalStatus';

const TOKEN_KEY = 'devops_token';

export default function ExternalStatusProviderPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const raw = Array.isArray(router.query.id) ? router.query.id[0] : router.query.id;
  const id = Number.parseInt(raw || '', 10);
  const [provider, setProvider] = useState<ExternalProvider | null>(null);
  const [subscriptions, setSubscriptions] = useState<ExternalSubscription[]>([]);
  const [providerStatus, setProviderStatus] = useState('Unknown');
  const [collectionHealth, setCollectionHealth] = useState('Unknown');
  const [diagnostics, setDiagnostics] = useState<any>(null);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [refreshState, setRefreshState] = useState('');
  const [showDiagnostics, setShowDiagnostics] = useState(false);

  const load = useCallback(() => {
    if (!Number.isFinite(id) || id <= 0) return;
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setLoading(true);
    fetch(`${apiUrl}/api/devops/external-status/providers/${id}`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then(async (res) => {
        const body = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Provider could not be loaded');
        setProvider(body.provider || null);
        setSubscriptions(Array.isArray(body.subscriptions) ? body.subscriptions : []);
        setProviderStatus(typeof body.provider_status === 'string' ? body.provider_status : 'Unknown');
        setCollectionHealth(typeof body.collection_health === 'string' ? body.collection_health : collectionHealthLabel(body.provider?.collection_state));
        setDiagnostics(body.diagnostics || null);
        const needsDiagnose = ['failed', 'stale', 'not_connected'].includes(body.provider?.collection_state || '');
        setShowDiagnostics(needsDiagnose);
      })
      .catch((err) => setError(err instanceof Error ? err.message : 'Provider could not be loaded'))
      .finally(() => setLoading(false));
  }, [apiUrl, id]);

  useEffect(() => { load(); }, [load]);

  const refresh = async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setRefreshState('Queued');
    try {
      setRefreshState('Checking');
      const response = await fetch(`${apiUrl}/api/devops/external-status/refresh`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider_id: id }),
      });
      const body = await response.json().catch(() => ({}));
      setRefreshState(body.error ? 'Failed' : 'Updated');
      load();
      setShowDiagnostics(true);
    } catch {
      setRefreshState('Failed');
    }
  };

  const needsAttention = ['failed', 'stale', 'not_connected'].includes(provider?.collection_state || '');

  return (
    <DevOpsLayout>
      <Head><title>{provider ? provider.display_name : 'Provider'} - External Status</title></Head>
      <div className="portal-page ext-status">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">External Status · Providers</span>
            <h1 className="portal-page__title">{provider ? provider.display_name : 'Provider settings'}</h1>
            <p className="portal-page__subtitle">Provider status and collection health stay separate.</p>
          </div>
          <div className="portal-page__actions">
            <button type="button" className="btn btn-secondary" onClick={() => void refresh()} disabled={refreshState === 'Checking'}>
              {refreshState === 'Checking' ? 'Checking…' : 'Refresh'}
            </button>
            <Link className="btn btn-secondary" href="/external-status?tab=providers">Back to providers</Link>
          </div>
        </div>

        {error ? <div className="alert alert-error">{error}</div> : null}
        {loading ? <div className="empty-state">Loading provider…</div> : null}

        {!loading && provider ? (
          <>
            <section className="ext-impact-split">
              <div className="ext-impact-panel">
                <span className="ext-impact-panel__label">Provider status</span>
                <strong>{providerStatus}</strong>
              </div>
              <div className="ext-impact-panel">
                <span className="ext-impact-panel__label">Collection health</span>
                <strong className={needsAttention ? 'ext-text--warn' : 'ext-text--ok'}>{collectionHealth}</strong>
              </div>
            </section>

            {needsAttention || showDiagnostics ? (
              <section className="portal-surface ext-diagnostics">
                <h2 className="portal-surface__title">Connector diagnostics</h2>
                <p>{diagnostics?.guidance || 'Latest status could not be verified. Showing the last known update.'}</p>
                <dl className="expiry-facts">
                  <div><dt>Last attempt</dt><dd>{ago(diagnostics?.last_attempt_at || provider.last_attempt_at)}</dd></div>
                  <div><dt>Last success</dt><dd>{ago(diagnostics?.last_success_at || provider.last_success_at)}</dd></div>
                  <div><dt>Last error</dt><dd>{diagnostics?.last_error || provider.last_error || 'None recorded'}</dd></div>
                  <div><dt>Coverage</dt><dd>{diagnostics?.coverage_note || provider.coverage_note || 'No coverage note'}</dd></div>
                  <div><dt>Refresh job</dt><dd>{refreshState || 'Idle'}</dd></div>
                </dl>
                <div className="portal-form-actions">
                  <button type="button" className="btn btn-primary" onClick={() => void refresh()}>Diagnose / re-check</button>
                  {provider.status_url ? (
                    <a className="btn btn-secondary" href={provider.status_url} target="_blank" rel="noreferrer">View source</a>
                  ) : null}
                </div>
              </section>
            ) : null}

            <section className="portal-surface">
              <h2 className="portal-surface__title">Provider settings</h2>
              <dl className="expiry-facts">
                <div><dt>Kind</dt><dd>{provider.provider_kind}</dd></div>
                <div><dt>Integration</dt><dd>{provider.integration_type || 'Unknown'}</dd></div>
                <div><dt>Account / subscription</dt><dd>{provider.account_ref || 'Not set'}</dd></div>
                <div><dt>Status URL</dt><dd>{provider.status_url || 'Not set'}</dd></div>
                <div><dt>Include global events</dt><dd>{provider.include_global ? 'Yes' : 'No'}</dd></div>
                <div><dt>Last checked</dt><dd>{ago(provider.last_attempt_at || provider.last_success_at)}</dd></div>
              </dl>
            </section>

            <section className="portal-surface">
              <h2 className="portal-surface__title">Monitored scope</h2>
              {!subscriptions.length ? <p className="access-hint">No subscriptions configured for this provider.</p> : null}
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Environment</th>
                      <th>Scope</th>
                      <th>Regions</th>
                      <th>Components</th>
                      <th>Global</th>
                      <th>Alerts</th>
                      <th>Channels</th>
                      <th>Maintenance</th>
                    </tr>
                  </thead>
                  <tbody>
                    {subscriptions.map((sub) => (
                      <tr key={sub.id}>
                        <td>{sub.environment || 'Space default'}</td>
                        <td>{monitoredScopeLabel(sub, provider)}</td>
                        <td>{(sub.regions || []).map(regionLabel).join(', ') || '—'}</td>
                        <td>{sub.all_services_in_regions ? 'All services in regions' : (sub.components || []).map(componentLabel).join(', ') || '—'}</td>
                        <td>{sub.include_global ? 'Included' : 'Excluded'}</td>
                        <td>{sub.notify_enabled ? (sub.severity_threshold || 'On') : 'Off'}</td>
                        <td>{(sub.notify_channels || ['in_app']).join(', ')}{sub.notify_digest ? ' · digest' : ''}</td>
                        <td>{sub.notify_maintenance === false ? 'Excluded' : 'Included'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <div className="portal-form-actions">
                <Link className="btn btn-primary" href="/external-status/onboard">Add another subscription</Link>
                <button type="button" className="btn btn-secondary" onClick={() => setShowDiagnostics(true)}>Open diagnostics</button>
              </div>
            </section>
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
