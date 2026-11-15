import Head from 'next/head';
import Link from 'next/link';
import { FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
import { useRouter } from 'next/router';
import DevOpsLayout from '../../../components/DevOpsLayout';
import { useApiUrl } from '../../../context/ApiUrlContext';
import {
  ExternalProvider,
  ExternalSubscription,
  ago,
  canManageExternalStatus,
  channelLabel,
  channelsLabel,
  collectionHealthLabel,
  collectionToneClass,
  componentLabel,
  componentsSummary,
  exactTimestamp,
  integrationLabel,
  monitoredScopeLabel,
  operationalToneClass,
  pausedMonitoringLabel,
  providerKindLabel,
  providerMark,
  providerOperationalStatus,
  regionLabel,
  severityThresholdLabel,
} from '../../../lib/externalStatus';

const TOKEN_KEY = 'devops_token';

const GITHUB_COMPONENTS = ['Actions', 'Git Operations', 'API Requests', 'Packages', 'Pages', 'Codespaces'];
const CLOUDFLARE_COMPONENTS = [
  'CDN/Cache',
  'Authoritative DNS',
  'Workers',
  'Pages',
  'R2',
  'Firewall',
  'WARP',
  'Zero Trust',
  'API',
  'Dashboard',
  'North America',
  'Europe',
  'Asia',
  'Oceania',
];
const AWS_REGIONS = ['ap-south-1', 'ap-south-2', 'ap-southeast-1', 'eu-west-1', 'us-east-1', 'us-west-2'];
const AZURE_REGIONS = ['centralindia', 'southindia', 'eastus', 'westeurope'];
const AWS_COMPONENTS = ['ec2', 'rds', 'eks', 's3', 'lambda'];
const AZURE_COMPONENTS = ['aks', 'storage', 'appservice', 'sql'];
const SEVERITY_OPTIONS = [
  { value: 'major', label: 'Major outage and above' },
  { value: 'degraded', label: 'Degraded performance or worse' },
  { value: 'minor', label: 'Minor / informational and above' },
];

type EditDraft = {
  environment: string;
  regions: string[];
  components: string[];
  all_services_in_regions: boolean;
  include_global: boolean;
  global_only_confirmed: boolean;
  severity_threshold: string;
  notify_channels: string[];
  notify_maintenance: boolean;
  notify_digest: boolean;
  recipients_text: string;
};

type ProviderEditDraft = {
  display_name: string;
  integration_type: string;
  status_url: string;
  account_ref: string;
  include_global: boolean;
};

const INTEGRATION_OPTIONS = [
  { value: 'statuspage', label: 'Statuspage API' },
  { value: 'public_feed', label: 'Public status feed' },
  { value: 'public_status', label: 'Public status page' },
  { value: 'rss_atom', label: 'RSS / Atom feed' },
  { value: 'json_incidents', label: 'JSON incident feed' },
  { value: 'service_health_webhook', label: 'Service Health webhook' },
  { value: 'eventbridge', label: 'Account health events' },
  { value: 'custom', label: 'Custom feed' },
];

function draftFromSubscription(sub: ExternalSubscription): EditDraft {
  return {
    environment: sub.environment || '',
    regions: [...(sub.regions || [])],
    components: [...(sub.components || [])],
    all_services_in_regions: Boolean(sub.all_services_in_regions),
    include_global: sub.include_global !== false,
    global_only_confirmed: Boolean(!(sub.regions || []).length && sub.include_global !== false),
    severity_threshold: sub.severity_threshold === 'maintenance' ? 'degraded' : (sub.severity_threshold || 'degraded'),
    notify_channels: [...(sub.notify_channels || ['in_app'])],
    notify_maintenance: sub.notify_maintenance !== false,
    notify_digest: Boolean(sub.notify_digest),
    recipients_text: sub.recipients_text || '',
  };
}

export default function ExternalStatusProviderPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const raw = Array.isArray(router.query.id) ? router.query.id[0] : router.query.id;
  const id = Number.parseInt(raw || '', 10);
  const [provider, setProvider] = useState<ExternalProvider | null>(null);
  const [subscriptions, setSubscriptions] = useState<ExternalSubscription[]>([]);
  const [providerStatus, setProviderStatus] = useState('Unknown');
  const [relevantIncidents, setRelevantIncidents] = useState(0);
  const [collectionHealth, setCollectionHealth] = useState('Unknown');
  const [diagnostics, setDiagnostics] = useState<any>(null);
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const [loading, setLoading] = useState(true);
  const [refreshState, setRefreshState] = useState('');
  const [showDiagnostics, setShowDiagnostics] = useState(false);
  const [canManage, setCanManage] = useState(false);
  const [editingId, setEditingId] = useState<number | null>(null);
  const [draft, setDraft] = useState<EditDraft | null>(null);
  const [editingProvider, setEditingProvider] = useState(false);
  const [providerDraft, setProviderDraft] = useState<ProviderEditDraft | null>(null);
  const [busy, setBusy] = useState('');
  const [expandedComponents, setExpandedComponents] = useState<Record<number, boolean>>({});
  const [projectEnvs, setProjectEnvs] = useState<string[]>([]);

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
        setRelevantIncidents(Number(body.relevant_incidents) || 0);
        setCollectionHealth(typeof body.collection_health === 'string' ? body.collection_health : collectionHealthLabel(body.provider?.collection_state));
        setDiagnostics(body.diagnostics || null);
        const needsDiagnose = ['failed', 'stale', 'not_connected'].includes(body.provider?.collection_state || '');
        setShowDiagnostics(needsDiagnose);
      })
      .catch((err) => setError(err instanceof Error ? err.message : 'Provider could not be loaded'))
      .finally(() => setLoading(false));
  }, [apiUrl, id]);

  useEffect(() => { load(); }, [load]);
  useEffect(() => { setCanManage(canManageExternalStatus()); }, []);

  useEffect(() => {
    const token = localStorage.getItem(TOKEN_KEY);
    const projectID = subscriptions.find((item) => item.project_id)?.project_id;
    if (!token || !projectID) {
      setProjectEnvs([]);
      return;
    }
    fetch(`${apiUrl}/api/devops/environment-catalog?project_id=${projectID}`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => {
        const names = Array.isArray(data?.environments)
          ? data.environments.map((row: { name?: string }) => String(row?.name || '').trim()).filter(Boolean)
          : [];
        setProjectEnvs(names);
      })
      .catch(() => setProjectEnvs([]));
  }, [apiUrl, subscriptions]);

  const regionChoices = useMemo(() => {
    if (provider?.provider_kind === 'azure') return AZURE_REGIONS;
    if (provider?.provider_kind === 'aws') return AWS_REGIONS;
    return [];
  }, [provider?.provider_kind]);

  const componentChoices = useMemo(() => {
    if (provider?.provider_kind === 'github') return GITHUB_COMPONENTS;
    if (provider?.provider_kind === 'cloudflare') return CLOUDFLARE_COMPONENTS;
    if (provider?.provider_kind === 'aws') return AWS_COMPONENTS;
    if (provider?.provider_kind === 'azure') return AZURE_COMPONENTS;
    return [];
  }, [provider?.provider_kind]);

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

  const startEdit = (sub: ExternalSubscription) => {
    setEditingId(sub.id);
    setDraft(draftFromSubscription(sub));
    setError('');
    setNote('');
  };

  const cancelEdit = () => {
    setEditingId(null);
    setDraft(null);
  };

  const patchSubscription = async (subscriptionId: number, payload: Record<string, unknown>, successNote: string) => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setBusy(String(subscriptionId));
    setError('');
    setNote('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/external-status/subscriptions/${subscriptionId}`, {
        method: 'PATCH',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Subscription could not be updated');
      setNote(successNote);
      setEditingId(null);
      setDraft(null);
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Subscription could not be updated');
    } finally {
      setBusy('');
    }
  };

  const togglePause = (sub: ExternalSubscription) => {
    const pause = Boolean(sub.notify_enabled);
    void patchSubscription(sub.id, { pause }, pause ? 'Monitoring paused for this subscription.' : 'Monitoring resumed for this subscription.');
  };

  const startProviderEdit = () => {
    if (!provider || !canManage) return;
    setEditingProvider(true);
    setProviderDraft({
      display_name: provider.display_name || '',
      integration_type: provider.integration_type || 'custom',
      status_url: provider.status_url || '',
      account_ref: provider.account_ref || '',
      include_global: provider.include_global !== false,
    });
    setError('');
    setNote('');
  };

  const cancelProviderEdit = () => {
    setEditingProvider(false);
    setProviderDraft(null);
  };

  const saveProviderEdit = async (event: FormEvent) => {
    event.preventDefault();
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !canManage || !provider || !providerDraft) return;
    if (!providerDraft.display_name.trim()) {
      setError('Display name is required.');
      return;
    }
    setBusy('save-provider');
    setError('');
    setNote('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/external-status/providers/${provider.id}`, {
        method: 'PATCH',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          display_name: providerDraft.display_name.trim(),
          integration_type: providerDraft.integration_type,
          status_url: providerDraft.status_url.trim(),
          account_ref: providerDraft.account_ref.trim(),
          include_global: providerDraft.include_global,
        }),
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Provider could not be updated');
      setNote(typeof body.note === 'string' ? body.note : 'Provider settings saved.');
      setEditingProvider(false);
      setProviderDraft(null);
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Provider could not be updated');
    } finally {
      setBusy('');
    }
  };

  const deleteSubscription = async (sub: ExternalSubscription) => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !canManage) return;
    const label = `${sub.environment || 'All environments'} · ${monitoredScopeLabel(sub, provider)}`;
    if (!window.confirm(`Delete this subscription (${label})? Monitoring for this scope will stop.`)) return;
    setBusy(`delete-sub-${sub.id}`);
    setError('');
    setNote('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/external-status/subscriptions/${sub.id}`, {
        method: 'DELETE',
        headers: { Authorization: `Bearer ${token}` },
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Subscription could not be deleted');
      setNote(typeof body.note === 'string' ? body.note : 'Subscription deleted.');
      if (editingId === sub.id) cancelEdit();
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Subscription could not be deleted');
    } finally {
      setBusy('');
    }
  };

  const deleteProvider = async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !canManage || !provider) return;
    if (!window.confirm(`Delete ${provider.display_name}? This removes its subscriptions and stored incidents for this provider.`)) return;
    setBusy('delete-provider');
    setError('');
    setNote('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/external-status/providers/${provider.id}`, {
        method: 'DELETE',
        headers: { Authorization: `Bearer ${token}` },
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Provider could not be deleted');
      await router.push('/external-status?tab=providers');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Provider could not be deleted');
      setBusy('');
    }
  };

  const saveEdit = (event: FormEvent) => {
    event.preventDefault();
    if (!draft || !editingId || !provider) return;
    const needsRegions = provider.provider_kind === 'aws' || provider.provider_kind === 'azure';
    if (needsRegions && !draft.regions.length && !(draft.include_global && draft.global_only_confirmed)) {
      setError('Select at least one region, or confirm global-only monitoring.');
      return;
    }
    void patchSubscription(editingId, {
      environment: draft.environment,
      regions: draft.regions,
      components: draft.components,
      all_services_in_regions: draft.all_services_in_regions,
      include_global: draft.include_global,
      global_only_confirmed: draft.global_only_confirmed,
      severity_threshold: draft.severity_threshold,
      notify_channels: draft.notify_channels,
      notify_maintenance: draft.notify_maintenance,
      notify_digest: draft.notify_digest,
      recipients_text: draft.recipients_text,
      use_inherited_email: draft.notify_channels.includes('email') && !draft.recipients_text.trim(),
      slack_destination: draft.notify_channels.includes('slack') ? 'ops_slack' : '',
      teams_destination: draft.notify_channels.includes('teams') ? 'ops_teams' : '',
    }, 'Subscription updated.');
  };

  const toggleDraftValue = (field: 'regions' | 'components' | 'notify_channels', value: string) => {
    if (!draft) return;
    const list = draft[field];
    setDraft({
      ...draft,
      [field]: list.includes(value) ? list.filter((item) => item !== value) : [...list, value],
      global_only_confirmed: field === 'regions' ? false : draft.global_only_confirmed,
    });
  };

  const needsAttention = ['failed', 'stale', 'not_connected'].includes(provider?.collection_state || '');
  const notifyEnabled = !subscriptions.length || subscriptions.some((sub) => sub.notify_enabled !== false);
  const operational = provider
    ? providerOperationalStatus(provider, {
      relevantOutageCount: relevantIncidents,
      notifyEnabled,
    })
    : null;

  return (
    <DevOpsLayout>
      <Head><title>{provider ? provider.display_name : 'Provider'} - External Status</title></Head>
      <div className="portal-page ext-status">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">External Status · Providers</span>
            <h1 className="portal-page__title">
              {provider ? (
                <span className="ext-provider-title">
                  <span className={`ext-provider-mark ext-provider-mark--${providerMark(provider.provider_kind).tone}`} aria-hidden="true">
                    {providerMark(provider.provider_kind).initials}
                  </span>
                  {provider.display_name}
                </span>
              ) : 'Provider settings'}
            </h1>
            <p className="portal-page__subtitle">Status badges show outages. Collection health is tracked separately and stays quieter when current.</p>
          </div>
          <div className="portal-page__actions">
            <button type="button" className="btn btn-secondary" onClick={() => void refresh()} disabled={refreshState === 'Checking'}>
              {refreshState === 'Checking' ? 'Checking…' : 'Refresh'}
            </button>
            {canManage ? (
              <button type="button" className="btn btn-ghost" onClick={() => void deleteProvider()} disabled={busy === 'delete-provider'}>
                {busy === 'delete-provider' ? 'Deleting…' : 'Delete provider'}
              </button>
            ) : null}
            <Link className="btn btn-secondary" href="/external-status?tab=providers">Back to providers</Link>
          </div>
        </div>

        {error ? <div className="alert alert-error">{error}</div> : null}
        {note ? <p className="access-hint">{note}</p> : null}
        {loading ? <div className="empty-state">Loading provider…</div> : null}

        {!loading && provider ? (
          <>
            <section className="ext-impact-split">
              <div className="ext-impact-panel">
                <span className="ext-impact-panel__label">Provider status</span>
                <strong>
                  <span className={`ext-badge ${operationalToneClass(operational?.tone || 'unknown')}`}>
                    {operational?.label || providerStatus}
                  </span>
                </strong>
                <p className="access-hint">{operational?.detail || providerStatus}</p>
              </div>
              <div className="ext-impact-panel">
                <span className="ext-impact-panel__label">Collection health</span>
                <div className="ext-collection-row">
                  <span className={`ext-badge ${collectionToneClass(provider.collection_state)}`}>
                    {collectionHealth}
                  </span>
                  {needsAttention ? (
                    <button type="button" className="btn btn-secondary btn-sm" onClick={() => { setShowDiagnostics(true); void refresh(); }}>
                      Diagnose
                    </button>
                  ) : null}
                </div>
                <p className="access-hint">
                  {needsAttention
                    ? 'Not marked clear until collection succeeds.'
                    : 'Current collection is not proof the provider is healthy — only that the feed was read.'}
                </p>
              </div>
            </section>

            {needsAttention || showDiagnostics ? (
              <section className="portal-surface ext-diagnostics">
                <h2 className="portal-surface__title">Connector diagnostics</h2>
                <p>{diagnostics?.guidance || 'Latest status could not be verified. Showing the last known update.'}</p>
                <dl className="ext-settings-grid">
                  <div>
                    <dt>Last attempt</dt>
                    <dd title={exactTimestamp(diagnostics?.last_attempt_at || provider.last_attempt_at)}>
                      {ago(diagnostics?.last_attempt_at || provider.last_attempt_at)}
                    </dd>
                  </div>
                  <div>
                    <dt>Last success</dt>
                    <dd title={exactTimestamp(diagnostics?.last_success_at || provider.last_success_at)}>
                      {ago(diagnostics?.last_success_at || provider.last_success_at)}
                    </dd>
                  </div>
                  <div><dt>Refresh job</dt><dd>{refreshState || 'Idle'}</dd></div>
                  <div className="ext-settings-grid__wide">
                    <dt>Last error</dt>
                    <dd>{diagnostics?.last_error || provider.last_error || 'None recorded'}</dd>
                  </div>
                  <div className="ext-settings-grid__wide">
                    <dt>Coverage</dt>
                    <dd>{diagnostics?.coverage_note || provider.coverage_note || 'No coverage note'}</dd>
                  </div>
                </dl>
                <div className="portal-form-actions">
                  <button type="button" className="btn btn-primary" onClick={() => void refresh()}>Diagnose / re-check</button>
                  {provider.status_url ? (
                    <a className="btn btn-secondary" href={provider.status_url} target="_blank" rel="noreferrer">View source</a>
                  ) : null}
                </div>
              </section>
            ) : null}

            <section className="portal-surface ext-settings-card">
              <div className="ext-settings-card__head">
                <h2 className="portal-surface__title">Provider settings</h2>
                {canManage && !editingProvider ? (
                  <button type="button" className="btn btn-secondary btn-sm" onClick={startProviderEdit} disabled={Boolean(busy)}>
                    Edit
                  </button>
                ) : null}
              </div>

              {editingProvider && providerDraft ? (
                <form className="ext-subscription-edit" onSubmit={saveProviderEdit}>
                  <div className="portal-form-grid">
                    <label className="label">
                      Display name
                      <input
                        className="input"
                        value={providerDraft.display_name}
                        onChange={(event) => setProviderDraft({ ...providerDraft, display_name: event.target.value })}
                        required
                      />
                    </label>
                    <label className="label">
                      Integration type
                      <select
                        className="input"
                        value={providerDraft.integration_type}
                        onChange={(event) => setProviderDraft({ ...providerDraft, integration_type: event.target.value })}
                      >
                        {INTEGRATION_OPTIONS.map((option) => (
                          <option key={option.value} value={option.value}>{option.label}</option>
                        ))}
                        {!INTEGRATION_OPTIONS.some((option) => option.value === providerDraft.integration_type) ? (
                          <option value={providerDraft.integration_type}>{integrationLabel(providerDraft.integration_type)}</option>
                        ) : null}
                      </select>
                    </label>
                    <label className="label">
                      Account / subscription
                      <input
                        className="input"
                        value={providerDraft.account_ref}
                        onChange={(event) => setProviderDraft({ ...providerDraft, account_ref: event.target.value })}
                        placeholder="Optional account or subscription ref"
                      />
                    </label>
                    <label className="catalog-editor__toggle-label" style={{ alignSelf: 'end' }}>
                      <input
                        type="checkbox"
                        checked={providerDraft.include_global}
                        onChange={(event) => setProviderDraft({ ...providerDraft, include_global: event.target.checked })}
                      />
                      <span>Include global events</span>
                    </label>
                  </div>
                  <label className="label">
                    Status API / feed URL
                    <input
                      className="input"
                      type="url"
                      value={providerDraft.status_url}
                      onChange={(event) => setProviderDraft({ ...providerDraft, status_url: event.target.value })}
                      placeholder="https://www.cloudflarestatus.com/api/v2/summary.json"
                    />
                  </label>
                  <p className="access-hint">
                    Kind stays {providerKindLabel(provider.provider_kind)}. Short Statuspage paths like `/api` are normalized to the summary endpoint when supported.
                  </p>
                  <div className="portal-form-actions">
                    <button type="submit" className="btn btn-primary" disabled={busy === 'save-provider'}>
                      {busy === 'save-provider' ? 'Saving…' : 'Save changes'}
                    </button>
                    <button type="button" className="btn btn-secondary" onClick={cancelProviderEdit} disabled={busy === 'save-provider'}>
                      Cancel
                    </button>
                  </div>
                </form>
              ) : (
                <dl className="ext-settings-grid">
                  <div>
                    <dt>Kind</dt>
                    <dd>{providerKindLabel(provider.provider_kind)}</dd>
                  </div>
                  <div>
                    <dt>Integration</dt>
                    <dd>{integrationLabel(provider.integration_type)}</dd>
                  </div>
                  <div>
                    <dt>Account / subscription</dt>
                    <dd>{provider.account_ref || 'Not set'}</dd>
                  </div>
                  <div>
                    <dt>Include global events</dt>
                    <dd>{provider.include_global ? 'Yes' : 'No'}</dd>
                  </div>
                  <div>
                    <dt>Last checked</dt>
                    <dd title={exactTimestamp(provider.last_attempt_at || provider.last_success_at)}>
                      {ago(provider.last_attempt_at || provider.last_success_at)}
                    </dd>
                  </div>
                  <div className="ext-settings-grid__wide">
                    <dt>Status URL</dt>
                    <dd>
                      {provider.status_url ? (
                        <a
                          className="ext-settings-url"
                          href={provider.status_url}
                          target="_blank"
                          rel="noreferrer"
                          title={provider.status_url}
                        >
                          {provider.status_url}
                        </a>
                      ) : 'Not set'}
                    </dd>
                  </div>
                </dl>
              )}
            </section>

            <section className="portal-surface">
              <h2 className="portal-surface__title">Monitored scope</h2>
              {!subscriptions.length ? <p className="access-hint">No subscriptions configured for this provider.</p> : null}
              {subscriptions.map((sub) => {
                const componentInfo = componentsSummary(sub.components);
                const expanded = expandedComponents[sub.id];
                const editing = editingId === sub.id && draft;
                return (
                  <article key={sub.id} className="ext-subscription-card">
                    <div className="ext-subscription-card__head">
                      <div>
                        <h3>{sub.environment || 'All environments'} · {monitoredScopeLabel(sub, provider)}</h3>
                        <p className="access-hint">
                          {pausedMonitoringLabel(sub)}
                          {' · '}
                          {severityThresholdLabel(sub.severity_threshold)}
                          {' · '}
                          {channelsLabel(sub.notify_channels)}
                        </p>
                      </div>
                      {canManage ? (
                        <div className="portal-form-actions">
                          <button type="button" className="btn btn-secondary btn-sm" onClick={() => startEdit(sub)} disabled={Boolean(busy)}>
                            Manage
                          </button>
                          <button type="button" className="btn btn-secondary btn-sm" onClick={() => togglePause(sub)} disabled={busy === String(sub.id)}>
                            {busy === String(sub.id) ? 'Saving…' : (sub.notify_enabled ? 'Pause monitoring' : 'Resume monitoring')}
                          </button>
                          <button
                            type="button"
                            className="btn btn-ghost btn-sm"
                            onClick={() => void deleteSubscription(sub)}
                            disabled={busy === `delete-sub-${sub.id}`}
                          >
                            {busy === `delete-sub-${sub.id}` ? 'Deleting…' : 'Delete'}
                          </button>
                        </div>
                      ) : (
                        <p className="access-hint">Ask a DevOps manager to edit, pause, or delete monitoring.</p>
                      )}
                    </div>

                    <dl className="ext-settings-grid">
                      <div>
                        <dt>Regions</dt>
                        <dd>{(sub.regions || []).map(regionLabel).join(', ') || '—'}</dd>
                      </div>
                      <div className="ext-settings-grid__wide">
                        <dt>Components</dt>
                        <dd>
                          {sub.all_services_in_regions ? 'All services in regions' : (
                            <>
                              {expanded ? componentInfo.all.join(', ') : componentInfo.summary}
                              {componentInfo.remaining > 0 ? (
                                <>
                                  {' '}
                                  <button
                                    type="button"
                                    className="btn btn-ghost btn-sm"
                                    onClick={() => setExpandedComponents((current) => ({ ...current, [sub.id]: !expanded }))}
                                  >
                                    {expanded ? 'Show less' : 'Show all'}
                                  </button>
                                </>
                              ) : null}
                            </>
                          )}
                        </dd>
                      </div>
                      <div><dt>Global</dt><dd>{sub.include_global ? 'Included' : 'Excluded'}</dd></div>
                      <div><dt>Maintenance</dt><dd>{sub.notify_maintenance === false ? 'Excluded' : 'Included'}</dd></div>
                    </dl>

                    {editing ? (
                      <form className="ext-subscription-edit" onSubmit={saveEdit}>
                        <div className="portal-form-grid">
                          <label className="label">
                            Environment
                            <select className="input" value={draft.environment} onChange={(event) => setDraft({ ...draft, environment: event.target.value })}>
                              <option value="">All environments</option>
                              {Array.from(new Set([...(projectEnvs || []), draft.environment].filter(Boolean))).map((env) => (
                                <option key={env} value={env}>{env}</option>
                              ))}
                            </select>
                          </label>
                          <label className="label">
                            Incident severity threshold
                            <select className="input" value={draft.severity_threshold} onChange={(event) => setDraft({ ...draft, severity_threshold: event.target.value })}>
                              {SEVERITY_OPTIONS.map((option) => (
                                <option key={option.value} value={option.value}>{option.label}</option>
                              ))}
                            </select>
                          </label>
                        </div>

                        {regionChoices.length ? (
                          <div>
                            <p className="form-section__copy">Regions</p>
                            <div className="ext-option-list">
                              {regionChoices.map((code) => (
                                <label key={code} className="catalog-editor__toggle-label">
                                  <input type="checkbox" checked={draft.regions.includes(code)} onChange={() => toggleDraftValue('regions', code)} />
                                  <span>{regionLabel(code)} <small>({code})</small></span>
                                </label>
                              ))}
                            </div>
                          </div>
                        ) : null}

                        {componentChoices.length ? (
                          <div>
                            <p className="form-section__copy">Components</p>
                            {provider.provider_kind !== 'github' && provider.provider_kind !== 'cloudflare' ? (
                              <label className="catalog-editor__toggle-label">
                                <input type="checkbox" checked={draft.all_services_in_regions} onChange={(event) => setDraft({ ...draft, all_services_in_regions: event.target.checked })} />
                                <span>All services in selected regions</span>
                              </label>
                            ) : null}
                            <div className="ext-option-list">
                              {componentChoices.map((component) => (
                                <label key={component} className="catalog-editor__toggle-label">
                                  <input
                                    type="checkbox"
                                    checked={draft.components.includes(component)}
                                    onChange={() => toggleDraftValue('components', component)}
                                    disabled={draft.all_services_in_regions && provider.provider_kind !== 'github' && provider.provider_kind !== 'cloudflare'}
                                  />
                                  <span>{componentLabel(component)}</span>
                                </label>
                              ))}
                            </div>
                          </div>
                        ) : null}

                        <label className="catalog-editor__toggle-label">
                          <input type="checkbox" checked={draft.include_global} onChange={(event) => setDraft({ ...draft, include_global: event.target.checked, global_only_confirmed: event.target.checked ? draft.global_only_confirmed : false })} />
                          <span>Include global service events</span>
                        </label>
                        {!draft.regions.length && draft.include_global && (provider.provider_kind === 'aws' || provider.provider_kind === 'azure') ? (
                          <label className="catalog-editor__toggle-label">
                            <input type="checkbox" checked={draft.global_only_confirmed} onChange={(event) => setDraft({ ...draft, global_only_confirmed: event.target.checked })} />
                            <span>Confirm global-only monitoring</span>
                          </label>
                        ) : null}

                        <p className="form-section__copy">Channels</p>
                        <div className="ext-option-list">
                          {(['in_app', 'email', 'slack', 'teams'] as const).map((channel) => (
                            <label key={channel} className="catalog-editor__toggle-label">
                              <input type="checkbox" checked={draft.notify_channels.includes(channel)} onChange={() => toggleDraftValue('notify_channels', channel)} />
                              <span>{channelLabel(channel)}</span>
                            </label>
                          ))}
                        </div>
                        {draft.notify_channels.includes('email') ? (
                          <label className="label">
                            Email recipients (leave blank to use inherited destinations)
                            <input className="input" value={draft.recipients_text} onChange={(event) => setDraft({ ...draft, recipients_text: event.target.value })} placeholder="ops@example.com" />
                          </label>
                        ) : null}
                        <label className="catalog-editor__toggle-label">
                          <input type="checkbox" checked={draft.notify_maintenance} onChange={(event) => setDraft({ ...draft, notify_maintenance: event.target.checked })} />
                          <span>Also notify for maintenance events</span>
                        </label>
                        <label className="catalog-editor__toggle-label">
                          <input type="checkbox" checked={draft.notify_digest} onChange={(event) => setDraft({ ...draft, notify_digest: event.target.checked })} />
                          <span>Group routine updates into a digest</span>
                        </label>
                        <div className="portal-form-actions">
                          <button type="submit" className="btn btn-primary" disabled={busy === String(sub.id)}>{busy === String(sub.id) ? 'Saving…' : 'Save changes'}</button>
                          <button type="button" className="btn btn-secondary" onClick={cancelEdit}>Cancel</button>
                        </div>
                      </form>
                    ) : null}
                  </article>
                );
              })}
              <div className="portal-form-actions">
                {canManage ? <Link className="btn btn-primary" href="/external-status/onboard">Add another subscription</Link> : null}
                <button type="button" className="btn btn-secondary" onClick={() => setShowDiagnostics(true)}>Open diagnostics</button>
              </div>
            </section>
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
