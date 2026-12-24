import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useEffect, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { StatusBadge, buildPortalApiUrl, parsePortalNumericId, portalFetch } from '@infragate/ui';
import { useApiUrl } from '../../context/ApiUrlContext';
import { expireSession } from '../../lib/sessionExpiry';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';

const DEVOPS_TOKEN_KEY = 'devops_token';

interface KnowledgeArticle {
  id: number;
  article_number: string;
  title: string;
  body: string;
  problem_id?: number;
  problem_number?: string;
  incident_id?: number;
  incident_number?: string;
  published?: boolean;
  can_edit?: boolean;
}

export default function KnowledgeDetailPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const [item, setItem] = useState<KnowledgeArticle | null>(null);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  const [saving, setSaving] = useState(false);
  const id = Array.isArray(router.query.id) ? router.query.id[0] : router.query.id;
  const resourceId = parsePortalNumericId(id);
  const dirty = Boolean(item?.can_edit) && (title !== item?.title || body !== item?.body);
  useUnsavedChanges(dirty);

  const show = (article: KnowledgeArticle | null) => {
    setItem(article);
    setTitle(article?.title || '');
    setBody(article?.body || '');
  };

  useEffect(() => {
    if (!resourceId) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/knowledge/${resourceId}`), { token })
      .then(async (res) => {
        const data = await res.json().catch(() => ({}));
        if (!res.ok) {
          setError(data?.error || 'Failed to load article');
          return;
        }
        show(data.article || null);
      })
      .catch(() => setError('Failed to load article'));
  }, [apiUrl, resourceId]);

  const save = async (published: boolean) => {
    setSaving(true);
    setError('');
    setNotice('');
    try {
      const res = await portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/knowledge/${resourceId}`), {
        method: 'PATCH',
        token: localStorage.getItem(DEVOPS_TOKEN_KEY),
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ title, body, published }),
      });
      if (res.status === 401) {
        expireSession();
        return;
      }
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(typeof data.error === 'string' ? data.error : '');
      setNotice(published === Boolean(item?.published) ? 'Saved.' : published ? 'Published. It can now appear on similar incidents.' : 'Back to a draft. Only reviewers can see it.');
      show(data.article || null);
    } catch (err) {
      setError((err instanceof Error && err.message) || 'The article could not be saved. Try again.');
    } finally {
      setSaving(false);
    }
  };

  const draft = item?.published === false;
  return (
    <DevOpsLayout>
      <Head>
        <title>{`${item?.article_number || 'Knowledge'} - OpsTrellis`}</title>
      </Head>
      <div className="portal-page">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">Knowledge</span>
            <h1 className="portal-page__title">{item?.article_number || 'Article'}</h1>
            <p className="portal-page__subtitle">{item?.title || 'Known-error article'}</p>
          </div>
          <div className="portal-page__actions">
            {item?.problem_id ? <Link href={`/problems/${item.problem_id}`} className="btn btn-secondary">Open problem</Link> : null}
            {item?.incident_id ? <Link href={`/incidents/${item.incident_id}`} className="btn btn-secondary">Open incident</Link> : null}
            <Link href="/knowledge" className="btn btn-secondary">Back to knowledge</Link>
          </div>
        </div>
        {error ? <div className="alert alert-error" role="alert">{error}</div> : null}
        {notice ? <div className="alert alert-success" role="status">{notice}</div> : null}
        {draft ? (
          <p>
            <StatusBadge kind="status" value="draft" /> Drafted from the incident records. Check it and add what is missing. Nobody else sees it until you publish it.
          </p>
        ) : null}
        {item?.can_edit ? (
          <form
            className="portal-surface knowledge-editor"
            onSubmit={(event) => {
              event.preventDefault();
              void save(Boolean(item.published));
            }}
          >
            <label className="label">
              Title
              <input className="input" value={title} maxLength={300} required onChange={(event) => setTitle(event.target.value)} />
            </label>
            <label className="label">
              Article
              <textarea className="input" rows={20} value={body} maxLength={20000} required onChange={(event) => setBody(event.target.value)} />
            </label>
            <div className="incident-field__actions">
              <button type="submit" className="btn btn-secondary" disabled={saving || !dirty}>{saving ? 'Saving…' : 'Save'}</button>
              <button type="button" className={`btn ${draft ? 'btn-primary' : 'btn-secondary'}`} disabled={saving || !title.trim() || !body.trim()} onClick={() => void save(draft)}>
                {draft ? 'Publish' : 'Return to draft'}
              </button>
            </div>
          </form>
        ) : item ? (
          <section className="portal-surface">
            <pre style={{ whiteSpace: 'pre-wrap', fontFamily: 'inherit', margin: 0 }}>{item.body}</pre>
          </section>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
