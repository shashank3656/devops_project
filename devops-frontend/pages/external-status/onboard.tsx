import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { FormEvent, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import { componentLabel, regionLabel } from '../../lib/externalStatus';

const TOKEN_KEY = 'devops_token';

type ProjectOption = { id: number; name: string; code?: string; environments?: string[] };
type ServiceOption = { name: string; team?: string; owner?: string };

const AWS_REGIONS = [
  { code: 'ap-south-1', name: 'Mumbai' },
  { code: 'ap-south-2', name: 'Hyderabad' },
  { code: 'ap-southeast-1', name: 'Singapore' },
  { code: 'eu-west-1', name: 'Ireland' },
  { code: 'us-east-1', name: 'N. Virginia' },
  { code: 'us-west-2', name: 'Oregon' },
];
const AZURE_REGIONS = [
  { code: 'centralindia', name: 'Central India' },
  { code: 'southindia', name: 'South India' },
  { code: 'eastus', name: 'East US' },
  { code: 'westeurope', name: 'West Europe' },
];
const GITHUB_COMPONENTS = ['Actions', 'Git Operations', 'API Requests', 'Packages', 'Pages', 'Codespaces'];
const PROVIDER_TILES = [
  { id: 'aws', title: 'AWS', copy: 'Health events and public regional feeds' },
  { id: 'azure', title: 'Azure', copy: 'Service Health webhook with public fallback' },
  { id: 'github', title: 'GitHub', copy: 'Official Status API components' },
  { id: 'custom', title: 'Custom provider', copy: 'Statuspage-compatible API or documented feed' },
];

export default function ExternalStatusOnboardPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const [step, setStep] = useState(1);
  const [providerSearch, setProviderSearch] = useState('');
  const [providerKind, setProviderKind] = useState('aws');
  const [displayName, setDisplayName] = useState('AWS Health');
  const [integrationType, setIntegrationType] = useState('public_feed');
  const [statusURL, setStatusURL] = useState('https://status.aws.amazon.com/rss/all.rss');
  const [accountRef, setAccountRef] = useState('');
  const [includeGlobal, setIncludeGlobal] = useState(true);
  const [projectId, setProjectId] = useState('');
  const [environment, setEnvironment] = useState('');
  const [regionQuery, setRegionQuery] = useState('');
  const [regions, setRegions] = useState<string[]>([]);
  const [components, setComponents] = useState<string[]>([]);
  const [allServices, setAllServices] = useState(false);
  const [serviceQuery, setServiceQuery] = useState('');
  const [selectedServices, setSelectedServices] = useState<ServiceOption[]>([]);
  const [serviceCatalog, setServiceCatalog] = useState<ServiceOption[]>([]);
  const [severity, setSeverity] = useState('degraded');
  const [notifyEnabled, setNotifyEnabled] = useState(true);
  const [notifyChannels, setNotifyChannels] = useState<string[]>(['in_app']);
  const [notifyDigest, setNotifyDigest] = useState(false);
  const [notifyMaintenance, setNotifyMaintenance] = useState(true);
  const [recipients, setRecipients] = useState('');
  const [projects, setProjects] = useState<ProjectOption[]>([]);
  const [detection, setDetection] = useState<any>(null);
  const [preview, setPreview] = useState<any>(null);
  const [coverageNote, setCoverageNote] = useState('');
  const [customRegion, setCustomRegion] = useState('');
  const [customComponent, setCustomComponent] = useState('');
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/devops/projects`, { headers: { Authorization: `Bearer ${token}` } })
      .then((res) => res.json().catch(() => ({})))
      .then((body) => {
        const rows = Array.isArray(body.projects) ? body.projects : [];
        setProjects(rows.map((item: any) => ({
          id: item.id,
          name: item.name || 'Project',
          code: item.code || '',
          environments: Array.isArray(item.environments) ? item.environments : [],
        })).filter((item: ProjectOption) => item.id > 0));
      })
      .catch(() => undefined);
  }, [apiUrl]);

  useEffect(() => {
    if (scope.projectId && !projectId) setProjectId(String(scope.projectId));
    if (scope.environment && !environment) setEnvironment(scope.environment);
  }, [environment, projectId, scope.environment, scope.projectId]);

  useEffect(() => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !projectId) {
      setServiceCatalog([]);
      return;
    }
    const params = new URLSearchParams({ project_id: projectId });
    if (environment) params.set('environment', environment);
    fetch(`${apiUrl}/api/devops/services?${params.toString()}`, { headers: { Authorization: `Bearer ${token}` } })
      .then((res) => res.json().catch(() => ({})))
      .then((body) => {
        const rows = Array.isArray(body.services) ? body.services : (Array.isArray(body.items) ? body.items : []);
        setServiceCatalog(rows.map((item: any) => ({
          name: item.name || item.service_name || '',
          team: item.team || item.owner_team || item.support_team || '',
          owner: item.owner || item.owner_name || '',
        })).filter((item: ServiceOption) => item.name));
      })
      .catch(() => setServiceCatalog([]));
  }, [apiUrl, environment, projectId]);

  useEffect(() => {
    if (providerKind === 'github') {
      setDisplayName('GitHub Status');
      setIntegrationType('statuspage');
      setStatusURL('https://www.githubstatus.com/api/v2/summary.json');
      setCoverageNote('GitHub Status API exposes incidents, components, and maintenance. Filter by component identifiers.');
      setComponents(['Actions', 'Git Operations', 'API Requests']);
      setRegions([]);
    } else if (providerKind === 'aws') {
      setDisplayName('AWS Health');
      setIntegrationType('public_feed');
      setStatusURL('https://status.aws.amazon.com/rss/all.rss');
      setCoverageNote('Public AWS feeds are broader than account-specific Health events. Prefer EventBridge for targeted account events.');
      setRegions([]);
      setComponents(['ec2', 'rds', 'eks']);
    } else if (providerKind === 'azure') {
      setDisplayName('Azure Service Health');
      setIntegrationType('service_health_webhook');
      setStatusURL('');
      setCoverageNote('Prefer Azure Service Health webhook for subscription, region, and service relevance. Public Azure Status is a broader fallback.');
      setRegions([]);
      setComponents(['aks', 'storage']);
    } else {
      setDisplayName('Custom provider');
      setIntegrationType('custom');
      setStatusURL('');
      setCoverageNote('A website URL alone does not guarantee machine-readable incident or region data.');
      setRegions([]);
      setComponents([]);
    }
  }, [providerKind]);

  const regionOptions = providerKind === 'azure' ? AZURE_REGIONS : providerKind === 'aws' ? AWS_REGIONS : [];
  const componentOptions = providerKind === 'github'
    ? GITHUB_COMPONENTS
    : providerKind === 'aws'
      ? ['ec2', 'rds', 'eks', 's3', 'lambda']
      : providerKind === 'azure'
        ? ['aks', 'storage', 'appservice', 'sql']
        : [];

  const filteredProviders = PROVIDER_TILES.filter((tile) => tile.title.toLowerCase().includes(providerSearch.trim().toLowerCase()));
  const filteredRegions = regionOptions.filter((item) => {
    const q = regionQuery.trim().toLowerCase();
    if (!q) return true;
    return item.code.toLowerCase().includes(q) || item.name.toLowerCase().includes(q);
  });
  const filteredServices = useMemo(() => {
    const q = serviceQuery.trim().toLowerCase();
    return serviceCatalog.filter((item) => !q || item.name.toLowerCase().includes(q) || (item.team || '').toLowerCase().includes(q));
  }, [serviceCatalog, serviceQuery]);

  const detect = async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !statusURL.trim()) return;
    setError('');
    const response = await fetch(`${apiUrl}/api/devops/external-status/detect`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ status_url: statusURL.trim() }),
    });
    const body = await response.json().catch(() => ({}));
    if (!response.ok) {
      setDetection(null);
      setError(typeof body.error === 'string' ? body.error : 'We couldn’t detect a supported status feed.');
      return;
    }
    setDetection(body.detection || null);
    if (body.detection?.coverage_note) setCoverageNote(body.detection.coverage_note);
    if (Array.isArray(body.detection?.components) && body.detection.components.length && providerKind === 'custom') {
      setComponents(body.detection.components.slice(0, 8));
    }
    if (body.detection?.adapter && body.detection.adapter !== 'unsupported' && providerKind === 'custom') {
      setIntegrationType(String(body.detection.adapter));
    }
  };

  const runPreview = async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setError('');
    const response = await fetch(`${apiUrl}/api/devops/external-status/preview-match`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({
        provider_kind: providerKind,
        status_url: statusURL,
        regions,
        components,
        all_services_in_regions: allServices,
        include_global: includeGlobal,
      }),
    });
    const body = await response.json().catch(() => ({}));
    if (!response.ok) {
      setPreview(null);
      setError(typeof body.error === 'string' ? body.error : 'Preview failed');
      return;
    }
    setPreview(body);
  };

  const toggleChannel = (channel: string) => {
    setNotifyChannels((current) => (
      current.includes(channel) ? current.filter((item) => item !== channel) : [...current, channel]
    ));
  };

  const toggleValue = (list: string[], value: string, setter: (next: string[]) => void) => {
    setter(list.includes(value) ? list.filter((item) => item !== value) : [...list, value]);
  };

  const addCustomToken = (raw: string, list: string[], setter: (next: string[]) => void, clear: (value: string) => void) => {
    const value = raw.trim();
    if (!value) return;
    if (!list.includes(value)) setter([...list, value]);
    clear('');
  };

  const useConnectedRegions = () => {
    if (providerKind === 'aws') setRegions(['ap-south-1', 'ap-south-2']);
    if (providerKind === 'azure') setRegions(['centralindia', 'southindia']);
  };

  const monitorSummary = useMemo(() => {
    const serviceNames = allServices
      ? 'all services in selected regions'
      : (components.length ? components.map(componentLabel).join(' and ') : 'selected components');
    const regionNames = regions.length ? regions.map(regionLabel).join(' and ') : 'no regional scope';
    if (providerKind === 'github') {
      return `GitHub ${components.map(componentLabel).join(' and ') || 'components'}.`;
    }
    return `${displayName.split(' ')[0]} ${serviceNames} in ${regionNames}.`;
  }, [allServices, components, displayName, providerKind, regions]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setSaving(true);
    setError('');
    try {
      const providerRes = await fetch(`${apiUrl}/api/devops/external-status/providers`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          space_key: 'default',
          provider_kind: providerKind,
          display_name: displayName,
          integration_type: integrationType,
          status_url: statusURL,
          account_ref: accountRef,
          include_global: includeGlobal,
        }),
      });
      const providerBody = await providerRes.json().catch(() => ({}));
      if (!providerRes.ok) throw new Error(typeof providerBody.error === 'string' ? providerBody.error : 'Provider could not be saved');
      const providerId = providerBody.provider?.id;
      const dependencies = selectedServices.map((item) => ({
        service_name: item.name,
        team_name: item.team || item.owner || '',
      }));
      const subRes = await fetch(`${apiUrl}/api/devops/external-status/subscriptions`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          provider_id: providerId,
          space_key: 'default',
          project_id: projectId ? Number(projectId) : 0,
          environment,
          regions,
          components,
          all_services_in_regions: allServices,
          include_global: includeGlobal,
          severity_threshold: severity,
          notify_enabled: notifyEnabled,
          notify_channels: notifyChannels.length ? notifyChannels : ['in_app'],
          notify_digest: notifyDigest,
          notify_maintenance: notifyMaintenance,
          recipients_text: recipients,
          dependencies,
        }),
      });
      const subBody = await subRes.json().catch(() => ({}));
      if (!subRes.ok) throw new Error(typeof subBody.error === 'string' ? subBody.error : 'Subscription could not be saved');
      await fetch(`${apiUrl}/api/devops/external-status/refresh`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider_id: providerId }),
      }).catch(() => undefined);
      await router.push('/external-status');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not save provider');
    } finally {
      setSaving(false);
    }
  };

  return (
    <DevOpsLayout>
      <Head><title>Add provider - External Status</title></Head>
      <div className="portal-page ext-status">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">External Status</span>
            <h1 className="portal-page__title">Add provider</h1>
            <p className="portal-page__subtitle">Four short steps with a live configuration summary.</p>
          </div>
          <Link className="btn btn-secondary" href="/external-status">Cancel</Link>
        </div>
        {error ? (
          <div className="alert alert-error">
            {error}
            {error.includes('supported status feed') || error.includes('adapter') ? (
              <div className="portal-form-actions">
                <button type="button" className="btn btn-secondary" onClick={() => setIntegrationType('statuspage')}>Choose integration type</button>
              </div>
            ) : null}
          </div>
        ) : null}

        <div className="ext-wizard">
          <form className="portal-surface ext-wizard__main" onSubmit={submit}>
            <p className="access-hint">Step {step} of 4</p>

            {step === 1 ? (
              <fieldset className="form-section">
                <legend className="form-section__title">Choose provider</legend>
                <label className="label">
                  Search providers
                  <input className="input" value={providerSearch} onChange={(event) => setProviderSearch(event.target.value)} placeholder="AWS, Azure, GitHub…" />
                </label>
                <div className="ext-provider-tiles">
                  {filteredProviders.map((tile) => (
                    <button
                      key={tile.id}
                      type="button"
                      className={`ext-provider-tile${providerKind === tile.id ? ' is-selected' : ''}`}
                      onClick={() => setProviderKind(tile.id)}
                    >
                      <strong>{tile.title}</strong>
                      <span>{tile.copy}</span>
                    </button>
                  ))}
                </div>
                <div className="portal-form-grid">
                  <label className="label">
                    Display name
                    <input className="input" value={displayName} onChange={(event) => setDisplayName(event.target.value)} required />
                  </label>
                  <label className="label">
                    Account / subscription
                    <input className="input" value={accountRef} onChange={(event) => setAccountRef(event.target.value)} placeholder="Optional account or subscription id" />
                  </label>
                  <label className="label">
                    Official status URL
                    <input className="input" value={statusURL} onChange={(event) => setStatusURL(event.target.value)} placeholder="https://..." />
                  </label>
                  <label className="label">
                    Integration type
                    <input className="input" value={integrationType} onChange={(event) => setIntegrationType(event.target.value)} />
                  </label>
                </div>
                <p className="access-hint">{coverageNote}</p>
                {statusURL ? <button type="button" className="btn btn-secondary" onClick={() => void detect()}>Detect feed format</button> : null}
                {detection ? (
                  <p className="access-hint">
                    Adapter: {detection.adapter}. Components: {detection.supports_components ? 'yes' : 'no'}. Structured regions: {detection.supports_regions ? 'yes' : 'no'}.
                  </p>
                ) : null}
              </fieldset>
            ) : null}

            {step === 2 ? (
              <fieldset className="form-section">
                <legend className="form-section__title">Select scope</legend>
                <div className="portal-form-grid">
                  <label className="label">
                    Project
                    <select className="input" value={projectId} onChange={(event) => setProjectId(event.target.value)}>
                      <option value="">Space default</option>
                      {projects.map((project) => <option key={project.id} value={project.id}>{project.name}</option>)}
                    </select>
                  </label>
                  <label className="label">
                    Environment
                    <input className="input" value={environment} onChange={(event) => setEnvironment(event.target.value)} placeholder="production" />
                  </label>
                </div>

                {regionOptions.length ? (
                  <div className="ext-region-picker">
                    <div className="ext-region-picker__head">
                      <label className="label">
                        Regions
                        <input className="input" value={regionQuery} onChange={(event) => setRegionQuery(event.target.value)} placeholder="Search by name or code" />
                      </label>
                      <button type="button" className="btn btn-secondary btn-sm" onClick={useConnectedRegions}>Use regions from connected accounts</button>
                    </div>
                    <div className="ext-selected-chips">
                      {regions.map((code) => (
                        <button key={code} type="button" className="ext-selected-chip" onClick={() => toggleValue(regions, code, setRegions)}>
                          {regionLabel(code)} ×
                        </button>
                      ))}
                      {!regions.length ? <span className="access-hint">No regions selected. Avoid selecting every region by default.</span> : null}
                    </div>
                    <div className="ext-option-list">
                      {filteredRegions.map((item) => (
                        <label key={item.code} className="catalog-editor__toggle-label">
                          <input type="checkbox" checked={regions.includes(item.code)} onChange={() => toggleValue(regions, item.code, setRegions)} />
                          <span>{item.name} <small>({item.code})</small></span>
                        </label>
                      ))}
                    </div>
                  </div>
                ) : null}

                {providerKind === 'custom' ? (
                  <div className="ext-region-picker">
                    <p className="form-section__copy">Custom regions (structured codes from the feed)</p>
                    <div className="portal-form-grid">
                      <label className="label">
                        Add region code
                        <input
                          className="input"
                          value={customRegion}
                          onChange={(event) => setCustomRegion(event.target.value)}
                          placeholder="e.g. ap-south-1"
                          onKeyDown={(event) => {
                            if (event.key === 'Enter') {
                              event.preventDefault();
                              addCustomToken(customRegion, regions, setRegions, setCustomRegion);
                            }
                          }}
                        />
                      </label>
                      <div className="portal-form-actions">
                        <button type="button" className="btn btn-secondary btn-sm" onClick={() => addCustomToken(customRegion, regions, setRegions, setCustomRegion)}>Add region</button>
                      </div>
                    </div>
                    <div className="ext-selected-chips">
                      {regions.map((code) => (
                        <button key={code} type="button" className="ext-selected-chip" onClick={() => toggleValue(regions, code, setRegions)}>
                          {regionLabel(code)} ×
                        </button>
                      ))}
                      {!regions.length ? <span className="access-hint">Optional. Leave empty when the feed has no reliable region codes.</span> : null}
                    </div>
                  </div>
                ) : null}

                {componentOptions.length || providerKind === 'custom' ? (
                  <div>
                    <p className="form-section__copy">{providerKind === 'github' ? 'GitHub components' : 'Provider services / components'}</p>
                    {providerKind !== 'github' ? (
                      <label className="catalog-editor__toggle-label">
                        <input type="checkbox" checked={allServices} onChange={(event) => setAllServices(event.target.checked)} />
                        <span>All services in selected regions</span>
                      </label>
                    ) : null}
                    {providerKind === 'custom' ? (
                      <div className="portal-form-grid">
                        <label className="label">
                          Add component / service
                          <input
                            className="input"
                            value={customComponent}
                            onChange={(event) => setCustomComponent(event.target.value)}
                            placeholder="e.g. api, checkout"
                            onKeyDown={(event) => {
                              if (event.key === 'Enter') {
                                event.preventDefault();
                                addCustomToken(customComponent, components, setComponents, setCustomComponent);
                              }
                            }}
                          />
                        </label>
                        <div className="portal-form-actions">
                          <button type="button" className="btn btn-secondary btn-sm" onClick={() => addCustomToken(customComponent, components, setComponents, setCustomComponent)}>Add component</button>
                        </div>
                      </div>
                    ) : null}
                    <div className="ext-selected-chips">
                      {components.map((component) => (
                        <button key={component} type="button" className="ext-selected-chip" onClick={() => toggleValue(components, component, setComponents)}>
                          {componentLabel(component)} ×
                        </button>
                      ))}
                    </div>
                    {componentOptions.length ? (
                      <div className="ext-option-list">
                        {componentOptions.map((component) => (
                          <label key={component} className="catalog-editor__toggle-label">
                            <input type="checkbox" checked={components.includes(component)} onChange={() => toggleValue(components, component, setComponents)} disabled={allServices && providerKind !== 'github'} />
                            <span>{componentLabel(component)}</span>
                          </label>
                        ))}
                      </div>
                    ) : null}
                  </div>
                ) : null}

              <label className="catalog-editor__toggle-label">
                <input type="checkbox" checked={includeGlobal} onChange={(event) => setIncludeGlobal(event.target.checked)} />
                <span>Global service events (separate from regional selections; matched by affected scope)</span>
              </label>
              <div className="portal-form-actions">
                <button type="button" className="btn btn-secondary" onClick={() => void runPreview()}>Preview matching events</button>
              </div>
              {preview ? (
                <div className="ext-review-box">
                  <p><strong>{preview.preview_note || 'These events would match your configuration.'}</strong></p>
                  <p className="access-hint">
                    Sample total {preview.sample_total || 0} · matching shown {(preview.matching_events || []).length} · suppressed {preview.suppressed_count || 0}
                    {preview.supports_regions === false ? ' · Structured region filtering is limited for this feed.' : ''}
                  </p>
                  <ul className="ext-activity">
                    {(preview.matching_events || []).slice(0, 5).map((item: any, index: number) => (
                      <li key={`${item.title}-${index}`}>{item.title} · {item.relevance} · {(item.regions || []).join(', ') || 'region unknown'}</li>
                    ))}
                  </ul>
                </div>
              ) : null}
            </fieldset>
          ) : null}

            {step === 3 ? (
              <fieldset className="form-section">
                <legend className="form-section__title">Map dependencies</legend>
                <label className="label">
                  Search internal services
                  <input className="input" value={serviceQuery} onChange={(event) => setServiceQuery(event.target.value)} placeholder="payments-api, checkout…" />
                </label>
                <div className="ext-option-list">
                  {filteredServices.slice(0, 40).map((service) => {
                    const selected = selectedServices.some((item) => item.name === service.name);
                    return (
                      <label key={service.name} className="catalog-editor__toggle-label">
                        <input
                          type="checkbox"
                          checked={selected}
                          onChange={() => {
                            setSelectedServices((current) => (
                              selected ? current.filter((item) => item.name !== service.name) : [...current, service]
                            ));
                          }}
                        />
                        <span>
                          {service.name}
                          <small className="svc-tree__meta">{service.team || service.owner || 'Owner unknown'}</small>
                        </span>
                      </label>
                    );
                  })}
                  {!filteredServices.length ? <p className="access-hint">No catalogue services for this project yet. You can still continue and map later.</p> : null}
                </div>
              </fieldset>
            ) : null}

            {step === 4 ? (
              <fieldset className="form-section">
                <legend className="form-section__title">Configure alerts</legend>
                <div className="portal-form-grid">
                  <label className="label">
                    Severity threshold
                    <select className="input" value={severity} onChange={(event) => setSeverity(event.target.value)}>
                      <option value="major">Major and above</option>
                      <option value="degraded">Degraded / partial and above</option>
                      <option value="maintenance">Include maintenance</option>
                    </select>
                  </label>
                  <label className="label">
                    Email / chat recipients
                    <input className="input" value={recipients} onChange={(event) => setRecipients(event.target.value)} placeholder="ops@example.com, oncall@example.com" />
                  </label>
                </div>
                <p className="form-section__copy">Channels</p>
                <div className="ext-option-list">
                  {(['in_app', 'email', 'slack', 'teams'] as const).map((channel) => (
                    <label key={channel} className="catalog-editor__toggle-label">
                      <input type="checkbox" checked={notifyChannels.includes(channel)} onChange={() => toggleChannel(channel)} />
                      <span>{channel === 'in_app' ? 'In-app' : channel === 'slack' ? 'Slack / chat' : channel.charAt(0).toUpperCase() + channel.slice(1)}</span>
                    </label>
                  ))}
                </div>
                <label className="catalog-editor__toggle-label">
                  <input type="checkbox" checked={notifyEnabled} onChange={(event) => setNotifyEnabled(event.target.checked)} />
                  <span>Notify on new incidents, severity increases and resolutions</span>
                </label>
                <label className="catalog-editor__toggle-label">
                  <input type="checkbox" checked={notifyMaintenance} onChange={(event) => setNotifyMaintenance(event.target.checked)} />
                  <span>Include maintenance notifications</span>
                </label>
                <label className="catalog-editor__toggle-label">
                  <input type="checkbox" checked={notifyDigest} onChange={(event) => setNotifyDigest(event.target.checked)} />
                  <span>Group routine updates into a digest when enabled</span>
                </label>
                <div className="ext-review-box">
                  <p><strong>You will monitor:</strong> {monitorSummary}</p>
                  <p><strong>You will receive:</strong> {notifyEnabled ? 'new incidents, severity increases and resolutions.' : 'no automated notifications.'}</p>
                  <p><strong>Global events:</strong> {includeGlobal ? 'included for selected services.' : 'excluded.'}</p>
                  <p><strong>Channels:</strong> {notifyChannels.join(', ') || 'in_app'}</p>
                  <p className="access-hint">{coverageNote}</p>
                </div>
              </fieldset>
            ) : null}

            <div className="portal-form-actions">
              {step > 1 ? <button type="button" className="btn btn-secondary" onClick={() => setStep((current) => current - 1)}>Back</button> : null}
              {step < 4 ? <button type="button" className="btn btn-primary" onClick={() => setStep((current) => current + 1)}>Continue</button> : null}
              {step === 4 ? <button type="submit" className="btn btn-primary" disabled={saving}>{saving ? 'Starting…' : 'Start monitoring'}</button> : null}
            </div>
          </form>

          <aside className="portal-surface ext-wizard__summary" aria-label="Configuration summary">
            <h2 className="portal-surface__title">Configuration</h2>
            <dl className="expiry-facts">
              <div><dt>Provider</dt><dd>{displayName}</dd></div>
              <div><dt>Project</dt><dd>{projects.find((item) => String(item.id) === projectId)?.name || 'Space default'}</dd></div>
              <div><dt>Environment</dt><dd>{environment || 'Not set'}</dd></div>
              <div><dt>Regions</dt><dd>{regions.length ? regions.map(regionLabel).join(', ') : (providerKind === 'github' ? 'Components only' : 'None selected')}</dd></div>
              <div><dt>Components</dt><dd>{allServices ? 'All services in selected regions' : (components.map(componentLabel).join(', ') || 'None')}</dd></div>
              <div><dt>Dependencies</dt><dd>{selectedServices.length ? selectedServices.map((item) => item.name).join(', ') : 'None mapped'}</dd></div>
              <div><dt>Global events</dt><dd>{includeGlobal ? 'Included' : 'Excluded'}</dd></div>
              <div><dt>Alerts</dt><dd>{notifyEnabled ? `${severity} · ${notifyChannels.join(', ')}` : 'Off'}</dd></div>
            </dl>
          </aside>
        </div>
      </div>
    </DevOpsLayout>
  );
}
