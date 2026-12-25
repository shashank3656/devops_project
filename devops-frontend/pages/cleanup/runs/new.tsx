import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../../components/DevOpsLayout';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { StepFooter, Stepper, useWorkspaceScope } from '@infragate/ui';
import {
  CleanupAccountOption,
  canManageCleanup,
  isConcreteCleanupEnvironment,
  scopeHref,
} from '../../../lib/cleanup';
import { useUnsavedChanges } from '../../../lib/useUnsavedChanges';

const TOKEN_KEY = 'devops_token';
const RULES = [
  { id: 'unattached_volume', label: 'Unattached block volumes' },
  { id: 'unassociated_static_address', label: 'Unassociated static addresses' },
];

const STEPS = [
  { id: 'accounts', label: 'Cloud accounts' },
  { id: 'regions', label: 'Regions' },
  { id: 'rules', label: 'Rules' },
  { id: 'review', label: 'Review' },
];

export default function CleanupNewRunPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const [accounts, setAccounts] = useState<CleanupAccountOption[]>([]);
  const [selectedAccounts, setSelectedAccounts] = useState<number[]>([]);
  const [selectedRegions, setSelectedRegions] = useState<string[]>([]);
  const [selectedRules, setSelectedRules] = useState<string[]>(RULES.map((r) => r.id));
  const [windowDays, setWindowDays] = useState('14');
  const [step, setStep] = useState(0);
  const [error, setError] = useState('');
  const [stepError, setStepError] = useState('');
  const [busy, setBusy] = useState(false);
  const [canManage, setCanManage] = useState(false);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = isConcreteCleanupEnvironment(scope.environment)
    ? scope.environment
    : typeof router.query.environment === 'string'
      ? router.query.environment
      : '';

  useEffect(() => {
    setCanManage(canManageCleanup());
  }, []);

  const { allowLeave } = useUnsavedChanges(
    Boolean(canManage && (selectedAccounts.length || selectedRegions.length || step > 0 || windowDays !== '14')),
  );

  const loadAccounts = useCallback(async () => {
    if (!apiUrl || !projectId) return;
    const response = await fetch(`${apiUrl}/api/cleanup/accounts?project_id=${projectId}`, {
      headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data.error || 'Cloud accounts could not be loaded.');
    setAccounts(Array.isArray(data.accounts) ? data.accounts : []);
  }, [apiUrl, projectId]);

  useEffect(() => {
    loadAccounts().catch((err) => setError(err instanceof Error ? err.message : 'Cloud accounts could not be loaded.'));
  }, [loadAccounts]);

  const regionOptions = useMemo(() => {
    const set = new Set<string>();
    accounts.filter((a) => selectedAccounts.includes(a.id)).forEach((a) => (a.regions || []).forEach((r) => set.add(r)));
    return Array.from(set);
  }, [accounts, selectedAccounts]);

  useEffect(() => {
    setSelectedRegions((prev) => prev.filter((r) => regionOptions.includes(r)));
  }, [regionOptions]);

  const toggleAccount = (id: number) => {
    setSelectedAccounts((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };
  const toggleRegion = (region: string) => {
    setSelectedRegions((prev) => (prev.includes(region) ? prev.filter((x) => x !== region) : [...prev, region]));
  };
  const toggleRule = (rule: string) => {
    setSelectedRules((prev) => (prev.includes(rule) ? prev.filter((x) => x !== rule) : [...prev, rule]));
  };

  const goTo = (next: number) => {
    setStepError('');
    setStep(next);
  };
  const goNext = () => {
    const missing = [
      selectedAccounts.length ? '' : 'Choose at least one cloud account.',
      selectedRegions.length ? '' : 'Choose at least one region.',
      selectedRules.length ? '' : 'Choose at least one rule.',
    ][step];
    if (missing) setStepError(missing);
    else goTo(step + 1);
  };

  const startRun = async () => {
    if (!apiUrl || !projectId || !canManage) return;
    setBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/runs`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          environment,
          cloud_account_ids: selectedAccounts,
          regions: selectedRegions,
          rules: selectedRules,
          evidence_window_days: Number(windowDays) || 14,
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Cleanup run could not be started.');
      allowLeave();
      const runId = data.run?.id;
      if (runId) {
        await router.push(scopeHref(`/cleanup/runs/${runId}`, projectId, environment));
        return;
      }
      await router.push(scopeHref('/cleanup', projectId, environment));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Cleanup run could not be started.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <DevOpsLayout>
      <Head><title>Run cleanup scan — Cleanup</title></Head>
      <div className="crcl-page">
        <header className="crcl-header">
          <div>
            <p className="crcl-eyebrow"><Link href={scopeHref('/cleanup', projectId, environment)}>Cleanup</Link></p>
            <h1>Run cleanup scan</h1>
            <p className="crcl-subtitle">
              Select onboarded cloud accounts, regions, and rules. This is a manual discovery run — it suggests candidates and does not delete resources.
            </p>
          </div>
          <Link className="btn btn-secondary crcl-btn-secondary" href={scopeHref('/cleanup', projectId, environment)}>Cancel</Link>
        </header>

        {error && <div className="crcl-notice crcl-notice--critical" role="alert">{error}</div>}

        {!canManage && (
          <div className="crcl-notice crcl-notice--warning" role="status">
            Viewers can review Cleanup but cannot start discovery scans. Ask an operator or manager for write access.
          </div>
        )}

        {!projectId && (
          <div className="crcl-notice crcl-notice--warning">Select a project in the workspace header first.</div>
        )}

        {accounts.length === 0 && projectId && (
          <div className="crcl-empty">
            <h3>No cloud accounts connected</h3>
            <p>Cleanup discovery requires an onboarded cloud account for this project.</p>
            <Link className="btn btn-primary" href="/cloud-accounts">Open cloud accounts</Link>
          </div>
        )}

        {accounts.length > 0 && (
          <section className="portal-surface onboard-wizard">
            <Stepper steps={STEPS} current={STEPS[step].id} onSelect={busy ? undefined : (id) => goTo(STEPS.findIndex((item) => item.id === id))} />
            <div className="crcl-form">

            {step === 0 && (
              <>
                <h2>Cloud accounts</h2>
                <p className="crcl-helper">Only onboarded accounts visible to your teams are listed. Disabled/error accounts can be selected but will be skipped with a recorded reason.</p>
                <div className="crcl-table-wrap">
                  <table className="crcl-table">
                    <thead>
                      <tr>
                        <th />
                        <th>Account</th>
                        <th>Provider</th>
                        <th>Status</th>
                        <th>Environments</th>
                      </tr>
                    </thead>
                    <tbody>
                      {accounts.map((acct) => (
                        <tr key={acct.id}>
                          <td>
                            <input
                              type="checkbox"
                              checked={selectedAccounts.includes(acct.id)}
                              onChange={() => toggleAccount(acct.id)}
                              aria-label={`Select ${acct.display_name || acct.account_id}`}
                            />
                          </td>
                          <td>
                            <div>{acct.display_name || acct.account_id}</div>
                            <div className="crcl-mono crcl-muted">{acct.account_id}</div>
                          </td>
                          <td>{acct.provider}</td>
                          <td>{acct.status}</td>
                          <td>{(acct.environments || []).join(', ') || '—'}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </>
            )}

            {step === 1 && (
              <>
                <h2>Regions</h2>
                <p className="crcl-helper">Regions come from inventory observed for the selected accounts, with pilot defaults when inventory is empty.</p>
                {regionOptions.length === 0 ? (
                  <p className="crcl-muted">Select at least one account on the previous step.</p>
                ) : (
                  <div className="crcl-check-grid">
                    {regionOptions.map((region) => (
                      <label key={region} className="crcl-check">
                        <input type="checkbox" checked={selectedRegions.includes(region)} onChange={() => toggleRegion(region)} />
                        {region}
                      </label>
                    ))}
                  </div>
                )}
              </>
            )}

            {step === 2 && (
              <>
                <h2>Rules & evidence window</h2>
                <div className="crcl-check-grid">
                  {RULES.map((rule) => (
                    <label key={rule.id} className="crcl-check">
                      <input type="checkbox" checked={selectedRules.includes(rule.id)} onChange={() => toggleRule(rule.id)} />
                      {rule.label}
                    </label>
                  ))}
                </div>
                <label>
                  <span className="crcl-label-text">Evidence window (days)</span>
                  <input value={windowDays} onChange={(e) => setWindowDays(e.target.value)} inputMode="numeric" />
                  <span className="crcl-helper">Configurable threshold — not automatic permission to delete.</span>
                </label>
              </>
            )}

            {step === 3 && (
              <>
                <h2>Review & start</h2>
                <dl className="crcl-review">
                  <div><dt>Accounts</dt><dd>{selectedAccounts.length}</dd></div>
                  <div><dt>Regions</dt><dd>{selectedRegions.join(', ') || '—'}</dd></div>
                  <div><dt>Rules</dt><dd>{selectedRules.map((id) => RULES.find((r) => r.id === id)?.label || id).join(', ') || '—'}</dd></div>
                  <div><dt>Evidence window</dt><dd>{windowDays} days</dd></div>
                </dl>
                <div className="crcl-notice crcl-notice--info">
                  This run only discovers candidates for owner review. It will not delete or quarantine cloud resources.
                </div>
              </>
            )}

            </div>
            {stepError ? <div className="alert alert-error onboard-step-error" role="alert">{stepError}</div> : null}
            <StepFooter steps={STEPS} current={STEPS[step].id} onBack={() => goTo(step - 1)} busy={busy}>
              {step < 3 ? (
                <button type="button" className="btn btn-primary" onClick={goNext}>
                  Continue
                </button>
              ) : (
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={!canManage || busy || selectedAccounts.length === 0 || selectedRegions.length === 0 || selectedRules.length === 0}
                  onClick={startRun}
                >
                  {busy ? 'Starting…' : 'Start scan'}
                </button>
              )}
            </StepFooter>
          </section>
        )}
      </div>
    </DevOpsLayout>
  );
}
