import { useCallback, useEffect, useMemo, useState } from 'react';
import { useRouter } from 'next/router';
import Head from 'next/head';
import Link from 'next/link';
import { EmptyState } from '@infragate/ui';
import DevOpsLayout from '../../../components/DevOpsLayout';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { asRecord, getString } from '../../../lib/payload';

const DEVOPS_TOKEN_KEY = 'devops_token';

interface RequestTemplate {
  id: number;
  name: string;
  description: string;
  cloud: string;
  env: string;
  service: string;
  config: string;
  created_at?: string;
}

function parsePositiveIntParam(value: unknown): number | null {
  const raw = Array.isArray(value) ? value[0] : value;
  if (typeof raw !== 'string') return null;
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) return null;
  const parsed = Number(trimmed);
  if (!Number.isSafeInteger(parsed) || parsed <= 0) return null;
  return parsed;
}

function formatTemplateConfig(config: string): string {
  const normalized = config?.trim();
  if (!normalized) return '{}';
  try {
    return JSON.stringify(JSON.parse(normalized), null, 2);
  } catch {
    return normalized;
  }
}

function getConfigSummary(config: string): string {
  const normalized = config?.trim();
  if (!normalized) return 'No JSON defaults configured.';
  try {
    const parsed = JSON.parse(normalized) as unknown;
    if (Array.isArray(parsed)) {
      return `${parsed.length} array value(s) preset in the template.`;
    }
    if (parsed && typeof parsed === 'object') {
      const keys = Object.keys(parsed as Record<string, unknown>);
      if (keys.length === 0) return 'No JSON defaults configured.';
      return `${keys.length} default field(s) preset for new requests.`;
    }
  } catch {
    return 'Raw JSON config saved with the template.';
  }
  return 'Template defaults ready for reuse.';
}

export default function ViewDevOpsTemplate() {
  const router = useRouter();
  const apiUrl = useApiUrl();
  const [template, setTemplate] = useState<RequestTemplate | null>(null);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const templateId = useMemo(() => parsePositiveIntParam(router.query.id), [router.query.id]);

  const formattedConfig = useMemo(() => formatTemplateConfig(template?.config || '{}'), [template?.config]);
  const configSummary = useMemo(() => getConfigSummary(template?.config || '{}'), [template?.config]);

  const fetchTemplate = useCallback(async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token || token === 'undefined' || !templateId) return;
    setLoading(true);
    setError('');
    try {
      const res = await fetch(`${apiUrl}/api/devops/templates`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      if (res.status === 401) {
        router.replace('/login');
        return;
      }
      const data = asRecord(await res.json().catch(() => ({})));
      const templates = Array.isArray(data.templates) ? data.templates : [];
      const matchedTemplate = templates.find((item: { id?: unknown }) => Number(item?.id) === templateId) as RequestTemplate | undefined;
      if (res.ok && matchedTemplate) {
        setTemplate(matchedTemplate);
        return;
      }
      setTemplate(null);
      setError(getString(data.error, 'Template not found'));
    } catch {
      setTemplate(null);
      setError('Failed to load template. Check your connection.');
    } finally {
      setLoading(false);
    }
  }, [router, apiUrl, templateId]);

  useEffect(() => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token || token === 'undefined') {
      router.replace('/login');
      return;
    }
    if (templateId) {
      void fetchTemplate();
    } else {
      setLoading(false);
      setTemplate(null);
      setError('Template not found');
    }
  }, [router, templateId, fetchTemplate]);

  return (
    <>
      <Head>
        <title>View template - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <div className="portal-page portal-page--narrow">
          <header className="portal-page__header">
            <div className="portal-page__header-main">
              <span className="portal-page__eyebrow">Templates</span>
              <h1 className="portal-page__title">View Template</h1>
              <p className="portal-page__subtitle">
                Review request defaults before editing or reusing this template in the DevOps catalog.
              </p>
            </div>
            <div className="portal-page__actions">
              <Link href="/templates" className="btn btn-secondary">
                Back to templates
              </Link>
              {template && (
                <Link href={`/templates/${template.id}/edit`} className="btn btn-primary">
                  Edit template
                </Link>
              )}
            </div>
          </header>

          {error && (
            <div className="alert alert-error" role="alert">
              {error}
            </div>
          )}

          {loading ? (
            <section className="portal-surface">
              <div className="portal-empty">
                <p>Loading template...</p>
              </div>
            </section>
          ) : template ? (
            <>
              <section className="portal-surface">
                <div className="portal-surface__header">
                  <div>
                    <span className="portal-surface__eyebrow">Template details</span>
                    <h2 className="portal-surface__title">{template.name}</h2>
                    <p className="portal-surface__subtitle">
                      {template.description || 'Reusable template for repeatable infrastructure requests.'}
                    </p>
                  </div>
                  <div className="portal-pill-row">
                    <span className="portal-pill">ID {template.id}</span>
                    <span className="portal-pill">{template.cloud}</span>
                    {template.created_at && (
                      <span className="portal-pill">Created {new Date(template.created_at).toLocaleDateString()}</span>
                    )}
                  </div>
                </div>

                <div className="portal-detail-grid">
                  <article className="portal-detail-card">
                    <span className="portal-kv__label">Cloud</span>
                    <strong className="portal-detail-card__value">{template.cloud.toUpperCase()}</strong>
                  </article>
                  <article className="portal-detail-card">
                    <span className="portal-kv__label">Environment</span>
                    <strong className="portal-detail-card__value">{template.env}</strong>
                  </article>
                  <article className="portal-detail-card">
                    <span className="portal-kv__label">Service</span>
                    <strong className="portal-detail-card__value">{template.service}</strong>
                  </article>
                </div>
              </section>

              <section className="portal-surface">
                <div className="portal-surface__header">
                  <div>
                    <span className="portal-surface__eyebrow">Config</span>
                    <h2 className="portal-surface__title">Default request payload</h2>
                    <p className="portal-surface__subtitle">{configSummary}</p>
                  </div>
                </div>
                <pre className="portal-code-block">{formattedConfig}</pre>
              </section>
            </>
          ) : (
            <section className="portal-surface">
              <EmptyState title="This template could not be shown" body="It may have been removed, or it did not load." action={<Link href="/templates" className="btn btn-secondary">Back to templates</Link>} />
            </section>
          )}
        </div>
      </DevOpsLayout>
    </>
  );
}
