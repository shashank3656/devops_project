import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  CleanupCandidate,
  formatCleanupCost,
  isConcreteCleanupEnvironment,
  scopeHref,
} from '../../lib/cleanup';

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
  const [safetyConfirm, setSafetyConfirm] = useState(false);
  const [windowStart, setWindowStart] = useState('');
  const [windowEnd, setWindowEnd] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = isConcreteCleanupEnvironment(scope.environment)
    ? scope.environment
    : typeof router.query.environment === 'string'
      ? router.query.environment
      : '';
  const seedCandidate = typeof router.query.candidate_id === 'string' ? Number(router.query.candidate_id) : 0;

  const load = useCallback(async () => {
    if (!apiUrl || !projectId) return;
    const params = new URLSearchParams({ project_id: String(projectId) });
    if (environment) params.set('environment', environment);
    const response = await fetch(`${apiUrl}/api/cleanup/candidates?${params}`, {
      headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data.error || 'Candidates could not be loaded.');
    const rows: CleanupCandidate[] = Array.isArray(data.candidates) ? data.candidates : [];
    setCandidates(rows.filter((c) => ['retirement_proposed', 'owner_review', 'investigating'].includes(c.review_state)));
  }, [apiUrl, environment, projectId]);

  useEffect(() => {
    load().catch((err) => setError(err instanceof Error ? err.message : 'Candidates could not be loaded.'));
  }, [load]);

  useEffect(() => {
    if (seedCandidate > 0) setSelected([seedCandidate]);
  }, [seedCandidate]);

  const estimated = useMemo(() => {
    return candidates
      .filter((c) => selected.includes(c.id))
      .reduce((sum, c) => sum + (Number(c.estimated_cost_monthly) || 0), 0);
  }, [candidates, selected]);

  const toggle = (id: number) => {
    setSelected((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const createPlan = async () => {
    if (!apiUrl || !projectId) return;
    setBusy(true);
    setError('');
    try {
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
          safety_confirmations: safetyConfirm
            ? ['iac_unmanaged', 'activity_reviewed']
            : [],
          dependency_evidence: safetyConfirm
            ? 'Operator confirmed unmanaged IaC and reviewed activity evidence.'
            : '',
          execution_window_start: windowStart ? new Date(windowStart).toISOString() : '',
          execution_window_end: windowEnd ? new Date(windowEnd).toISOString() : '',
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Plan could not be created.');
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
              Bind exact resource IDs, dependency evidence, backup references, and irreversibility acknowledgement.
              Backup existence does not prove restore success. Execution requires Phase 3 flags and approval.
            </p>
          </div>
        </header>

        {error && <div className="crcl-notice crcl-notice--critical" role="alert">{error}</div>}

        <section className="crcl-form crcl-form--wide">
          <h2>Targets</h2>
          {candidates.length === 0 ? (
            <p className="crcl-muted">No candidates in owner review / retirement-proposed state for this scope.</p>
          ) : (
            <div className="crcl-table-wrap">
              <table className="crcl-table">
                <thead>
                  <tr>
                    <th />
                    <th>Resource</th>
                    <th>Dependencies</th>
                    <th>Est. cost</th>
                  </tr>
                </thead>
                <tbody>
                  {candidates.map((c) => (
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
                        <div className="crcl-mono">{c.display_name}</div>
                        <div className="crcl-muted">{c.resource_id}</div>
                      </td>
                      <td>{c.dependency_coverage}</td>
                      <td>{formatCleanupCost(c.estimated_cost_monthly, c.cost_currency, c.cost_confidence)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          <label>
            <span className="crcl-label-text">Title</span>
            <input value={title} onChange={(e) => setTitle(e.target.value)} />
          </label>
          <label>
            <span className="crcl-label-text">Rationale</span>
            <textarea value={rationale} onChange={(e) => setRationale(e.target.value)} rows={4} />
          </label>
          <label>
            <span className="crcl-label-text">Backup / restore references</span>
            <textarea
              value={backupRefs}
              onChange={(e) => setBackupRefs(e.target.value)}
              rows={2}
              placeholder="Snapshot IDs, AMI, restore runbook URL"
            />
            <span className="crcl-helper">Document recovery limits. Deleted disk data may depend on verified backups; released addresses may be unrecoverable.</span>
          </label>
          <label>
            <span className="crcl-label-text">Execution window start (optional)</span>
            <input type="datetime-local" value={windowStart} onChange={(e) => setWindowStart(e.target.value)} />
          </label>
          <label>
            <span className="crcl-label-text">Execution window end (optional)</span>
            <input type="datetime-local" value={windowEnd} onChange={(e) => setWindowEnd(e.target.value)} />
          </label>
          <label className="crcl-check">
            <input type="checkbox" checked={safetyConfirm} onChange={(e) => setSafetyConfirm(e.target.checked)} />
            I confirm these resources are not IaC-managed (or change is applied in source of truth) and activity evidence was reviewed for the full window.
          </label>
          <label className="crcl-check">
            <input type="checkbox" checked={ack} onChange={(e) => setAck(e.target.checked)} />
            I acknowledge irreversible effects for the exact listed resources. Recovery may be impossible after release/delete.
          </label>
          <p className="crcl-helper">Estimated marginal cost for selected targets: {formatCleanupCost(estimated)}</p>
          <div className="crcl-header-actions">
            <Link className="btn btn-secondary" href={scopeHref('/cleanup', projectId, environment)}>Cancel</Link>
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy || !ack || !safetyConfirm || selected.length === 0 || !projectId}
              onClick={createPlan}
            >
              {busy ? 'Creating…' : 'Create retirement plan'}
            </button>
          </div>
        </section>
      </div>
    </DevOpsLayout>
  );
}
