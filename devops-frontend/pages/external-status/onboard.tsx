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
type NotifySettings = {
  email_enabled?: boolean;
  slack_enabled?: boolean;
  slack_configured?: boolean;
  teams_enabled?: boolean;
  teams_configured?: boolean;
};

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
const PROVIDER_TILES = [
  { id: 'aws', title: 'AWS', copy: 'Health events and public regional feeds' },
  { id: 'azure', title: 'Azure', copy: 'Service Health webhook with public fallback' },
  { id: 'github', title: 'GitHub', copy: 'Official Status API components' },
  { id: 'cloudflare', title: 'Cloudflare', copy: 'Official Status API products and PoP regions' },
  { id: 'custom', title: 'Custom provider', copy: 'Statuspage-compatible API or documented feed' },
];
const SEVERITY_OPTIONS = [
  { value: 'major', label: 'Major outage and above' },
  { value: 'degraded', label: 'Degraded performance or worse' },
  { value: 'minor', label: 'Minor / informational and above' },
];

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

function parseRecipientEmails(raw: string): string[] {
  return raw
    .split(/[,;\s]+/)
    .map((part) => part.trim().toLowerCase())
    .filter((part) => part.length > 0);
}

function severityLabel(value: string): string {
  return SEVERITY_OPTIONS.find((item) => item.value === value)?.label || value;
}

function channelLabel(value: string): string {
  switch (value) {
    case 'in_app':
      return 'In-app notifications';
    case 'email':
      return 'Email';
    case 'slack':
      return 'Slack';
    case 'teams':
      return 'Microsoft Teams';
    default:
      return value;
  }
}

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
  const [globalOnlyConfirmed, setGlobalOnlyConfirmed] = useState(false);
  const [projectId, setProjectId] = useState('');
  const [environment, setEnvironment] = useState('');
  const [projectEnvs, setProjectEnvs] = useState<string[]>([]);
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
  const [useInheritedEmail, setUseInheritedEmail] = useState(false);
  const [slackDestination, setSlackDestination] = useState('');
  const [teamsDestination, setTeamsDestination] = useState('');
  const [notifySettings, setNotifySettings] = useState<NotifySettings>({});
  const [projects, setProjects] = useState<ProjectOption[]>([]);
  const [detection, setDetection] = useState<any>(null);
  const [preview, setPreview] = useState<any>(null);
  const [coverageNote, setCoverageNote] = useState('');
  const [customRegion, setCustomRegion] = useState('');
  const [customComponent, setCustomComponent] = useState('');
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);

  const needsRegionalScope = providerKind === 'aws' || providerKind === 'azure';
  const selectedProject = projects.find((item) => String(item.id) === projectId);
  const environmentOptions = projectEnvs.length
    ? projectEnvs
    : (selectedProject?.environments || []);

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
          environments: Array.isArray(item.environments) ? item.environments.map((value: unknown) => String(value)).filter(Boolean) : [],
        })).filter((item: ProjectOption) => item.id > 0));
      })
      .catch(() => undefined);
    fetch(`${apiUrl}/api/devops/notification-settings`, { headers: { Authorization: `Bearer ${token}` } })
      .then((res) => res.json().catch(() => ({})))
      .then((body) => {
        const settings = body?.settings || {};
        setNotifySettings({
          email_enabled: Boolean(settings.email_enabled),
          slack_enabled: Boolean(settings.slack_enabled),
          slack_configured: Boolean(settings.slack_configured),
          teams_enabled: Boolean(settings.teams_enabled),
          teams_configured: Boolean(settings.teams_configured),
        });
      })
      .catch(() => undefined);
  }, [apiUrl]);

  useEffect(() => {
    if (scope.projectId && !projectId) setProjectId(String(scope.projectId));
    if (scope.environment && !environment) setEnvironment(scope.environment);
  }, [environment, projectId, scope.environment, scope.projectId]);

  useEffect(() => {
    if (!projectId) {
      setProjectEnvs([]);
      return;
    }
    const token = localStorage.getItem(TOKEN_KEY);
    const fromProject = selectedProject?.environments || [];
    if (!token) {
      setProjectEnvs(fromProject);
      return;
    }
    const params = new URLSearchParams({ project_id: projectId });
    fetch(`${apiUrl}/api/devops/environment-catalog?${params}`, { headers: { Authorization: `Bearer ${token}` } })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => {
        const names = Array.isArray(data?.environments)
          ? data.environments.map((row: { name?: string }) => String(row?.name || '').trim()).filter(Boolean)
          : [];
        setProjectEnvs(names.length ? names : fromProject);
      })
      .catch(() => setProjectEnvs(fromProject));
  }, [apiUrl, projectId, selectedProject?.environments]);

  useEffect(() => {
    if (!environment) return;
    if (environmentOptions.length && !environmentOptions.includes(environment)) {
      setEnvironment('');
    }
  }, [environment, environmentOptions]);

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
    setGlobalOnlyConfirmed(false);
    if (providerKind === 'github') {
      setDisplayName('GitHub Status');
      setIntegrationType('statuspage');
      setStatusURL('https://www.githubstatus.com/api/v2/summary.json');
      setCoverageNote('GitHub Status API exposes incidents, components, and maintenance. Filter by component identifiers.');
      setComponents(['Actions', 'Git Operations', 'API Requests']);
      setRegions([]);
    } else if (providerKind === 'cloudflare') {
      setDisplayName('Cloudflare Status');
      setIntegrationType('statuspage');
      setStatusURL('https://www.cloudflarestatus.com/api/v2/summary.json');
      setCoverageNote('Cloudflare Status API exposes product components, PoP region groups, incidents, and maintenance. Filter by the products or regions you care about.');
      setComponents(['CDN/Cache', 'Authoritative DNS', 'Workers', 'Asia']);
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

  useEffect(() => {
    if (!notifyChannels.includes('slack')) setSlackDestination('');
    else if (!slackDestination && notifySettings.slack_configured && notifySettings.slack_enabled) {
      setSlackDestination('ops_slack');
    }
    if (!notifyChannels.includes('teams')) setTeamsDestination('');
    else if (!teamsDestination && notifySettings.teams_configured && notifySettings.teams_enabled) {
      setTeamsDestination('ops_teams');
    }
  }, [notifyChannels, notifySettings, slackDestination, teamsDestination]);

  const regionOptions = providerKind === 'azure' ? AZURE_REGIONS : providerKind === 'aws' ? AWS_REGIONS : [];
  const componentOptions = providerKind === 'github'
    ? GITHUB_COMPONENTS
    : providerKind === 'cloudflare'
      ? CLOUDFLARE_COMPONENTS
      : providerKind === 'aws'
        ? ['ec2', 'rds', 'eks', 's3', 'lambda']
        : providerKind === 'azure'
          ? ['aks', 'storage', 'appservice', 'sql']
          : [];
  const isComponentProvider = providerKind === 'github' || providerKind === 'cloudflare';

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

  const isGlobalOnly = needsRegionalScope && regions.length === 0 && includeGlobal;
  const scopeValid = !needsRegionalScope || regions.length > 0 || (includeGlobal && globalOnlyConfirmed);

  const recipientEmails = useMemo(() => parseRecipientEmails(recipients), [recipients]);
  const invalidRecipients = recipientEmails.filter((email) => !EMAIL_PATTERN.test(email));
  const emailSelected = notifyChannels.includes('email');
  const slackSelected = notifyChannels.includes('slack');
  const teamsSelected = notifyChannels.includes('teams');
  const emailDestinationOk = !notifyEnabled || !emailSelected
    || recipientEmails.length > 0
    || (useInheritedEmail && Boolean(notifySettings.email_enabled));
  const slackDestinationOk = !notifyEnabled || !slackSelected || slackDestination === 'ops_slack';
  const teamsDestinationOk = !notifyEnabled || !teamsSelected || teamsDestination === 'ops_teams';
  const notifyValid = !notifyEnabled
    || (
      notifyChannels.length > 0
      && emailDestinationOk
      && slackDestinationOk
      && teamsDestinationOk
      && invalidRecipients.length === 0
    );

  const scopeError = useMemo(() => {
    if (!needsRegionalScope) return '';
    if (regions.length > 0) return '';
    if (!includeGlobal) {
      return 'Select at least one region, or enable global events and confirm global-only monitoring.';
    }
    if (!globalOnlyConfirmed) {
      return 'No regions are selected. Confirm global-only monitoring, or choose at least one region.';
    }
    return '';
  }, [globalOnlyConfirmed, includeGlobal, needsRegionalScope, regions.length]);

  const notifyError = useMemo(() => {
    if (!notifyEnabled) return '';
    if (!notifyChannels.length) return 'Choose at least one notification channel, or turn notifications off.';
    if (emailSelected) {
      if (invalidRecipients.length) return 'Enter valid email addresses, separated by commas.';
      if (!recipientEmails.length && !useInheritedEmail) {
        return 'Add email recipients, or choose the inherited project notification destination.';
      }
      if (useInheritedEmail && !notifySettings.email_enabled) {
        return 'Inherited email delivery is unavailable until email is enabled in notification settings.';
      }
    }
    if (slackSelected && slackDestination !== 'ops_slack') {
      return notifySettings.slack_configured && notifySettings.slack_enabled
        ? 'Choose the connected Slack channel destination.'
        : 'Slack is not connected. Open Notification settings to connect Slack, or remove the Slack channel.';
    }
    if (teamsSelected && teamsDestination !== 'ops_teams') {
      return notifySettings.teams_configured && notifySettings.teams_enabled
        ? 'Choose the connected Teams channel destination.'
        : 'Teams is not connected. Open Notification settings to connect Teams, or remove the Teams channel.';
    }
    return '';
  }, [
    emailSelected,
    invalidRecipients.length,
    notifyChannels.length,
    notifyEnabled,
    notifySettings.email_enabled,
    notifySettings.slack_configured,
    notifySettings.slack_enabled,
    notifySettings.teams_configured,
    notifySettings.teams_enabled,
    recipientEmails.length,
    slackDestination,
    slackSelected,
    teamsDestination,
    teamsSelected,
    useInheritedEmail,
  ]);

  const canStartMonitoring = scopeValid && notifyValid && !saving;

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
    if (scopeError) {
      setError(scopeError);
      return;
    }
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
    setGlobalOnlyConfirmed(false);
  };

  const goNext = () => {
    if (step === 2 && scopeError) {
      setError(scopeError);
      return;
    }
    setError('');
    setStep((current) => current + 1);
  };

  const monitorSummary = useMemo(() => {
    const serviceNames = allServices
      ? 'all services in selected regions'
      : (components.length ? components.map(componentLabel).join(' and ') : 'selected components');
    const regionNames = regions.length
      ? regions.map(regionLabel).join(' and ')
      : (isGlobalOnly ? 'global events only' : 'no regional scope');
    if (providerKind === 'github' || providerKind === 'cloudflare') {
      return `${displayName.split(' ')[0]} ${components.map(componentLabel).join(' and ') || 'components'}.`;
    }
    return `${displayName.split(' ')[0]} ${serviceNames} in ${regionNames}.`;
  }, [allServices, components, displayName, isGlobalOnly, providerKind, regions]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    if (scopeError) {
      setError(scopeError);
      setStep(2);
      return;
    }
    if (notifyError) {
      setError(notifyError);
      setStep(4);
      return;
    }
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
          global_only_confirmed: isGlobalOnly && globalOnlyConfirmed,
          severity_threshold: severity === 'maintenance' ? 'degraded' : severity,
          notify_enabled: notifyEnabled,
          notify_channels: notifyChannels.length ? notifyChannels : ['in_app'],
          notify_digest: notifyDigest,
          notify_maintenance: notifyMaintenance,
          recipients_text: emailSelected && !useInheritedEmail ? recipients.trim() : '',
          use_inherited_email: emailSelected && useInheritedEmail,
          slack_destination: slackSelected ? slackDestination : '',
          teams_destination: teamsSelected ? teamsDestination : '',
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
                    <select
                      className="input"
                      value={projectId}
                      onChange={(event) => {
                        setProjectId(event.target.value);
                        setEnvironment('');
                        setSelectedServices([]);
                      }}
                    >
                      <option value="">Space default</option>
                      {projects.map((project) => <option key={project.id} value={project.id}>{project.name}</option>)}
                    </select>
                  </label>
                  <label className="label">
                    Environment
                    <select
                      className="input"
                      value={environment}
                      onChange={(event) => setEnvironment(event.target.value)}
                      disabled={!projectId}
                    >
                      <option value="">All environments</option>
                      {environmentOptions.map((env) => (
                        <option key={env} value={env}>{env}</option>
                      ))}
                    </select>
                  </label>
                </div>
                {!projectId ? (
                  <p className="access-hint">Choose a project to load its environments (`prod`, `dev`, `uat`, …).</p>
                ) : !environmentOptions.length ? (
                  <p className="access-hint">This project has no environments configured yet. All environments remains available.</p>
                ) : null}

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
                        <button key={code} type="button" className="ext-selected-chip" onClick={() => { toggleValue(regions, code, setRegions); setGlobalOnlyConfirmed(false); }}>
                          {regionLabel(code)} ×
                        </button>
                      ))}
                      {!regions.length ? <span className="access-hint">No regions selected. Choose regions, or confirm global-only monitoring below.</span> : null}
                    </div>
                    <div className="ext-option-list">
                      {filteredRegions.map((item) => (
                        <label key={item.code} className="catalog-editor__toggle-label">
                          <input
                            type="checkbox"
                            checked={regions.includes(item.code)}
                            onChange={() => {
                              toggleValue(regions, item.code, setRegions);
                              setGlobalOnlyConfirmed(false);
                            }}
                          />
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
                    <p className="form-section__copy">
                      {providerKind === 'github'
                        ? 'GitHub components'
                        : providerKind === 'cloudflare'
                          ? 'Cloudflare products and region groups'
                          : 'Provider services / components'}
                    </p>
                    {!isComponentProvider ? (
                      <label className="catalog-editor__toggle-label">
                        <input type="checkbox" checked={allServices} onChange={(event) => setAllServices(event.target.checked)} />
                        <span>All services in selected regions</span>
                      </label>
                    ) : null}
                    {providerKind === 'custom' || providerKind === 'cloudflare' ? (
                      <div className="portal-form-grid">
                        <label className="label">
                          Add component / service
                          <input
                            className="input"
                            value={customComponent}
                            onChange={(event) => setCustomComponent(event.target.value)}
                            placeholder={providerKind === 'cloudflare' ? 'e.g. R2, Bangalore, India - (BLR)' : 'e.g. api, checkout'}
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
                            <input type="checkbox" checked={components.includes(component)} onChange={() => toggleValue(components, component, setComponents)} disabled={allServices && !isComponentProvider} />
                            <span>{componentLabel(component)}</span>
                          </label>
                        ))}
                      </div>
                    ) : null}
                  </div>
                ) : null}

                <label className="catalog-editor__toggle-label">
                  <input
                    type="checkbox"
                    checked={includeGlobal}
                    onChange={(event) => {
                      setIncludeGlobal(event.target.checked);
                      if (!event.target.checked) setGlobalOnlyConfirmed(false);
                    }}
                  />
                  <span>Include global service events (matched by affected scope, separate from regional selections)</span>
                </label>
                {isGlobalOnly ? (
                  <label className="catalog-editor__toggle-label">
                    <input type="checkbox" checked={globalOnlyConfirmed} onChange={(event) => setGlobalOnlyConfirmed(event.target.checked)} />
                    <span>Confirm global-only monitoring — no regions selected; only global events will match</span>
                  </label>
                ) : null}
                {scopeError ? <p className="access-hint ext-text--warn">{scopeError}</p> : null}
                <div className="portal-form-actions">
                  <button type="button" className="btn btn-secondary" onClick={() => void runPreview()} disabled={Boolean(scopeError)}>Preview matching events</button>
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
                    Incident severity threshold
                    <select className="input" value={severity} onChange={(event) => setSeverity(event.target.value)}>
                      {SEVERITY_OPTIONS.map((option) => (
                        <option key={option.value} value={option.value}>{option.label}</option>
                      ))}
                    </select>
                  </label>
                </div>
                <p className="access-hint">Severity applies to incident impact only. Maintenance is a separate event type below.</p>

                <p className="form-section__copy">Channels</p>
                <div className="ext-option-list">
                  <label className="catalog-editor__toggle-label">
                    <input type="checkbox" checked={notifyChannels.includes('in_app')} onChange={() => toggleChannel('in_app')} />
                    <span>In-app notifications</span>
                  </label>
                  <label className="catalog-editor__toggle-label">
                    <input type="checkbox" checked={emailSelected} onChange={() => toggleChannel('email')} />
                    <span>Email</span>
                  </label>
                  <label className="catalog-editor__toggle-label">
                    <input type="checkbox" checked={slackSelected} onChange={() => toggleChannel('slack')} />
                    <span>Slack</span>
                  </label>
                  <label className="catalog-editor__toggle-label">
                    <input type="checkbox" checked={teamsSelected} onChange={() => toggleChannel('teams')} />
                    <span>Microsoft Teams</span>
                  </label>
                </div>

                {emailSelected ? (
                  <div className="ext-review-box">
                    <p className="form-section__copy">Email destination</p>
                    <label className="catalog-editor__toggle-label">
                      <input
                        type="radio"
                        name="email-destination"
                        checked={!useInheritedEmail}
                        onChange={() => setUseInheritedEmail(false)}
                      />
                      <span>Send to specific recipients</span>
                    </label>
                    {!useInheritedEmail ? (
                      <label className="label">
                        Recipients
                        <input
                          className="input"
                          value={recipients}
                          onChange={(event) => setRecipients(event.target.value)}
                          placeholder="ops@example.com, oncall@example.com"
                          required={!useInheritedEmail}
                        />
                      </label>
                    ) : null}
                    <label className="catalog-editor__toggle-label">
                      <input
                        type="radio"
                        name="email-destination"
                        checked={useInheritedEmail}
                        onChange={() => setUseInheritedEmail(true)}
                        disabled={!notifySettings.email_enabled}
                      />
                      <span>
                        Use inherited project notification recipients
                        {notifySettings.email_enabled
                          ? ' (email delivery enabled in Notification settings)'
                          : ' — unavailable until email is enabled in Notification settings'}
                      </span>
                    </label>
                  </div>
                ) : null}

                {slackSelected ? (
                  <label className="label">
                    Slack destination
                    <select className="input" value={slackDestination} onChange={(event) => setSlackDestination(event.target.value)}>
                      <option value="">Choose a connected Slack destination</option>
                      {notifySettings.slack_configured && notifySettings.slack_enabled ? (
                        <option value="ops_slack">Ops notification Slack webhook (connected)</option>
                      ) : null}
                    </select>
                  </label>
                ) : null}
                {slackSelected && !(notifySettings.slack_configured && notifySettings.slack_enabled) ? (
                  <p className="access-hint">
                    No Slack webhook is connected.{' '}
                    <Link href="/notification-settings">Open Notification settings</Link>
                  </p>
                ) : null}

                {teamsSelected ? (
                  <label className="label">
                    Teams destination
                    <select className="input" value={teamsDestination} onChange={(event) => setTeamsDestination(event.target.value)}>
                      <option value="">Choose a connected Teams destination</option>
                      {notifySettings.teams_configured && notifySettings.teams_enabled ? (
                        <option value="ops_teams">Ops notification Teams webhook (connected)</option>
                      ) : null}
                    </select>
                  </label>
                ) : null}
                {teamsSelected && !(notifySettings.teams_configured && notifySettings.teams_enabled) ? (
                  <p className="access-hint">
                    No Teams webhook is connected.{' '}
                    <Link href="/notification-settings">Open Notification settings</Link>
                  </p>
                ) : null}

                <label className="catalog-editor__toggle-label">
                  <input type="checkbox" checked={notifyEnabled} onChange={(event) => setNotifyEnabled(event.target.checked)} />
                  <span>Notify on new incidents, severity increases and resolutions</span>
                </label>
                <label className="catalog-editor__toggle-label">
                  <input type="checkbox" checked={notifyMaintenance} onChange={(event) => setNotifyMaintenance(event.target.checked)} />
                  <span>Also notify for maintenance events</span>
                </label>
                <label className="catalog-editor__toggle-label">
                  <input type="checkbox" checked={notifyDigest} onChange={(event) => setNotifyDigest(event.target.checked)} />
                  <span>Group routine updates into a digest when enabled</span>
                </label>
                {notifyError ? <p className="access-hint ext-text--warn">{notifyError}</p> : null}
                <div className="ext-review-box">
                  <p><strong>You will monitor:</strong> {monitorSummary}</p>
                  <p><strong>You will receive:</strong> {notifyEnabled ? `${severityLabel(severity)}${notifyMaintenance ? '; maintenance events included' : '; maintenance events excluded'}.` : 'no automated notifications.'}</p>
                  <p><strong>Global events:</strong> {includeGlobal ? (isGlobalOnly ? 'global-only monitoring.' : 'included with selected regions.') : 'excluded.'}</p>
                  <p><strong>Channels:</strong> {notifyChannels.map(channelLabel).join(', ') || 'None'}</p>
                  <p className="access-hint">{coverageNote}</p>
                </div>
              </fieldset>
            ) : null}

            <div className="portal-form-actions">
              {step > 1 ? <button type="button" className="btn btn-secondary" onClick={() => setStep((current) => current - 1)}>Back</button> : null}
              {step < 4 ? (
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={goNext}
                  disabled={step === 2 && !scopeValid}
                >
                  Continue
                </button>
              ) : null}
              {step === 4 ? (
                <button type="submit" className="btn btn-primary" disabled={!canStartMonitoring}>
                  {saving ? 'Starting…' : 'Start monitoring'}
                </button>
              ) : null}
            </div>
          </form>

          <aside className="portal-surface ext-wizard__summary" aria-label="Configuration summary">
            <h2 className="portal-surface__title">Configuration</h2>
            <dl className="expiry-facts">
              <div><dt>Provider</dt><dd>{displayName}</dd></div>
              <div><dt>Project</dt><dd>{selectedProject?.name || 'Space default'}</dd></div>
              <div><dt>Environment</dt><dd>{environment || 'All environments'}</dd></div>
              <div><dt>Regions</dt><dd>{regions.length ? regions.map(regionLabel).join(', ') : (isComponentProvider ? 'Components only' : (isGlobalOnly && globalOnlyConfirmed ? 'Global only' : 'None selected'))}</dd></div>
              <div><dt>Components</dt><dd>{allServices ? 'All services in selected regions' : (components.map(componentLabel).join(', ') || 'None')}</dd></div>
              <div><dt>Dependencies</dt><dd>{selectedServices.length ? selectedServices.map((item) => item.name).join(', ') : 'None mapped'}</dd></div>
              <div><dt>Global events</dt><dd>{includeGlobal ? 'Included' : 'Excluded'}</dd></div>
              <div><dt>Alerts</dt><dd>{notifyEnabled ? `${severityLabel(severity)} · ${notifyChannels.map(channelLabel).join(', ')}` : 'Off'}</dd></div>
            </dl>
          </aside>
        </div>
      </div>
    </DevOpsLayout>
  );
}
