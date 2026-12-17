export type DeploymentFreeze = {
  id: number;
  project_id?: number | null;
  project_name?: string;
  environment?: string;
  reason?: string;
  starts_at?: string;
  ends_at?: string;
  created_by?: number | null;
  created_by_name?: string;
  services?: string;
  active?: boolean;
  upcoming?: boolean;
  past?: boolean;
};

function normalizeEnv(value: string | undefined): string {
  return (value || '').trim().toLowerCase();
}

export function freezeEnvMatches(freezeEnv: string | undefined, scopeEnv: string | undefined): boolean {
  const wanted = normalizeEnv(scopeEnv);
  if (!wanted) return true;
  const actual = normalizeEnv(freezeEnv);
  if (!actual) return true;
  if (wanted === 'prod' || wanted === 'production') return actual.startsWith('prod');
  return actual === wanted;
}

export function freezeMatchesScope(
  freeze: DeploymentFreeze,
  scope: { projectId?: string; environment?: string; service?: string },
): boolean {
  const projectId = Number(scope.projectId || 0);
  if (projectId > 0 && freeze.project_id && freeze.project_id > 0 && freeze.project_id !== projectId) {
    return false;
  }
  if (!freezeEnvMatches(freeze.environment, scope.environment)) return false;
  const service = (scope.service || '').trim().toLowerCase();
  if (!service) return true;
  const coverage = (freeze.services || '').trim().toLowerCase();
  if (!coverage || coverage === 'all services') return true;
  return coverage === service || coverage.split(',').map((part) => part.trim()).includes(service);
}

export function windowsOverlap(
  startA?: string | null,
  endA?: string | null,
  startB?: string | null,
  endB?: string | null,
): boolean {
  if (!startA || !startB) return false;
  const aStart = new Date(startA).getTime();
  const bStart = new Date(startB).getTime();
  if (Number.isNaN(aStart) || Number.isNaN(bStart)) return false;
  const aEnd = endA ? new Date(endA).getTime() : aStart + 60 * 60 * 1000;
  const bEnd = endB ? new Date(endB).getTime() : bStart + 60 * 60 * 1000;
  if (Number.isNaN(aEnd) || Number.isNaN(bEnd)) return false;
  return aStart < bEnd && bStart < aEnd;
}

export function changeIsFrozen(
  change: {
    project_id?: number;
    environment?: string;
    service?: string;
    cab_window_start?: string | null;
    cab_window_end?: string | null;
  },
  freezes: DeploymentFreeze[],
): boolean {
  const windowStart = change.cab_window_start;
  if (!windowStart) return false;
  return freezes.some((freeze) => {
    if (!freezeMatchesScope(freeze, {
      projectId: change.project_id ? String(change.project_id) : '',
      environment: change.environment,
      service: change.service,
    })) {
      return false;
    }
    return windowsOverlap(windowStart, change.cab_window_end, freeze.starts_at, freeze.ends_at);
  });
}

export function formatFreezeUntil(endsAt?: string): string {
  if (!endsAt) return 'unknown';
  const date = new Date(endsAt);
  if (Number.isNaN(date.getTime())) return endsAt;
  return date.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function freezeBannerText(freeze: DeploymentFreeze): string {
  const env = (freeze.environment || 'production').trim() || 'production';
  const until = formatFreezeUntil(freeze.ends_at);
  const reason = (freeze.reason || 'Deployment freeze').trim() || 'Deployment freeze';
  return `Deploys frozen in ${env} until ${until} · Reason: ${reason}`;
}
