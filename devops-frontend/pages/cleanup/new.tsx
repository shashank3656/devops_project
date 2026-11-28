import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  CleanupCandidate,
  canManageCleanup,
  depLabel,
  formatCleanupCost,
  formatCleanupSelectedCost,
  isCleanupFixture,
  isConcreteCleanupEnvironment,
  resourceTypeLabel,
  scopeHref,
} from '../../lib/cleanup';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';

const TOKEN_KEY = 'devops_token';

export default function CleanupNewPlanPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const [candidates, setCandidates] = useState<CleanupCandidate[]>([]);
  const [selected, setSelected] = useState<number[]>([]);
  const [title, setTitle] = useState('Retirement plan');
  const [rationale, setRationale] = useState('');
  const [backupRefs, setBackupRefs] = useState('');
  const [ack, setAck] = useState(false);
  const [iacConfirm, setIacConfirm] = useState(false);
  const [activityConfirm, setActivityConfirm] = useState(false);
  const [windowStart, setWindowStart] = useState('');
  const [windowEnd, setWindowEnd] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [canManage, setCanManage] = useState(false);
  const [noAccounts, setNoAccounts] = useState(false);
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    setCanManage(canManageCleanup());
  }, []);

  const { allowLeave } = useUnsavedChanges(
    Boolean(
      canManage
      && !noAccounts
      && (
        selected.length
        || rationale.trim()
        || backupRefs.trim()
        || ack
        || iacConfirm
        || activityConfirm
        || windowStart
        || windowEnd
        || (title.trim() && title.trim() !== 'Retirement plan')
      ),
    ),
  );

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = isConcreteCleanupEnvironment(scope.environment)
    ? scope.environment
    : typeof router.query.environment === 'string'
      ? router.query.environment
      : '';
  const seedCandidate = typeof router.query.candidate_id === 'string' ? Number(router.query.candidate_id) : 0;

  const load = useCallback(async () => {
    if (!apiUrl || !projectId) {
      setLoaded(true);
      return;
    }
    const params = new URLSearchParams({ project_id: String(projectId) });
    if (environment) params.set('environment', environment);
    const headers = { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` };
    const [workspaceRes, candidatesRes] = await Promise.all([
      fetch(`${apiUrl}/api/cleanup?${params}`, { headers }),
      fetch(`${apiUrl}/api/cleanup/candidates?${params}`, { headers }),
    ]);
    const workspace = await workspaceRes.json().catch(() => ({}));
    const data = await candidatesRes.json().catch(() => ({}));
    if (!workspaceRes.ok) throw new Error(workspace.error || 'Cleanup workspace could not be loaded.');
    if (!candidatesRes.ok) throw new Error(data.error || 'Candidates could not be loaded.');
    setNoAccounts(String(workspace.summary?.inventory_coverage || '') === 'no_accounts');
    const rows: CleanupCandidate[] = Array.isArray(data.candidates) ? data.candidates : [];
    setCandidates(rows.filter((c) => (
      ['retirement_proposed', 'owner_review', 'investigating'].includes(c.review_state)
      && !isCleanupFixture(c)
      && !c.is_fixture
    )));
    setLoaded(true);
  }, [apiUrl, environment, projectId]);

  useEffect(() => {
    load().catch((err) => setError(err instanceof Error ? err.message : 'Candidates could not be loaded.'));
  }, [load]);

  useEffect(() => {
    if (seedCandidate <= 0) return;
    if (candidates.some((c) => c.id === seedCandidate)) {
      setSelected([seedCandidate]);
      return;
    }
    // Ignore fixture / ineligible deep-links that are filtered out of the draft target list.
    setSelected((prev) => prev.filter((id) => id !== seedCandidate));
  }, [candidates, seedCandidate]);

  const estimated = useMemo(() => {
    const picked = candidates.filter((c) => selected.includes(c.id));
    if (picked.length === 0) return null;
    let sum = 0;
    let known = 0;
    for (const c of picked) {
      const value = Number(c.estimated_cost_monthly);
      if (c.estimated_cost_monthly == null || Number.isNaN(value)) continue;
      sum += value;
      known += 1;
    }
    // Only report a calculated total when every selected target has an estimate.
    return known === picked.length ? sum : null;
  }, [candidates, selected]);

  const toggle = (id: number) => {
    setSelected((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const createPlan = async () => {
    if (!apiUrl || !projectId || !canManage) return;
    if (windowStart && windowEnd && new Date(windowEnd) <= new Date(windowStart)) {
      setError('Execution window end must be after the start.');
      return;
    }
    setBusy(true);
    setError('');
    try {
      const safety: string[] = [];
      if (iacConfirm) safety.push('iac_unmanaged');
      if (activityConfirm) safety.push('activity_reviewed');
      const response = await fetch(`${apiUrl}/api/cleanup/plans`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          environment,
          title,
          rationale,
          candidate_ids: selected,
          backup_refs: backupRefs,
          irreversibility_ack: ack,
          safety_confirmations: safety,
          dependency_evidence: safety.length
            ? 'Operator confirmed safety acknowledgements on the retirement draft.'
            : '',
          execution_window_start: windowStart ? new Date(windowStart).toISOString() : '',
          execution_window_end: windowEnd ? new Date(windowEnd).toISOString() : '',
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Plan could not be created.');
      allowLeave();
      const planId = data.plan?.id;
      if (planId) {
        await router.push(scopeHref(`/cleanup/plan/${planId}`, projectId, environment));
        return;
      }
      await router.push(scopeHref('/cleanup', projectId, environment));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Plan could not be created.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <DevOpsLayout>
      <Head>
        <title>Propose retirement — Cleanup</title>
      </Head>
      <div className="crcl-page">
        <header className="crcl-header">
          <div>
            <p className="crcl-eyebrow"><Link href={scopeHref('/cleanup', projectId, environment)}>Cleanup</Link></p>
            <h1>Propose retirement</h1>
            <p className="crcl-subtitle">
              Creating a draft binds exact resource IDs and acknowledgements. It does not approve or execute deletion.
              Approval and live execution remain separately gated.
            </p>
          </div>
        </header>

        {error && <div className="crcl-notice crcl-notice--critical" role="alert">{error}</div>}

        {!canManage && (
          <div className="crcl-notice crcl-notice--warning" role="status">
            Viewers can review Cleanup but cannot propose retirement plans. Ask an operator or manager for write access.
          </div>
        )}

        {!loaded ? (
          <p className="crcl-muted">Loading</p>
        ) : noAccounts ? (
          <div className="crcl-empty">
            <h3>Connect a cloud account first</h3>
            <p>
              Retirement drafts need onboarded cloud accounts and reviewed candidates.
              Connect an account, run a scan, then return here after owner review.
            </p>
            <div className="crcl-header-actions">
              <Link className="btn btn-primary" href="/cloud-accounts">Connect cloud account</Link>
              <Link className="btn btn-secondary crcl-btn-secondary" href={scopeHref('/cleanup', projectId, environment)}>
                Return to Cleanup
              </Link>
            </div>
          </div>
        ) : candidates.length === 0 ? (
          <div className="crcl-empty">
            <h3>No eligible retirement targets</h3>
            <p>
              There are no eligible candidates in investigate, owner review, or retirement-proposed state for this scope.
              Review candidates from Cleanup first, then return to create a draft.
            </p>
            <Link className="btn btn-primary" href={scopeHref('/cleanup', projectId, environment)}>
              Return to Cleanup
            </Link>
          </div>
        ) : (
        <section className="crcl-form crcl-form--wide">
          <h2>Targets</h2>
          <p className="crcl-helper">
            Sample resources are excluded. Draft creation is distinct from approval eligibility.
          </p>
          <div className="crcl-table-wrap">
            <table className="crcl-table">
              <thead>
                <tr>
                  <th />
                  <th>Resource</th>
                  <th>Account / region</th>
                  <th>Safety summary</th>
                  <th>Est. cost</th>
                </tr>
              </thead>
              <tbody>
                {candidates.map((c) => {
                  const evidenceAge = c.updated_at ? new Date(c.updated_at).toLocaleString() : '—';
                  const coverage = String(c.dependency_coverage || 'unknown').toLowerCase();
                  return (
                    <tr key={c.id}>
                      <td>
                        <input
                          type="checkbox"
                          checked={selected.includes(c.id)}
                          onChange={() => toggle(c.id)}
                          aria-label={`Select ${c.resource_id}`}
                        />
                      </td>
                      <td>
                        <div>{c.display_name || c.resource_id}</div>
                        <div className="crcl-muted">{resourceTypeLabel(c.resource_type)}</div>
                        <div className="crcl-mono crcl-nowrap">{c.resource_id}</div>
                        <Link className="crcl-inline-link" href={scopeHref(`/cleanup/${c.id}`, projectId, environment)}>
                          Open evidence
                        </Link>
                      </td>
                      <td>
                        <div className="crcl-stack-cell">
                          <span>{c.account_id || (c.cloud_account_id ? `Account #${c.cloud_account_id}` : 'Unlinked account')}</span>
                          <span className="crcl-region">{c.region || '—'}</span>
                        </div>
                        {!c.owner_name ? (
                          <div className="crcl-badge crcl-badge--warning">Unresolved owner</div>
                        ) : (
                          <div className="crcl-muted">Owner: {c.owner_name}</div>
                        )}
                      </td>
                      <td>
                        <div>Deps: {depLabel(c.dependency_coverage)}</div>
                        <div className="crcl-muted">
                          Evidence: {c.evidence_complete ? 'Complete' : 'Incomplete'} · last checked {evidenceAge}
                        </div>
                        {coverage === 'blocked' || coverage === 'unknown' || !c.evidence_complete || !c.owner_name ? (
                          <ul className="crcl-blocker-list">
                            {!c.evidence_complete && <li>Incomplete evidence window</li>}
                            {coverage === 'blocked' && <li>Blocked dependency checks</li>}
                            {coverage === 'unknown' && <li>Unknown dependency coverage</li>}
                            {!c.owner_name && <li>Unresolved owner</li>}
                          </ul>
                        ) : (
                          <div className="crcl-muted">No list-level blockers — recheck on plan preflight</div>
                        )}
                      </td>
                      <td>{formatCleanupCost(c.estimated_cost_monthly, c.cost_currency, c.cost_confidence)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          <label>
            <span className="crcl-label-text">Title <abbr title="required">*</abbr></span>
            <input value={title} onChange={(e) => setTitle(e.target.value)} required />
          </label>
          <label>
            <span className="crcl-label-text">Rationale <abbr title="required">*</abbr></span>
            <textarea value={rationale} onChange={(e) => setRationale(e.target.value)} rows={4} required />
          </label>
          <label>
            <span className="crcl-label-text">Backup / restore references</span>
            <textarea
              value={backupRefs}
              onChange={(e) => setBackupRefs(e.target.value)}
              rows={2}
              placeholder="Snapshot IDs, AMI, restore runbook URL"
            />
            <span className="crcl-helper">Document recovery limits. Backup existence does not prove restore success.</span>
          </label>
          <label>
            <span className="crcl-label-text">Execution window start</span>
            <input type="datetime-local" value={windowStart} onChange={(e) => setWindowStart(e.target.value)} />
            <span className="crcl-helper">Times are interpreted in your local timezone ({Intl.DateTimeFormat().resolvedOptions().timeZone}).</span>
          </label>
          <label>
            <span className="crcl-label-text">Execution window end</span>
            <input type="datetime-local" value={windowEnd} onChange={(e) => setWindowEnd(e.target.value)} />
          </label>
          <fieldset className="crcl-ack-fieldset">
            <legend>Safety acknowledgements <abbr title="required">*</abbr></legend>
            <label className="crcl-check">
              <input type="checkbox" checked={iacConfirm} onChange={(e) => setIacConfirm(e.target.checked)} />
              IaC: these resources are not infrastructure-as-code managed, or the change is already applied in the source of truth.
            </label>
            <label className="crcl-check">
              <input type="checkbox" checked={activityConfirm} onChange={(e) => setActivityConfirm(e.target.checked)} />
              Activity: I reviewed activity evidence for the observation window (incomplete evidence is not a pass).
            </label>
            <label className="crcl-check">
              <input type="checkbox" checked={ack} onChange={(e) => setAck(e.target.checked)} />
              Irreversible effect: I acknowledge delete/release may be unrecoverable for the exact listed resources.
            </label>
          </fieldset>
          <p className="crcl-helper">
            Estimated marginal cost for selected targets:{' '}
            {formatCleanupSelectedCost(estimated, 'USD', selected.length)}
          </p>
          <div className="crcl-header-actions">
            <Link className="btn btn-secondary crcl-btn-secondary" href={scopeHref('/cleanup', projectId, environment)}>Cancel</Link>
            <button
              type="button"
              className="btn btn-primary"
              disabled={!canManage || busy || !ack || !iacConfirm || !activityConfirm || selected.length === 0 || !projectId || !title.trim() || !rationale.trim()}
              onClick={createPlan}
            >
              {busy ? 'Creating draft…' : 'Create retirement draft'}
            </button>
          </div>
        </section>
        )}
      </div>
    </DevOpsLayout>
  );
}
