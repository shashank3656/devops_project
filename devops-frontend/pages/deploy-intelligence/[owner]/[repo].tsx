import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useEffect, useMemo, useState } from 'react';
import { FilterBar, type FilterField, DeploymentVerificationCard, InspectorDrawer, ReleaseReadinessCard, useConfirm, type DeploymentVerification, type ReleaseReadiness, type ReleaseReadinessCheck } from '@infragate/ui';
import DevOpsLayout from '../../../components/DevOpsLayout';
import { useApiUrl } from '../../../context/ApiUrlContext';
import CollectionStatus, { collectionStateFromSync } from '../../../components/CollectionStatus';
import LinkedJiraWork from '../../../components/LinkedJiraWork';
import {
  assignedReviewer,
  canManageDeliveryRepos,
  formatCI,
  formatReviewAge,
  formatRisk,
  formatWhen,
  githubAccessLabel,
  mergeTrackingLabel,
  pipelinesHref,
  type DeliveryCheck,
  type DeliveryCISummary,
} from '../../../lib/delivery';

const DEVOPS_TOKEN_KEY = 'devops_token';

type RepoSection = 'open' | 'merges' | 'settings';

interface GitHubFetchMeta {
  configured?: boolean;
  allowed?: boolean;
  ready?: boolean;
  error?: string;
  fetched_at?: string;
  listed?: number;
  total_open?: number;
}

interface RepoMeta {
  owner: string;
  name: string;
  base_branch: string;
  enabled: boolean;
  ready: boolean;
  merge_count: number;
  open_pr_count: number;
  webhook_path?: string;
  setup_summary?: string;
  github_access?: string;
  merge_tracking?: string;
  gitops_project_id?: number;
  last_sync_at?: string;
}

interface GitOpsProjectOption {
  id: number;
  name: string;
  github_owner?: string;
  github_repo?: string;
}

interface DeployEvent {
  pr_number: number;
  title: string;
  author: string;
  base_branch: string;
  head_branch: string;
  score: number;
  risk_level: string;
  summary: string;
  pr_url: string;
  request_id?: number;
  commit_count?: number;
  file_count?: number;
  additions?: number;
  deletions?: number;
  merged_at?: string;
  impact?: {
    summary?: string;
    recommended_action?: string;
    files?: { path?: string; category?: string }[];
    blast_radius?: string[];
    stack?: string;
    factors?: { label?: string; detail?: string; severity?: string }[];
    analyzed_at?: string;
  };
  open_pr?: {
    is_draft?: boolean;
    age_days?: number;
    review_sla?: string;
    review_detail?: string;
    assignees?: string[];
    requested_reviewers?: string[];
    awaiting_owner?: boolean;
    checks?: DeliveryCheck[];
    ci?: DeliveryCISummary;
    suggest_ticket?: boolean;
    suggest_ticket_reason?: string;
  };
  pipeline?: {
    href?: string;
    pipeline_url?: string;
    label?: string;
    change_id?: number;
    change_number?: string;
  };
  readiness?: ReleaseReadiness;
  verification?: DeploymentVerification;
  github_post?: {
    comment_posted?: boolean;
    check_posted?: boolean;
    error?: string;
    preview?: string;
  };
  change_brief?: {
    markdown?: string;
  };
}

export default function DeployIntelligenceRepoPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const confirm = useConfirm();
  // The server does not know who is signed in, so this waits for the browser.
  const [canManage, setCanManage] = useState(false);
  useEffect(() => setCanManage(canManageDeliveryRepos()), []);
  const owner = typeof router.query.owner === 'string' ? router.query.owner : '';
  const repo = typeof router.query.repo === 'string' ? router.query.repo : '';
  const [section, setSection] = useState<RepoSection>('open');
  const [events, setEvents] = useState<DeployEvent[]>([]);
  const [repoMeta, setRepoMeta] = useState<RepoMeta | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [selected, setSelected] = useState<DeployEvent | null>(null);
  const [refreshPR, setRefreshPR] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [posting, setPosting] = useState(false);
  const [githubMeta, setGithubMeta] = useState<GitHubFetchMeta | null>(null);
  const [githubError, setGithubError] = useState('');
  const [includeDrafts, setIncludeDrafts] = useState(false);
  const [suggestingTicket, setSuggestingTicket] = useState(false);
  const [ticketMessage, setTicketMessage] = useState('');
  const [query, setQuery] = useState('');
  const [draftOwner, setDraftOwner] = useState('');
  const [draftName, setDraftName] = useState('');
  const [draftBase, setDraftBase] = useState('main');
  const [saving, setSaving] = useState(false);
  const [projects, setProjects] = useState<GitOpsProjectOption[]>([]);
  const [linkProjectId, setLinkProjectId] = useState('');
  const [enabling, setEnabling] = useState(false);
  const [copied, setCopied] = useState(false);
  const [riskFilter, setRiskFilter] = useState<'all' | 'high' | 'medium' | 'low'>('all');
  const [overdueOnly, setOverdueOnly] = useState(false);
  const [awaitingOwnerOnly, setAwaitingOwnerOnly] = useState(false);
  const [bottleneck, setBottleneck] = useState<{
    awaiting_owner?: number;
    overdue?: number;
    median_age_days?: number;
    median_approval_delay_days?: number;
    approval_sample?: number;
    delay_known?: boolean;
    note?: string;
  } | null>(null);
  const [needsAck, setNeedsAck] = useState(false);
  const [ackReason, setAckReason] = useState('');

  const load = async (options?: { prNumber?: number; post?: boolean; keepSelection?: boolean; quiet?: boolean }) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token || !owner || !repo) return;
    if (!options?.quiet) setLoading(true);
    setError('');
    try {
      const params = new URLSearchParams({
        owner,
        repo,
        limit: '30',
        section,
      });
      if (section === 'open') {
        params.set('fetch_github', '1');
        if (includeDrafts) params.set('include_drafts', '1');
      }
      if (options?.prNumber && options.prNumber > 0) {
        if (options.post) params.set('refresh_pr', String(options.prNumber));
        else params.set('pr_number', String(options.prNumber));
        if (options.quiet && !options.post) params.set('only', '1');
      }
      const res = await fetch(`${apiUrl}/api/devops/deploy-intelligence?${params}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(data?.error || 'Failed to load pull requests');
        return;
      }
      setRepoMeta((current) => data?.repo || current);
      const nextEvents: DeployEvent[] = Array.isArray(data?.events) ? data.events : [];
      if (options?.quiet && options.prNumber) {
        const match = nextEvents.find((item) => item.pr_number === options.prNumber);
        if (match) {
          setEvents((current) => {
            const exists = current.some((item) => item.pr_number === match.pr_number);
            return exists ? current.map((item) => (item.pr_number === match.pr_number ? match : item)) : [match, ...current];
          });
          setSelected(match);
        }
      } else {
        setEvents(nextEvents);
        if (options?.prNumber && options.prNumber > 0) {
          const match = nextEvents.find((item) => item.pr_number === options.prNumber);
          if (match) setSelected(match);
        } else if (!options?.keepSelection) {
          setSelected(null);
        }
      }
      if (data?.github) setGithubMeta(data.github as GitHubFetchMeta);
      setGithubError(typeof data?.github_error === 'string' ? data.github_error : '');
      if (section === 'open' && !options?.quiet && data?.review_bottleneck && typeof data.review_bottleneck === 'object') {
        setBottleneck(data.review_bottleneck);
      }
      if (Array.isArray(data?.projects)) setProjects(data.projects);
      if (data?.repo?.gitops_project_id) setLinkProjectId(String(data.repo.gitops_project_id));
    } catch {
      setError('Failed to load pull requests');
    } finally {
      if (!options?.quiet) setLoading(false);
      setRefreshing(false);
      setPosting(false);
    }
  };

  useEffect(() => {
    if (!router.isReady) return;
    const requested = router.query.section;
    if (requested === 'merges' || requested === 'settings' || requested === 'open') {
      setSection(requested);
    }
    if (router.query.edit === '1') {
      setSection('settings');
    }
  }, [router.isReady, router.query.section, router.query.edit]);

  useEffect(() => {
    if (!owner || !repo) return;
    setDraftOwner(owner);
    setDraftName(repo);
    setDraftBase(repoMeta?.base_branch || 'main');
  }, [owner, repo, repoMeta?.base_branch]);

  useEffect(() => {
    const changeId = selected?.pipeline?.change_id || selected?.request_id;
    if (!changeId) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    let cancelled = false;
    const prNumber = selected?.pr_number;
    fetch(`${apiUrl}/api/devops/changes/${changeId}`, { headers: { Authorization: `Bearer ${token}` } })
      .then(async (res) => {
        const data = await res.json().catch(() => ({}));
        if (!res.ok) return null;
        return data?.verification as DeploymentVerification | undefined;
      })
      .then((verification) => {
        if (cancelled || !verification) return;
        setSelected((current) => (current && current.pr_number === prNumber ? { ...current, verification } : current));
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [apiUrl, selected?.pipeline?.change_id, selected?.pr_number, selected?.request_id]);

  useEffect(() => {
    if (!router.isReady || !owner || !repo) return;
    const raw = router.query.pr;
    const prNumber = Array.isArray(raw) ? Number(raw[0]) : Number(raw);
    void load({
      prNumber: section === 'open' && prNumber > 0 ? prNumber : undefined,
      keepSelection: prNumber > 0,
    });
  }, [apiUrl, router.isReady, owner, repo, section, includeDrafts, router.query.pr]);

  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return events.filter((item) => {
      const risk = formatRisk(item.score, item.risk_level).band;
      const age = formatReviewAge(item.open_pr?.age_days, item.open_pr?.review_sla);
      if (section === 'open' && riskFilter !== 'all' && risk !== riskFilter) return false;
      if (section === 'open' && overdueOnly && !age.overdue) return false;
      if (section === 'open' && awaitingOwnerOnly && !item.open_pr?.awaiting_owner) return false;
      if (!needle) return true;
      return `${item.title} #${item.pr_number} ${item.author}`.toLowerCase().includes(needle);
    });
  }, [awaitingOwnerOnly, events, overdueOnly, query, riskFilter, section]);

  const access = githubAccessLabel(repoMeta?.github_access);
  const tracking = mergeTrackingLabel(repoMeta?.merge_tracking);
  const openCount = repoMeta?.open_pr_count ?? (section === 'open' ? events.length : 0);
  const mergeCount = repoMeta?.merge_count ?? (section === 'merges' ? events.length : 0);
  const tokenFailure = !loading && githubMeta != null && githubMeta.configured === false;
  const githubFailed = !loading && githubMeta != null && githubMeta.configured !== false && (githubMeta.allowed === false || Boolean(githubError));

  const reviewEvent = (item: DeployEvent) => {
    setSelected(item);
    setTicketMessage('');
    setNeedsAck(false);
    setAckReason('');
    if (section === 'open') void load({ prNumber: item.pr_number, keepSelection: true, quiet: true });
  };

  const postGitHubComment = async (item: DeployEvent) => {
    setPosting(true);
    await load({ prNumber: item.pr_number, post: true, keepSelection: true });
  };

  const importMergedPR = async () => {
    const number = Number(refreshPR);
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!number || !token || !owner || !repo) return;
    setRefreshing(true);
    setError('');
    try {
      const params = new URLSearchParams({
        owner,
        repo,
        limit: '100',
        section: 'merges',
        refresh_pr: String(number),
      });
      const res = await fetch(`${apiUrl}/api/devops/deploy-intelligence?${params}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(data?.error || 'The merged PR could not be imported');
        return;
      }
      setSection('merges');
      setRepoMeta(data?.repo || null);
      const nextEvents: DeployEvent[] = Array.isArray(data?.events) ? data.events : [];
      setEvents(nextEvents);
      const match = nextEvents.find((item) => item.pr_number === number);
      if (match) setSelected(match);
    } catch {
      setError('The merged PR could not be imported');
    } finally {
      setRefreshing(false);
    }
  };

  const suggestTicket = async (prNumber: number, acknowledged = false) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    if (acknowledged && !ackReason.trim()) {
      setTicketMessage('Add a reason before creating a high-risk change request.');
      return;
    }
    setSuggestingTicket(true);
    setTicketMessage('');
    try {
      const res = await fetch(`${apiUrl}/api/devops/deploy-intelligence/suggest-ticket`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          owner,
          name: repo,
          pr_number: prNumber,
          acknowledged,
          reasons: acknowledged && ackReason.trim() ? [ackReason.trim()] : [],
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.status === 428 || data?.ack_reasons_required) {
        setNeedsAck(true);
        setTicketMessage(typeof data?.error === 'string' ? data.error : 'High-risk PRs need an acknowledgement before a change is created.');
        return;
      }
      if (!res.ok) {
        setTicketMessage(typeof data?.error === 'string' ? data.error : 'The change request could not be created.');
        return;
      }
      setNeedsAck(false);
      setAckReason('');
      setTicketMessage(typeof data?.message === 'string' ? data.message : data?.existing ? 'A change request is already linked.' : 'Change request created.');
      await load({ prNumber, keepSelection: true, quiet: true });
    } catch {
      setTicketMessage('The change request could not be created.');
    } finally {
      setSuggestingTicket(false);
    }
  };

  const enableMergeTracking = async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token || !owner || !repo) return;
    setEnabling(true);
    setError('');
    try {
      const res = await fetch(`${apiUrl}/api/devops/deploy-intelligence/repos`, {
        method: 'PATCH',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          owner,
          name: repo,
          project_id: linkProjectId ? Number(linkProjectId) : undefined,
          enable_merge_tracking: true,
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(typeof data?.error === 'string' ? data.error : 'Merge tracking could not be enabled');
        return;
      }
      setRepoMeta(data?.repo || null);
      setNotice(typeof data?.note === 'string' ? data.note : 'Merge tracking is configured. GitHub was not changed.');
      if (data?.repo?.gitops_project_id) setLinkProjectId(String(data.repo.gitops_project_id));
    } catch {
      setError('Merge tracking could not be enabled');
    } finally {
      setEnabling(false);
    }
  };

  const copyWebhook = async () => {
    try {
      await navigator.clipboard.writeText(`${apiUrl.replace(/\/$/, '')}/api/webhooks/github`);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch {
      setCopied(false);
    }
  };

  const saveEdit = async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    setSaving(true);
    setError('');
    try {
      const res = await fetch(`${apiUrl}/api/devops/deploy-intelligence/repos`, {
        method: 'PATCH',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          owner,
          name: repo,
          next_owner: draftOwner,
          next_name: draftName,
          base_branch: draftBase,
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(typeof data?.error === 'string' ? data.error : 'The repository could not be updated');
        return;
      }
      setNotice('Catalog entry updated. GitHub was not renamed.');
      await router.replace(`/deploy-intelligence/${encodeURIComponent(draftOwner)}/${encodeURIComponent(draftName)}?section=settings`);
    } catch {
      setError('The repository could not be updated');
    } finally {
      setSaving(false);
    }
  };

  const disconnectRepo = async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    const ok = await confirm({
      title: `Disconnect ${owner}/${repo}?`,
      message: 'Disconnect removes the watch list entry only. GitHub is not deleted.',
      confirmLabel: 'Disconnect',
    });
    if (!ok) return;
    setSaving(true);
    try {
      const res = await fetch(`${apiUrl}/api/devops/deploy-intelligence/repos`, {
        method: 'DELETE',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ owner, name: repo }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(typeof data?.error === 'string' ? data.error : 'The repository could not be disconnected');
        return;
      }
      await router.push('/deploy-intelligence');
    } catch {
      setError('The repository could not be disconnected');
    } finally {
      setSaving(false);
    }
  };

  const repoCollection = collectionStateFromSync({
    connected: repoMeta?.github_access === 'connected' || githubMeta?.ready,
    failed: Boolean(tokenFailure || githubFailed || githubMeta?.error),
    lastSuccess: repoMeta?.last_sync_at || githubMeta?.fetched_at,
    empty: !events.length,
  });
  const risk = selected ? formatRisk(selected.score, selected.risk_level) : null;
  const checks = selected ? formatCI(selected.open_pr?.ci, selected.open_pr?.checks) : null;
  const commentPreview = selected?.change_brief?.markdown || selected?.github_post?.preview || selected?.summary || '';

  return (
    <DevOpsLayout>
      <Head>
        <title>{repo || 'Repository'} - OpsTrellis</title>
      </Head>
      <div className="delivery-shell">
        <Link href="/deploy-intelligence" className="delivery-back">Repositories</Link>
        <header className="delivery-head delivery-head--repo">
          <div>
            <p className="delivery-kicker">Delivery</p>
            <h1 className="delivery-title">{repo || 'Repository'}</h1>
            <p className="delivery-meta">
              {owner || 'Unknown'} · {repoMeta?.base_branch || 'main'} · {access.label} · {tracking.label}
            </p>
            <CollectionStatus
              source="GitHub"
              lastSuccess={repoMeta?.last_sync_at || githubMeta?.fetched_at}
              state={repoCollection}
              detail={section === 'open' && !events.length ? 'No open pull requests in this collection.' : undefined}
            />
          </div>
          {canManage ? (
            <details className="delivery-menu delivery-menu--icon">
              <summary aria-label="Repository actions">⋯</summary>
              <div className="delivery-menu__panel">
                <button
                  type="button"
                  onClick={() => {
                    setDraftOwner(owner);
                    setDraftName(repo);
                    setDraftBase(repoMeta?.base_branch || 'main');
                    setSection('settings');
                    void router.replace(
                      `/deploy-intelligence/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}?section=settings&edit=1`,
                      undefined,
                      { shallow: true },
                    );
                  }}
                >
                  Edit catalog
                </button>
                <button type="button" onClick={() => void disconnectRepo()}>Disconnect</button>
              </div>
            </details>
          ) : null}
        </header>

        <div className="delivery-subtabs" role="group" aria-label="Repository views">
          {(
            [
              ['open', `Open PRs (${openCount})`],
              ['merges', `Merged analyses (${mergeCount})`],
              ['settings', 'Settings'],
            ] as const
          ).map(([id, label]) => (
            <button
              key={id}
              type="button"
              aria-pressed={section === id}
              className={`delivery-subtab${section === id ? ' is-active' : ''}`}
              onClick={() => setSection(id)}
            >
              {label}
            </button>
          ))}
        </div>

        {error ? <div className="alert alert-error">{error}</div> : null}
        {notice ? <div className="alert alert-success">{notice}</div> : null}
        {tokenFailure ? (
          <div className="alert alert-error">GitHub access failed. Configure GITHUB_TOKEN on the API so pull requests can be listed.</div>
        ) : null}
        {githubFailed && !tokenFailure ? (
          <div className="alert alert-error">{githubError || 'GitHub access failed for this repository.'}</div>
        ) : null}
        {section === 'open' && bottleneck ? (
          <section className="delivery-stats" aria-label="Review bottlenecks">
            <article className="delivery-stat">
              <span className="delivery-stat__label">Awaiting reviewer</span>
              <strong className="delivery-stat__value">{bottleneck.awaiting_owner ?? 0}</strong>
              <p className="delivery-stat__hint">No assigned reviewer besides the author</p>
            </article>
            <article className="delivery-stat">
              <span className="delivery-stat__label">Overdue reviews</span>
              <strong className="delivery-stat__value">{bottleneck.overdue ?? 0}</strong>
              <p className="delivery-stat__hint">Past the seven-day review SLA</p>
            </article>
            <article className="delivery-stat">
              <span className="delivery-stat__label">Median age</span>
              <strong className="delivery-stat__value">{typeof bottleneck.median_age_days === 'number' ? `${bottleneck.median_age_days}d` : 'Unknown'}</strong>
              <p className="delivery-stat__hint">
                {bottleneck.delay_known
                  ? `Median approval delay ${bottleneck.median_approval_delay_days ?? 0}d · ${bottleneck.approval_sample ?? 0} PR${bottleneck.approval_sample === 1 ? '' : 's'}`
                  : 'No approvals yet'}
              </p>
            </article>
          </section>
        ) : null}

        {section !== 'settings' ? (
          <FilterBar
            noun="pull request"
            count={loading ? null : visible.length}
            search={{ value: query, onChange: setQuery, placeholder: 'Find pull request' }}
            fields={[
              ...(section === 'open' ? [{ key: 'risk', label: 'Risk', value: riskFilter, none: 'all', options: [{ value: 'high', label: 'High' }, { value: 'medium', label: 'Medium' }, { value: 'low', label: 'Low' }], onChange: (value: string) => setRiskFilter(value as typeof riskFilter) },
              { key: 'overdue', label: 'Overdue', value: overdueOnly ? '1' : '', kind: 'yes', onChange: (value: string) => setOverdueOnly(value === '1') },
              { key: 'awaiting', label: 'Awaiting reviewer', value: awaitingOwnerOnly ? '1' : '', kind: 'yes', onChange: (value: string) => setAwaitingOwnerOnly(value === '1') },
              { key: 'drafts', label: 'Include drafts', value: includeDrafts ? '1' : '', kind: 'yes', onChange: (value: string) => setIncludeDrafts(value === '1') }] as FilterField[] : []),
            ]}
            actions={section === 'open' ? null : (
<details className="delivery-menu delivery-menu--action">
                <summary>Import merged PR</summary>
                <div className="delivery-menu__panel delivery-menu__panel--form">
                  <label className="label">
                    PR number
                    <input className="input" value={refreshPR} onChange={(event) => setRefreshPR(event.target.value.replace(/[^\d]/g, ''))} />
                  </label>
                  <button type="button" className="btn btn-secondary btn-sm" disabled={!refreshPR || refreshing} onClick={() => void importMergedPR()}>
                    {refreshing ? 'Importing…' : 'Import'}
                  </button>
                </div>
              </details>
)}
            old={
              <div className="delivery-toolbar delivery-toolbar--repo">
                <label className="delivery-search">
                  <input
                    className="delivery-search__input"
                    value={query}
                    onChange={(event) => setQuery(event.target.value)}
                    placeholder="Find pull request"
                    aria-label="Find pull request"
                    autoComplete="off"
                    spellCheck={false}
                  />
                </label>
                {section === 'open' ? (
                  <>
                    <div className="delivery-filters delivery-filters--pipe" role="group" aria-label="Risk">
                      {([
                        ['all', 'All'],
                        ['high', 'High'],
                        ['medium', 'Medium'],
                        ['low', 'Low'],
                      ] as const).map(([id, label]) => (
                        <button
                          key={id}
                          type="button"
                          className={`delivery-filter delivery-filter--${id}${riskFilter === id ? ' is-active' : ''}`}
                          onClick={() => setRiskFilter(id)}
                        >
                          {label}
                        </button>
                      ))}
                      <button
                        type="button"
                        className={`delivery-filter delivery-filter--overdue${overdueOnly ? ' is-active' : ''}`}
                        onClick={() => setOverdueOnly((value) => !value)}
                      >
                        Overdue
                      </button>
                      <button
                        type="button"
                        className={`delivery-filter delivery-filter--pending${awaitingOwnerOnly ? ' is-active' : ''}`}
                        onClick={() => setAwaitingOwnerOnly((value) => !value)}
                      >
                        Awaiting reviewer
                      </button>
                    </div>
                    <label className="delivery-check">
                      <input type="checkbox" checked={includeDrafts} onChange={(event) => setIncludeDrafts(event.target.checked)} />
                      Include drafts
                    </label>
                  </>
                ) : (
                  <details className="delivery-menu delivery-menu--action">
                    <summary>Import merged PR</summary>
                    <div className="delivery-menu__panel delivery-menu__panel--form">
                      <label className="label">
                        PR number
                        <input className="input" value={refreshPR} onChange={(event) => setRefreshPR(event.target.value.replace(/[^\d]/g, ''))} />
                      </label>
                      <button type="button" className="btn btn-secondary btn-sm" disabled={!refreshPR || refreshing} onClick={() => void importMergedPR()}>
                        {refreshing ? 'Importing…' : 'Import'}
                      </button>
                    </div>
                  </details>
                )}
              </div>
            }
          />
        ) : null}

        {section === 'settings' ? (
          <section className="delivery-panel">
            <h2 className="delivery-panel__title">Connection</h2>
            <dl className="delivery-facts">
              <div>
                <dt>GitHub access</dt>
                <dd><span className={`delivery-status delivery-status--${access.tone}`}>{access.label}</span></dd>
              </div>
              <div>
                <dt>Merge tracking</dt>
                <dd><span className={`delivery-status delivery-status--${tracking.tone}`}>{tracking.label}</span></dd>
              </div>
              <div>
                <dt>Last sync</dt>
                <dd>{formatWhen(repoMeta?.last_sync_at || githubMeta?.fetched_at)}</dd>
              </div>
              <div>
                <dt>Webhook</dt>
                <dd><code>{repoMeta?.webhook_path || '/api/webhooks/github'}</code></dd>
              </div>
            </dl>
            {repoMeta?.merge_tracking !== 'configured' ? (
              <form
                className="delivery-form delivery-form--connect"
                onSubmit={(event) => {
                  event.preventDefault();
                  void enableMergeTracking();
                }}
              >
                <h2 className="delivery-panel__title">Complete merge tracking</h2>
                <p className="delivery-lede">
                  Open PRs already load from GitHub. Link a GitOps project so merges into {repoMeta?.base_branch || 'main'} are captured. GitHub is not renamed.
                </p>
                {projects.length > 0 ? (
                  <label className="label">
                    GitOps project
                    <select className="input" value={linkProjectId} onChange={(event) => setLinkProjectId(event.target.value)}>
                      <option value="">Create a project for this repository</option>
                      {projects.map((project) => (
                        <option key={project.id} value={project.id}>
                          {project.name}
                          {project.github_owner && project.github_repo ? ` · ${project.github_owner}/${project.github_repo}` : ''}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : (
                  <p className="delivery-table__hint">No GitOps project yet. Enable creates one for {owner}/{repo}.</p>
                )}
                <div className="portal-page__actions">
                  <button type="submit" className="btn btn-primary" disabled={enabling || !canManage}>
                    {enabling ? 'Enabling…' : 'Enable merge tracking'}
                  </button>
                  <button type="button" className="btn btn-secondary" onClick={() => void copyWebhook()}>
                    {copied ? 'Webhook copied' : 'Copy webhook URL'}
                  </button>
                </div>
              </form>
            ) : (
              <p className="delivery-empty">Merges into {repoMeta?.base_branch || 'main'} are captured automatically.</p>
            )}
            {canManage ? (
              <form
                className="delivery-form"
                onSubmit={(event) => {
                  event.preventDefault();
                  void saveEdit();
                }}
              >
                <h2 className="delivery-panel__title">Catalog</h2>
                <p className="delivery-lede">Updates the OpsTrellis watch list only. GitHub is not renamed.</p>
                <label className="label">
                  Owner
                  <input className="input" value={draftOwner} onChange={(event) => setDraftOwner(event.target.value.replace(/\s+/g, ''))} autoComplete="off" />
                </label>
                <label className="label">
                  Repository
                  <input className="input" value={draftName} onChange={(event) => setDraftName(event.target.value.replace(/\s+/g, ''))} autoComplete="off" />
                </label>
                <label className="label">
                  Base branch
                  <input className="input" value={draftBase} onChange={(event) => setDraftBase(event.target.value.replace(/\s+/g, ''))} autoComplete="off" />
                </label>
                <div className="portal-page__actions">
                  <button type="submit" className={repoMeta?.merge_tracking !== 'configured' ? 'btn btn-secondary' : 'btn btn-primary'} disabled={saving || !draftOwner.trim() || !draftName.trim()}>
                    {saving ? 'Saving…' : 'Save catalog'}
                  </button>
                </div>
              </form>
            ) : null}
          </section>
        ) : loading ? (
          <p className="delivery-empty">Loading pull requests…</p>
        ) : visible.length === 0 ? (
          <div className="delivery-empty-panel">
            <h2>
              {events.length > 0
                ? 'No pull requests match this filter'
                : section === 'open'
                  ? 'No open pull requests'
                  : 'No merged analyses yet'}
            </h2>
            <p>
              {events.length > 0
                ? 'Clear risk or overdue filters to see the rest of this repository.'
                : section === 'open'
                  ? 'GitHub returned no open PRs for this repository and filter.'
                  : 'Merged analyses appear after a production merge is tracked, or after you import a merged PR.'}
            </p>
          </div>
        ) : (
          <section className="delivery-panel">
            <div className="table-scroll">
              <table className="delivery-table">
                <thead>
                  <tr>
                    <th>Pull request</th>
                    <th>Risk</th>
                    <th>{section === 'open' ? 'CI checks' : 'Merged'}</th>
                    <th>{section === 'open' ? 'Review age' : 'Branch'}</th>
                    {section === 'open' ? <th>Reviewer</th> : null}
                    <th>Change request</th>
                    <th>Action</th>
                  </tr>
                </thead>
                <tbody>
                  {visible.map((item) => {
                    const itemRisk = formatRisk(item.score, item.risk_level);
                    const itemCI = formatCI(item.open_pr?.ci, item.open_pr?.checks);
                    const age = formatReviewAge(item.open_pr?.age_days, item.open_pr?.review_sla);
                    return (
                      <tr key={item.pr_number}>
                        <td>
                          <button type="button" className="delivery-pr-link" onClick={() => reviewEvent(item)}>
                            <span className="delivery-pr-link__title">{item.title || `Pull request #${item.pr_number}`}</span>
                            <span className="delivery-pr-link__meta">#{item.pr_number} · {item.author || 'Unknown'}</span>
                          </button>
                        </td>
                        <td>
                          <span className={`delivery-status delivery-status--${itemRisk.band}`} title={`${itemRisk.scale}. ${itemRisk.note}`}>
                            {itemRisk.label}
                          </span>
                        </td>
                        <td>
                          {section === 'open' ? (
                            <span className={`delivery-status delivery-status--${itemCI.tone}`}>{itemCI.label}</span>
                          ) : (
                            <span className="delivery-status delivery-status--unknown">{formatWhen(item.merged_at)}</span>
                          )}
                        </td>
                        <td>
                          {section === 'open' ? (
                            <>
                              <span>{age.label}</span>
                              {age.overdue ? <span className="delivery-status delivery-status--failed">Overdue</span> : null}
                            </>
                          ) : (
                            <span>{item.head_branch || '—'}</span>
                          )}
                        </td>
                        {section === 'open' ? (
                          <td>
                            {item.open_pr?.awaiting_owner
                              ? <span className="delivery-status delivery-status--pending">Awaiting reviewer</span>
                              : (assignedReviewer(item.author, item.open_pr?.assignees, item.open_pr?.requested_reviewers) || 'Assigned')}
                          </td>
                        ) : null}
                        <td>
                          {item.request_id ? (
                            <Link href={`/changes/${item.request_id}`}>CHG linked</Link>
                          ) : (
                            <span className="delivery-status delivery-status--unknown">Not linked</span>
                          )}
                        </td>
                        <td>
                          <div className="delivery-row-actions">
                            <Link
                              href={item.pipeline?.href || pipelinesHref(owner, repo, item.pr_number)}
                              className="btn btn-secondary btn-sm"
                            >
                              Pipelines
                            </Link>
                            <button type="button" className="btn btn-secondary btn-sm" onClick={() => reviewEvent(item)}>
                              Review
                            </button>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </section>
        )}
      </div>

      <InspectorDrawer
        open={Boolean(selected)}
        onClose={() => setSelected(null)}
        wide
        resetKey={selected?.pr_number}
        eyebrow="Pull request review"
        title={selected ? `#${selected.pr_number} ${selected.title}` : 'Pull request'}
        subtitle={selected ? `${selected.author || 'Unknown'} · ${selected.head_branch || 'branch'} → ${selected.base_branch || 'base'}` : ''}
        footer={selected ? (
          <div className="delivery-drawer-actions">
            <Link href={selected.pipeline?.href || pipelinesHref(owner, repo, selected.pr_number)} className="btn btn-secondary">
              Pipelines
            </Link>
            {selected.pr_url ? (
              <a className="btn btn-secondary" href={selected.pr_url} target="_blank" rel="noreferrer">Open on GitHub</a>
            ) : null}
            {section === 'open' ? (
              <button type="button" className="btn btn-primary" disabled={posting} onClick={() => void postGitHubComment(selected)}>
                {posting ? 'Posting…' : 'Post GitHub comment'}
              </button>
            ) : null}
          </div>
        ) : null}
      >
        {selected && risk && checks ? (
          <div className="delivery-drawer">
            <section>
              <h3>Review</h3>
              <p>{selected.impact?.recommended_action || selected.impact?.summary || selected.summary || 'No review summary yet.'}</p>
              <p className="delivery-table__hint">{risk.label}. {risk.note}</p>
            </section>
            <ReleaseReadinessCard
              readiness={selected.readiness}
              compact
              onAction={(check: ReleaseReadinessCheck) => {
                if (check.action_key === 'link_change') {
                  void suggestTicket(selected.pr_number, needsAck);
                }
              }}
            />
            <section>
              <h3>Change request</h3>
              {selected.request_id ? (
                <p><Link href={`/changes/${selected.request_id}`}>Open linked change</Link></p>
              ) : (
                <div>
                  <p>Not linked. Creating a change does not merge the pull request.</p>
                  {needsAck ? (
                    <label className="label">
                      Acknowledgement reason
                      <input
                        className="input"
                        value={ackReason}
                        onChange={(event) => setAckReason(event.target.value)}
                        placeholder="Why this high-risk change should proceed"
                      />
                    </label>
                  ) : null}
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    disabled={suggestingTicket || (needsAck && !ackReason.trim())}
                    onClick={() => void suggestTicket(selected.pr_number, needsAck)}
                  >
                    {suggestingTicket ? 'Creating…' : needsAck ? 'Acknowledge and create change' : 'Create or link change'}
                  </button>
                  {ticketMessage ? <p>{ticketMessage}</p> : null}
                </div>
              )}
            </section>
            <LinkedJiraWork
              apiUrl={apiUrl}
              source={{
                sourceType: 'pull_request',
                sourceId: selected.pr_number,
                sourceKey: `${owner}/${repo}#${selected.pr_number}`,
                defaultSummary: selected.title,
                defaultDescription: selected.title,
                suggestTitle: selected.title,
                suggestBranch: selected.head_branch,
                suggestBody: selected.summary,
              }}
            />
            <details className="delivery-drawer__more">
              <summary>Checks and verification</summary>
              <p><span className={`delivery-status delivery-status--${checks.tone}`}>{checks.label}</span></p>
              {(selected.open_pr?.checks || []).length ? (
                <ul>
                  {(selected.open_pr?.checks || []).map((check) => {
                    const status = check.status === 'ok' ? 'passed' : (check.status || 'unknown');
                    return (
                      <li key={check.key || check.label}>
                        {check.label}: {status}{check.detail ? ` — ${check.detail}` : ''}
                      </li>
                    );
                  })}
                </ul>
              ) : (
                <p>No GitHub checks on this commit.</p>
              )}
              {selected.open_pr?.review_detail ? <p>{selected.open_pr.review_detail}</p> : null}
              <DeploymentVerificationCard verification={selected.verification} />
            </details>
            <details className="delivery-drawer__more">
              <summary>Technical details</summary>
              <p>
                {selected.commit_count || 0} commits · {selected.file_count || 0} files · +{selected.additions || 0} / −{selected.deletions || 0}
                {selected.impact?.analyzed_at ? ` · analyzed ${formatWhen(selected.impact.analyzed_at)}` : ''}
              </p>
              <p>Head: {selected.head_branch || 'Unknown'}</p>
              {selected.impact?.stack ? <p>Detected stack: {selected.impact.stack}</p> : null}
              {(selected.impact?.files || []).length ? (
                <ul>
                  {(selected.impact?.files || []).slice(0, 8).map((file) => (
                    <li key={file.path}>{file.path}{file.category ? ` · ${file.category}` : ''}</li>
                  ))}
                </ul>
              ) : (
                <p>No file list stored yet.</p>
              )}
              <p>
                <Link href={selected.pipeline?.href || pipelinesHref(owner, repo, selected.pr_number)}>
                  {selected.pipeline?.change_number ? `Runs for ${selected.pipeline.change_number}` : 'Open related pipeline runs'}
                </Link>
                {selected.pipeline?.pipeline_url ? (
                  <>
                    {' · '}
                    <a href={selected.pipeline.pipeline_url} target="_blank" rel="noreferrer">Open recorded run</a>
                  </>
                ) : null}
              </p>
            </details>
            <details className="delivery-drawer__more">
              <summary>Comment preview</summary>
              <pre className="delivery-preview">{commentPreview || 'No comment preview yet.'}</pre>
              {selected.github_post?.error ? <p className="delivery-table__hint">{selected.github_post.error}</p> : null}
            </details>
          </div>
        ) : null}
      </InspectorDrawer>
    </DevOpsLayout>
  );
}
