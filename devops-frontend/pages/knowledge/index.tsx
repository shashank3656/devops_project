import Link from 'next/link';
import Head from 'next/head';
import { useRouter } from 'next/router';
import { useEffect, useState } from 'react';
import { EmptyState } from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';

const DEVOPS_TOKEN_KEY = 'devops_token';

interface KnowledgeRow {
  id: number;
  article_number: string;
  title: string;
  problem_number?: string;
  incident_number?: string;
  published?: boolean;
  created_at?: string;
}

export default function KnowledgeIndexPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const [items, setItems] = useState<KnowledgeRow[]>([]);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/devops/knowledge`, { headers: { Authorization: `Bearer ${token}` } })
      .then(async (res) => {
        const data = await res.json().catch(() => ({}));
        if (!res.ok) {
          setError(data?.error || 'Failed to load knowledge');
          return;
        }
        setItems(Array.isArray(data.articles) ? data.articles : []);
      })
      .catch(() => setError('Failed to load knowledge'))
      .finally(() => setLoading(false));
  }, [apiUrl]);

  return (
    <DevOpsLayout>
      <Head>
        <title>Knowledge - OpsTrellis</title>
      </Head>
      <div className="portal-page">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">Problems</span>
            <h1 className="portal-page__title">Knowledge</h1>
            <p className="portal-page__subtitle">Articles written from known-error problems and finished incidents.</p>
          </div>
        </div>
        {error ? <div className="alert alert-error">{error}</div> : null}
        <section className="portal-surface">
          {loading ? <div className="empty-state">Loading knowledge...</div> : null}
          {!loading && !error && !items.length ? (
            <EmptyState
              title="No knowledge articles yet"
              body="An article is published from a problem whose error is known. Record that problem first."
              action={<Link href="/problems/new" className="btn btn-primary">Create a problem</Link>}
            />
          ) : null}
          {items.length ? (
            <table className="templates-table">
              <thead>
                <tr>
                  <th>Article</th>
                  <th>Title</th>
                  <th>Source</th>
                </tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr key={item.id} style={{ cursor: 'pointer' }} onClick={() => void router.push(`/knowledge/${item.id}`)}>
                    <td><strong><Link href={`/knowledge/${item.id}`} onClick={(event) => event.stopPropagation()}>{item.article_number}</Link></strong></td>
                    <td>{item.title}{item.published === false ? ' (draft)' : ''}</td>
                    <td>{item.problem_number || item.incident_number || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : null}
        </section>
      </div>
    </DevOpsLayout>
  );
}
