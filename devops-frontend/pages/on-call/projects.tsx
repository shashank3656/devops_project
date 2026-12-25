import Head from 'next/head';
import Link from 'next/link';
import { useEffect, useState } from 'react';
import { EmptyState, NothingFound, FilterBar } from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';

const TOKEN_KEY = 'devops_token';

interface ProjectRow {
  id: number;
  name: string;
  code: string;
}

function known(value: string | undefined): string {
  const text = (value || '').trim();
  return text || 'Unknown';
}

export default function OnCallProjectsPage() {
  const apiUrl = useApiUrl();
  const [projects, setProjects] = useState<ProjectRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [query, setQuery] = useState('');

  useEffect(() => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/devops/projects`, { headers: { Authorization: `Bearer ${token}` } })
      .then(async (res) => {
        const data = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(typeof data?.error === 'string' ? data.error : 'Failed to load projects');
        const list = Array.isArray(data?.projects) ? data.projects : [];
        setProjects(list.map((item: { id?: number; name?: string; code?: string }) => ({
          id: typeof item.id === 'number' ? item.id : 0,
          name: String(item.name || '').trim(),
          code: String(item.code || '').trim(),
        })).filter((item: ProjectRow) => item.id > 0));
      })
      .catch((err) => {
        setProjects([]);
        setError(err instanceof Error ? err.message : 'Failed to load projects');
      })
      .finally(() => setLoading(false));
  }, [apiUrl]);

  const needle = query.trim().toLowerCase();
  const visible = projects.filter((project) => !needle || `${project.name} ${project.code}`.toLowerCase().includes(needle));

  const noneYet = !loading && !error && !query && !visible.length;

  return (
    <DevOpsLayout>
      <Head><title>On-call schedules</title></Head>
      <div className="portal-page">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">On-call</span>
            <h1 className="portal-page__title">Schedules</h1>
            <p className="portal-page__subtitle">Add or remove the teams on a project, then choose who rotates on each team.</p>
          </div>
          <div className="portal-page__actions">
            {noneYet ? null : <Link href="/on-call/onboard" className="btn btn-primary">Onboard project</Link>}
            <Link href="/on-call" className="btn btn-secondary">Back to on-call</Link>
          </div>
        </div>
        {error ? <div className="alert alert-error">{error}</div> : null}
        <section className="portal-surface">
          <FilterBar
            noun="project"
            count={loading ? null : visible.length}
            search={{ value: query, onChange: setQuery, placeholder: 'Project' }}
            old={
              <div className="svc-filters">
                <label>
                  Search
                  <input className="input" type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Project" />
                </label>
                {query ? (
                  <div className="svc-filters__actions">
                    <button type="button" className="btn btn-secondary" onClick={() => setQuery('')}>Clear</button>
                  </div>
                ) : null}
              </div>
            }
          />
          {loading ? <div className="empty-state">Loading projects...</div> : null}
          {!loading && !visible.length && query ? <NothingFound nouns="projects" onClear={() => setQuery('')} /> : null}
          {noneYet ? (
            <EmptyState
              title="No on-call projects to show"
              body="Choose a project and the teams that answer for it. Then add people and a schedule."
              action={<Link href="/on-call/onboard" className="btn btn-primary">Onboard project</Link>}
            />
          ) : null}
          {!loading && visible.length ? (
            <ul className="svc-tree">
              {visible.map((project) => (
                <li key={project.id} className="svc-tree__row">
                  <span className="svc-tree__folder">
                    <span>{project.code ? `${known(project.name)} (${project.code})` : known(project.name)}</span>
                  </span>
                  <Link href={`/on-call/project/${project.id}`} className="btn btn-secondary btn-sm">Teams</Link>
                </li>
              ))}
            </ul>
          ) : null}
        </section>
      </div>
    </DevOpsLayout>
  );
}
