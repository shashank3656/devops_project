import Link from 'next/link';
import { useEffect, useState } from 'react';
import { buildPortalApiUrl, portalFetch, useWorkspaceScope } from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';

const TOKEN_KEY = 'devops_token';

type FreezeRow = {
  id: number;
  environment?: string;
  reason?: string;
  ends_at?: string;
  active?: boolean;
  project_name?: string;
};

function formatEnds(value?: string): string {
  if (!value) return '';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString(undefined, { hour: '2-digit', minute: '2-digit', month: 'short', day: 'numeric' });
}

/** Active deployment freeze banner for Overview / Changes (SHA-53). */
export default function FreezeBanner() {
  const apiUrl = useApiUrl();
  const { scope } = useWorkspaceScope();
  const [freeze, setFreeze] = useState<FreezeRow | null>(null);

  useEffect(() => {
    if (!apiUrl) return;
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    let cancel = false;
    const params = new URLSearchParams();
    if (scope.projectId) params.set('project_id', scope.projectId);
    if (scope.environment) params.set('environment', scope.environment);
    const path = `/api/devops/freezes${params.toString() ? `?${params}` : ''}`;
    portalFetch(buildPortalApiUrl(apiUrl, path), { token, timeoutMs: 12000 })
      .then(async (response) => (response.ok ? response.json() : null))
      .then((body) => {
        if (cancel || !body) return;
        const rows: FreezeRow[] = Array.isArray(body.freezes) ? body.freezes : [];
        const active = rows.find((row) => row.active) || null;
        setFreeze(active);
      })
      .catch(() => {
        if (!cancel) setFreeze(null);
      });
    return () => {
      cancel = true;
    };
  }, [apiUrl, scope.environment, scope.projectId]);

  if (!freeze) return null;
  const env = (freeze.environment || scope.environment || 'this environment').trim();
  const reason = (freeze.reason || 'Deployment freeze').trim();
  const until = formatEnds(freeze.ends_at);

  return (
    <aside className="freeze-banner" role="status">
      <p>
        Deploys frozen in <strong>{env}</strong>
        {until ? <> until {until}</> : null}
        {' · '}
        Reason: {reason}
        {' · '}
        <Link href="/operations/freezes">View</Link>
      </p>
    </aside>
  );
}
