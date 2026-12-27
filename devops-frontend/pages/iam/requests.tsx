import Head from 'next/head';
import Link from 'next/link';
import { useEffect, useState } from 'react';
import { EmptyState } from '@infragate/ui';
import AccessMessages, { messagesOf, type AccessMessage } from '../../components/AccessMessages';
import DevOpsLayout from '../../components/DevOpsLayout';
import IamFrame from '../../components/IamFrame';
import { useApiUrl } from '../../context/ApiUrlContext';
import { sessionAuthHeaders } from '../../lib/portalAccess';

type AccessRequest = {
  id: string;
  status: string;
  accessNumber?: string;
  provisionFile?: string;
  provisionUrl?: string;
  createdAt?: string;
  timeline?: AccessMessage[];
  evaluation?: { roleName?: string; risk?: string; normalizedScope?: string };
};

export default function IamRequestsPage() {
  const apiUrl = useApiUrl();
  const [items, setItems] = useState<AccessRequest[]>([]);
  const [error, setError] = useState('');
  const [loaded, setLoaded] = useState(false);

  async function load() {
    const response = await fetch(`${apiUrl}/api/devops/iam/access-requests`, { headers: sessionAuthHeaders() });
    const body = await response.json().catch(() => ({}));
    if (!response.ok) {
      setError(body?.error || 'Requests could not be loaded.');
      return;
    }
    setItems(Array.isArray(body?.requests) ? body.requests : []);
  }

  useEffect(() => { void load().finally(() => setLoaded(true)); }, [apiUrl]);

  async function cancel(id: string) {
    const response = await fetch(`${apiUrl}/api/devops/iam/access-requests/${id}/cancel`, { method: 'POST', headers: sessionAuthHeaders() });
    const body = await response.json().catch(() => ({}));
    if (!response.ok) {
      setError(body?.error || 'This request can no longer be canceled.');
      return;
    }
    await load();
  }

  return (
    <DevOpsLayout>
      <Head><title>My access requests - IAM</title></Head>
      <IamFrame title="My requests" lede="Each submit creates an access request. After approval, the access file workflow runs and the grant is recorded when that file is applied.">
        {error ? <div className="alert alert-error" role="alert">{error}</div> : null}
        {items.length === 0 ? (loaded && !error ? (
          <EmptyState
            title="No access requests yet"
            body="Choose the access you need and say why. The request and its progress then appear here."
            action={<Link href="/iam/request" className="btn btn-primary">Request access</Link>}
          />
        ) : null) : (
          <>
          <div className="portal-surface table-wrap">
            <table>
              <thead>
                <tr><th>Status</th><th>Access request</th><th>File</th><th>Role</th><th>Risk</th><th>Scope</th><th>Raised</th><th></th></tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr key={item.id}>
                    <td>{item.status.replaceAll('_', ' ')}</td>
                    <td>{item.accessNumber || '—'}</td>
                    <td>{item.provisionUrl ? <a href={item.provisionUrl}>{item.provisionFile || 'Workflow'}</a> : (item.provisionFile || '—')}</td>
                    <td>{item.evaluation?.roleName || '—'}</td>
                    <td>{item.evaluation?.risk || '—'}</td>
                    <td>{item.evaluation?.normalizedScope || '—'}</td>
                    <td>{item.createdAt ? new Date(item.createdAt).toLocaleString() : '—'}</td>
                    <td>
                      {item.status.startsWith('PENDING') ? (
                        <button type="button" className="btn btn-secondary" onClick={() => void cancel(item.id)}>Cancel</button>
                      ) : null}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {items.filter((item) => messagesOf(item.timeline).length).map((item) => <AccessMessages key={item.id} id={item.id} title={item.accessNumber || item.evaluation?.roleName || 'your request'} waiting={item.status === 'PENDING_DEVOPS_APPROVAL'} messages={messagesOf(item.timeline)} onSent={() => void load()} />)}
          </>
        )}
      </IamFrame>
    </DevOpsLayout>
  );
}
