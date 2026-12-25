import Head from 'next/head';
import Link from 'next/link';
import { useEffect, useState } from 'react';
import { EmptyState } from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import IamFrame from '../../components/IamFrame';
import { useApiUrl } from '../../context/ApiUrlContext';
import { sessionAuthHeaders } from '../../lib/portalAccess';

type Grant = { id: string; roleName?: string; scope?: string; status?: string; accessNumber?: string; grantedAt?: string };

export default function IamPermissionsPage() {
  const apiUrl = useApiUrl();
  const [grants, setGrants] = useState<Grant[]>([]);
  const [error, setError] = useState('');
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    fetch(`${apiUrl}/api/devops/iam/access-grants`, { headers: sessionAuthHeaders() })
      .then(async (res) => {
        const body = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(body?.error || 'Permissions could not be loaded.');
        setGrants(Array.isArray(body?.grants) ? body.grants : []);
      })
      .catch((err: Error) => setError(err.message))
      .finally(() => setLoaded(true));
  }, [apiUrl]);

  return (
    <DevOpsLayout>
      <Head><title>My permissions - IAM</title></Head>
      <IamFrame title="My permissions" lede="Grants appear here after the DevOps team approves and the backend records them.">
        {error ? <div className="alert alert-error" role="alert">{error}</div> : null}
        {grants.length === 0 ? (loaded && !error ? (
          <EmptyState
            title="No access recorded for you yet"
            body="Access appears here after the DevOps team approves your request and it is recorded."
            action={<Link href="/iam/request" className="btn btn-primary">Request access</Link>}
          />
        ) : null) : (
          <div className="portal-surface table-wrap">
            <table>
              <thead><tr><th>Role</th><th>Scope</th><th>Status</th><th>Access request</th><th>Recorded</th></tr></thead>
              <tbody>
                {grants.map((grant) => (
                  <tr key={grant.id}>
                    <td>{grant.roleName || '—'}</td>
                    <td>{grant.scope || '—'}</td>
                    <td>{grant.status || '—'}</td>
                    <td>{grant.accessNumber || '—'}</td>
                    <td>{grant.grantedAt ? new Date(grant.grantedAt).toLocaleString() : '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </IamFrame>
    </DevOpsLayout>
  );
}
