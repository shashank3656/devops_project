export type ExternalProvider = {
  id: number;
  provider_kind: string;
  display_name: string;
  integration_type?: string;
  status_url?: string;
  account_ref?: string;
  include_global?: boolean;
  collection_state: string;
  last_attempt_at?: string | null;
  last_success_at?: string | null;
  last_error?: string;
  coverage_note?: string;
};

export type ExternalSubscription = {
  id: number;
  provider_id: number;
  space_key?: string;
  project_id?: number | null;
  environment?: string;
  regions: string[];
  components: string[];
  all_services_in_regions?: boolean;
  include_global?: boolean;
  severity_threshold?: string;
  notify_enabled?: boolean;
  notify_channels?: string[];
  notify_digest?: boolean;
  notify_maintenance?: boolean;
  recipients_text?: string;
  paused_at?: string | null;
  paused_by?: number | null;
  paused_by_name?: string;
};

export type ExternalIncident = {
  id: number;
  provider_id?: number;
  provider_kind: string;
  provider_name: string;
  title: string;
  status: string;
  impact: string;
  kind: string;
  affected_regions: string[];
  affected_components: string[];
  relevance: string;
  match_reason?: string;
  mapped_service_count: number;
  started_at?: string | null;
  updated_at_source?: string | null;
  resolved_at?: string | null;
  collection_state: string;
  source_url?: string;
  scope_confidence?: string;
};

export type ExternalSummary = {
  relevant_active: number;
  mapped_services_potentially_affected: number;
  upcoming_maintenance: number;
  stale_sources: number;
};

const REGION_LABELS: Record<string, string> = {
  'ap-south-1': 'Mumbai',
  'ap-south-2': 'Hyderabad',
  'ap-southeast-1': 'Singapore',
  'eu-west-1': 'Ireland',
  'us-east-1': 'N. Virginia',
  'us-west-2': 'Oregon',
  centralindia: 'Central India',
  southindia: 'South India',
  eastus: 'East US',
  westeurope: 'West Europe',
};

export function regionLabel(code?: string | null): string {
  const key = (code || '').trim().toLowerCase();
  if (!key) return 'Unknown';
  return REGION_LABELS[key] || code || 'Unknown';
}

export function regionsLabel(regions?: string[]): string {
  if (!regions?.length) return 'Region unknown';
  return regions.map(regionLabel).join(' + ');
}

/** Opaque Statuspage-style IDs (e.g. 57srcl8zcn7c) should not appear as component labels. */
export function isOpaqueComponentId(value?: string | null): boolean {
  const raw = (value || '').trim();
  if (!raw) return false;
  if (/\s/.test(raw) || raw.includes('/') || raw.includes('-') && raw.length > 20) return false;
  return /^[a-z0-9]{8,20}$/i.test(raw);
}

export function readableComponents(components?: string[]): string[] {
  return Array.from(new Set((components || []).map((item) => item.trim()).filter((item) => item && !isOpaqueComponentId(item))));
}

export function incidentScopeLabel(
  regions?: string[],
  options?: { scopeConfidence?: string | null; matchReason?: string | null },
): string {
  if (regions?.length) return regions.map(regionLabel).join(' + ');
  const confidence = (options?.scopeConfidence || '').toLowerCase();
  const reason = (options?.matchReason || '').toLowerCase();
  if (confidence === 'global' || reason.includes('global')) return 'Global';
  if (confidence === 'missing' || confidence === 'ambiguous') return 'Region unknown';
  return 'Region unknown';
}

export function known(value?: string | null): string {
  return (value || '').trim() || 'Unknown';
}

export function ago(value?: string | null): string {
  if (!value) return 'Unknown';
  const when = new Date(value);
  if (Number.isNaN(when.getTime())) return 'Unknown';
  const minutes = Math.max(0, Math.round((Date.now() - when.getTime()) / 60000));
  if (minutes < 1) return 'just now';
  if (minutes === 1) return '1 minute ago';
  if (minutes < 60) return `${minutes} minutes ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 48) return hours === 1 ? '1 hour ago' : `${hours} hours ago`;
  const days = Math.round(hours / 24);
  return days === 1 ? '1 day ago' : `${days} days ago`;
}

export function exactTimestamp(value?: string | null): string {
  if (!value) return '';
  const when = new Date(value);
  if (Number.isNaN(when.getTime())) return '';
  try {
    return new Intl.DateTimeFormat(undefined, {
      dateStyle: 'medium',
      timeStyle: 'short',
      timeZoneName: 'short',
    }).format(when);
  } catch {
    return when.toISOString();
  }
}

export function pausedMonitoringLabel(sub?: ExternalSubscription | null): string {
  if (!sub || sub.notify_enabled !== false) return 'Monitoring active';
  const who = (sub.paused_by_name || '').trim();
  const when = ago(sub.paused_at);
  if (who && sub.paused_at) return `Paused by ${who} · ${when}`;
  if (who) return `Paused by ${who}`;
  if (sub.paused_at) return `Paused · ${when}`;
  return 'Monitoring paused';
}

export function collectionToneClass(state?: string): string {
  switch ((state || '').toLowerCase()) {
    case 'ok':
    case 'current':
      return 'ext-badge--collection';
    case 'stale':
      return 'ext-badge--stale';
    case 'failed':
    case 'not_connected':
      return 'ext-badge--failed';
    default:
      return 'ext-badge--unknown';
  }
}

/** Same rules as backend summary.stale_sources: failed/stale/not_connected, or success older than 15 minutes. */
export function sourceNeedsAttention(provider: Pick<ExternalProvider, 'collection_state' | 'last_success_at'>): boolean {
  const state = (provider.collection_state || '').toLowerCase();
  if (state === 'failed' || state === 'stale' || state === 'not_connected') return true;
  if (!provider.last_success_at) return state !== 'ok' && state !== 'current';
  const when = new Date(provider.last_success_at);
  if (Number.isNaN(when.getTime())) return true;
  return Date.now() - when.getTime() > 15 * 60 * 1000;
}

export function sourceIsCurrent(provider: Pick<ExternalProvider, 'collection_state' | 'last_success_at'>): boolean {
  const state = (provider.collection_state || '').toLowerCase();
  if (state !== 'ok' && state !== 'current') return false;
  return !sourceNeedsAttention(provider);
}

export function providerMark(kind?: string): { initials: string; tone: string } {
  switch ((kind || '').toLowerCase()) {
    case 'aws':
      return { initials: 'AWS', tone: 'aws' };
    case 'azure':
      return { initials: 'Az', tone: 'azure' };
    case 'github':
      return { initials: 'GH', tone: 'github' };
    case 'cloudflare':
      return { initials: 'CF', tone: 'cloudflare' };
    default:
      return { initials: 'FX', tone: 'custom' };
  }
}

export function scopeChips(sub?: ExternalSubscription | null, provider?: ExternalProvider | null, visible = 3): {
  chips: string[];
  remaining: number;
  all: string[];
  coverage: string[];
} {
  if (!sub) return { chips: [], remaining: 0, all: [], coverage: [] };
  const all: string[] = [];
  if (provider?.provider_kind === 'github' || provider?.provider_kind === 'cloudflare') {
    all.push(...readableComponents(sub.components).map(componentLabel));
  } else {
    all.push(...(sub.regions || []).map(regionLabel));
    if (sub.all_services_in_regions) all.push('All services');
    else all.push(...readableComponents(sub.components).map(componentLabel));
  }
  const unique = Array.from(new Set(all.filter(Boolean)));
  const coverage = sub.include_global ? ['Global'] : [];
  if (unique.length <= visible) return { chips: unique, remaining: 0, all: unique, coverage };
  return { chips: unique.slice(0, visible), remaining: unique.length - visible, all: unique, coverage };
}

export function relevanceLabel(value: string): string {
  if (value === 'confirmed_resource_impact') return 'Confirmed resource impact';
  if (value === 'relevant_provider_outage') return 'Relevant provider outage';
  if (value === 'scope_unknown') return 'Scope unknown';
  return 'Not highlighted';
}

export function impactLabel(impact: string): string {
  const key = (impact || '').toLowerCase();
  if (key === 'critical' || key === 'major') return 'Major outage';
  if (key === 'partial_outage' || key === 'partial') return 'Degraded';
  if (key === 'degraded' || key === 'minor') return 'Degraded';
  if (key === 'maintenance') return 'Maintenance';
  if (key === 'none' || key === 'operational' || key === 'resolved') return 'No reported incidents';
  return known(impact);
}

export function impactTone(impact: string, collectionState?: string): string {
  if (collectionState === 'failed' || collectionState === 'stale' || collectionState === 'not_connected') {
    return 'ext-badge--stale';
  }
  const key = (impact || '').toLowerCase();
  if (key === 'critical' || key === 'major') return 'ext-badge--major';
  if (key === 'partial_outage' || key === 'partial' || key === 'degraded' || key === 'minor') return 'ext-badge--partial';
  if (key === 'maintenance') return 'ext-badge--maintenance';
  if (key === 'none' || key === 'operational' || key === 'resolved') return 'ext-badge--ok';
  return 'ext-badge--unknown';
}

export function collectionHealthLabel(state?: string): string {
  switch ((state || '').toLowerCase()) {
    case 'ok':
    case 'current':
      return 'Current';
    case 'stale':
      return 'Stale';
    case 'failed':
      return 'Collection failed';
    case 'not_connected':
      return 'Not connected';
    default:
      return 'Unknown';
  }
}

export type ProviderOperationalTone = 'ok' | 'disruption' | 'maintenance' | 'attention' | 'paused' | 'unknown';

export type ProviderOperationalStatus = {
  tone: ProviderOperationalTone;
  label: string;
  detail: string;
};

export function providerStatusFromIncidents(count: number): string {
  if (count <= 0) return 'No disruption';
  if (count === 1) return '1 relevant outage';
  return `${count} relevant outages`;
}

/** Collection must be healthy before we call a provider green. Failed/stale/not_connected stay Unknown — never Healthy. */
export function providerOperationalStatus(
  provider: Pick<ExternalProvider, 'collection_state'>,
  options?: {
    relevantOutageCount?: number;
    maintenanceCount?: number;
    notifyEnabled?: boolean;
  },
): ProviderOperationalStatus {
  const collection = (provider.collection_state || '').toLowerCase();
  const outages = options?.relevantOutageCount || 0;
  const maintenance = options?.maintenanceCount || 0;
  if (options?.notifyEnabled === false) {
    return {
      tone: 'paused',
      label: 'Paused',
      detail: 'Monitoring is paused for this subscription.',
    };
  }
  if (collection === 'failed' || collection === 'stale' || collection === 'not_connected') {
    return {
      tone: 'attention',
      label: 'Unknown',
      detail: 'Status cannot be confirmed until collection succeeds.',
    };
  }
  if (collection !== 'ok' && collection !== 'current') {
    return {
      tone: 'unknown',
      label: 'Unknown',
      detail: 'Waiting for the first successful collection.',
    };
  }
  if (outages > 0) {
    return {
      tone: 'disruption',
      label: outages === 1 ? 'Major outage' : `${outages} outages`,
      detail: 'Provider-wide status from matching outages. Incident cards show impact in your monitored scope, which can differ.',
    };
  }
  if (maintenance > 0) {
    return {
      tone: 'maintenance',
      label: 'Maintenance',
      detail: 'No outage right now. Scheduled maintenance is listed under Maintenance.',
    };
  }
  return {
    tone: 'ok',
    label: 'No reported incidents',
    detail: 'No matching outage for your selected regions and services.',
  };
}

export function overallExternalStatus(
  providers: ExternalProvider[],
  incidents: ExternalIncident[],
  subscriptions: ExternalSubscription[],
): ProviderOperationalStatus {
  if (!providers.length) {
    return { tone: 'unknown', label: 'No providers yet', detail: 'Add a provider to start monitoring.' };
  }
  const attention = providers.filter((provider) => ['failed', 'stale', 'not_connected'].includes(provider.collection_state)).length;
  const outages = incidents.filter((item) => (
    item.status !== 'resolved'
    && item.kind !== 'maintenance'
    && (item.relevance === 'relevant_provider_outage' || item.relevance === 'confirmed_resource_impact')
  )).length;
  const maintenance = incidents.filter((item) => item.kind === 'maintenance' && item.status !== 'resolved').length;
  const paused = subscriptions.length > 0 && subscriptions.every((item) => item.notify_enabled === false);
  if (paused) {
    return { tone: 'paused', label: 'Monitoring paused', detail: 'All subscriptions are paused.' };
  }
  if (outages > 0) {
    return {
      tone: 'disruption',
      label: outages === 1 ? 'Outage for you' : `${outages} outages for you`,
      detail: 'Open Right now to review matching provider outages.',
    };
  }
  if (attention > 0) {
    return {
      tone: 'attention',
      label: attention === 1 ? '1 feed to fix' : `${attention} feeds to fix`,
      detail: 'Those provider feeds are stale or failed, so their status is not confirmed.',
    };
  }
  if (maintenance > 0) {
    return {
      tone: 'maintenance',
      label: 'Clear · maintenance ahead',
      detail: 'No active outage. Check Maintenance for scheduled work.',
    };
  }
  const connected = providers.some((provider) => provider.collection_state === 'ok' || provider.collection_state === 'current');
  if (!connected) {
    return { tone: 'unknown', label: 'Checking…', detail: 'Waiting for the first successful status check.' };
  }
  return {
    tone: 'ok',
    label: 'All clear',
    detail: 'No matching provider outage for what you monitor.',
  };
}

export function operationalToneClass(tone: ProviderOperationalTone): string {
  switch (tone) {
    case 'ok':
      return 'ext-badge--ok';
    case 'disruption':
      return 'ext-badge--major';
    case 'maintenance':
      return 'ext-badge--maintenance';
    case 'paused':
      return 'ext-badge--neutral';
    case 'attention':
      return 'ext-badge--stale';
    default:
      return 'ext-badge--unknown';
  }
}

export function componentLabel(value?: string): string {
  const raw = (value || '').trim();
  if (!raw) return 'Unknown';
  if (raw.toLowerCase() === 'rds') return 'RDS';
  if (raw.toLowerCase() === 'ec2') return 'EC2';
  if (raw.toLowerCase() === 'eks') return 'EKS';
  if (raw.toLowerCase() === 'aks') return 'AKS';
  if (raw.toLowerCase() === 'git operations') return 'Git operations';
  if (raw.toLowerCase() === 'api requests') return 'API requests';
  return raw;
}

export function componentsSummary(components?: string[], visible = 3): { summary: string; remaining: number; all: string[] } {
  const all = Array.from(new Set((components || []).map((item) => item.trim()).filter(Boolean)));
  const labels = all.map(componentLabel);
  if (!labels.length) return { summary: 'No components', remaining: 0, all: labels };
  if (labels.length <= visible) return { summary: labels.join(', '), remaining: 0, all: labels };
  const shown = labels.slice(0, visible).join(', ');
  const remaining = labels.length - visible;
  return { summary: `${shown} +${remaining}`, remaining, all: labels };
}

export function channelLabel(value?: string): string {
  switch ((value || '').toLowerCase()) {
    case 'in_app':
      return 'In-app notifications';
    case 'email':
      return 'Email';
    case 'slack':
    case 'chat':
      return 'Slack';
    case 'teams':
      return 'Microsoft Teams';
    default:
      return known(value);
  }
}

export function channelsLabel(channels?: string[]): string {
  if (!channels?.length) return 'In-app notifications';
  return channels.map(channelLabel).join(', ');
}

export function integrationLabel(value?: string): string {
  switch ((value || '').toLowerCase()) {
    case 'public_feed':
      return 'Public status feed';
    case 'statuspage':
    case 'statuspage_v2':
      return 'Statuspage API';
    case 'service_health_webhook':
      return 'Service Health webhook';
    case 'eventbridge':
    case 'account_health':
      return 'Account health events';
    case 'rss_atom':
      return 'RSS / Atom feed';
    case 'json_incidents':
      return 'JSON incident feed';
    case 'custom':
      return 'Custom feed';
    case 'public_status':
      return 'Public status page';
    default:
      return known(value);
  }
}

export function severityThresholdLabel(value?: string): string {
  switch ((value || '').toLowerCase()) {
    case 'major':
      return 'Major outage and above';
    case 'degraded':
      return 'Degraded performance or worse';
    case 'minor':
      return 'Minor / informational and above';
    case 'maintenance':
      return 'Degraded performance or worse';
    default:
      return known(value);
  }
}

export function providerKindLabel(value?: string): string {
  switch ((value || '').toLowerCase()) {
    case 'aws':
      return 'AWS';
    case 'azure':
      return 'Azure';
    case 'github':
      return 'GitHub';
    case 'cloudflare':
      return 'Cloudflare';
    case 'custom':
      return 'Custom provider';
    default:
      return known(value);
  }
}

export function scopeSummary(subscriptions: ExternalSubscription[], providers: ExternalProvider[]): string {
  const env = subscriptions.map((item) => item.environment).find(Boolean) || '';
  const regions = Array.from(new Set(subscriptions.flatMap((item) => item.regions || [])));
  const components = Array.from(new Set(subscriptions.flatMap((item) => item.components || [])));
  const kinds = Array.from(new Set(providers.map((item) => item.display_name || item.provider_kind)));
  const parts: string[] = [];
  if (env) parts.push(env.charAt(0).toUpperCase() + env.slice(1));
  if (regions.length) {
    const providerName = providers.find((item) => item.provider_kind === 'aws' || item.provider_kind === 'azure')?.display_name
      || (providers[0]?.display_name || 'Provider');
    parts.push(`${providerName.split(' ')[0]} ${regionsLabel(regions)}`);
  }
  if (components.length) {
    parts.push(componentsSummary(components).summary);
  } else if (kinds.length) {
    parts.push(kinds.slice(0, 2).join(' · '));
  }
  return parts.filter(Boolean).join(' · ') || 'No monitored scope yet';
}

export function monitoredScopeLabel(sub?: ExternalSubscription | null, provider?: ExternalProvider | null): string {
  if (!sub) return 'No monitored scope';
  const componentOnly = provider?.provider_kind === 'github' || provider?.provider_kind === 'cloudflare';
  const regionPart = sub.regions?.length ? `${sub.regions.length} region${sub.regions.length === 1 ? '' : 's'}` : (componentOnly ? '' : '0 regions');
  const servicePart = sub.all_services_in_regions
    ? 'all services'
    : `${sub.components?.length || 0} service${(sub.components?.length || 0) === 1 ? '' : 's'}`;
  if (componentOnly) {
    return componentsSummary(sub.components).summary;
  }
  return [regionPart, servicePart].filter(Boolean).join(' · ');
}

export function canManageExternalStatus(): boolean {
  if (typeof window === 'undefined') return false;
  try {
    const raw = localStorage.getItem('devops_user');
    const user = raw ? (JSON.parse(raw) as { role?: string; devops_profile?: { is_manager?: boolean } }) : null;
    return user?.role === 'admin' || Boolean(user?.devops_profile?.is_manager);
  } catch {
    return false;
  }
}
