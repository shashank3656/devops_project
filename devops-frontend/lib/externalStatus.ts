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

export function relevanceLabel(value: string): string {
  if (value === 'confirmed_resource_impact') return 'Confirmed resource impact';
  if (value === 'relevant_provider_outage') return 'Relevant provider outage';
  if (value === 'scope_unknown') return 'Scope unknown';
  return 'Not highlighted';
}

export function impactLabel(impact: string): string {
  const key = (impact || '').toLowerCase();
  if (key === 'critical' || key === 'major') return 'Major outage';
  if (key === 'partial_outage' || key === 'partial') return 'Partial outage';
  if (key === 'degraded' || key === 'minor') return 'Degraded performance';
  if (key === 'maintenance') return 'Maintenance';
  if (key === 'none' || key === 'operational' || key === 'resolved') return 'Resolved';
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

export function providerStatusFromIncidents(count: number): string {
  if (count <= 0) return 'No reported incidents';
  if (count === 1) return '1 relevant incident';
  return `${count} relevant incidents`;
}

export function componentLabel(value?: string): string {
  const raw = (value || '').trim();
  if (!raw) return 'Unknown';
  if (raw.toLowerCase() === 'rds') return 'RDS';
  if (raw.toLowerCase() === 'ec2') return 'EC2';
  if (raw.toLowerCase() === 'eks') return 'EKS';
  if (raw.toLowerCase() === 'aks') return 'AKS';
  return raw;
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
    parts.push(components.slice(0, 3).map(componentLabel).join(', '));
  } else if (kinds.length) {
    parts.push(kinds.slice(0, 2).join(' · '));
  }
  return parts.filter(Boolean).join(' · ') || 'No monitored scope yet';
}

export function monitoredScopeLabel(sub?: ExternalSubscription | null, provider?: ExternalProvider | null): string {
  if (!sub) return 'No monitored scope';
  const regionPart = sub.regions?.length ? `${sub.regions.length} region${sub.regions.length === 1 ? '' : 's'}` : (provider?.provider_kind === 'github' ? '' : '0 regions');
  const servicePart = sub.all_services_in_regions
    ? 'all services'
    : `${sub.components?.length || 0} service${(sub.components?.length || 0) === 1 ? '' : 's'}`;
  if (provider?.provider_kind === 'github') {
    return `${sub.components?.length || 0} component${(sub.components?.length || 0) === 1 ? '' : 's'}`;
  }
  return [regionPart, servicePart].filter(Boolean).join(' · ');
}
