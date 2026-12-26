import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { ButtonLink, Card, Counts, EmptyState, FilterBar, LoadState, NothingFound, PageHead, type FilterField, type LoadFailure } from '@infragate/ui';
import { CheckPage, CheckTable, CheckTabs, FixFirst, ProblemTable } from '../../../components/appCheck';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { isOpenCheck, openProblem, partName, PARTS, problemMatches, type AppCheck, type Problem } from '../../../lib/appCheck';
import { asRows, queryText, vulnRequest } from '../../../lib/securityVuln';
import { useWorkspaceScope } from '../../../shared-ui/useWorkspaceScope';

const SEVERITIES = [{ value: 'critical', label: 'Critical' }, { value: 'high', label: 'High' }, { value: 'medium', label: 'Medium' }, { value: 'low', label: 'Low' }];
const STATES = [{ value: 'proven', label: 'Proven' }, { value: 'review', label: 'Needs a look' }, { value: 'likely_false', label: 'May be a false alarm' }];
const STATUS = [{ value: '', label: 'Open' }, { value: 'closed', label: 'Closed' }, { value: 'all', label: 'All' }];

export default function CheckMyAppPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const projectId = scope.projectId;
  const [checks, setChecks] = useState<AppCheck[] | null>(null);
  const [problems, setProblems] = useState<Problem[] | null>(null);
  const [failure, setFailure] = useState<LoadFailure | null>(null);

  const load = useCallback(async () => {
    const query = projectId ? `&project_id=${projectId}` : '';
    const [checkAnswer, problemAnswer] = await Promise.all([
      vulnRequest(apiUrl, `/api/devops/checks?${query.slice(1)}`),
      vulnRequest(apiUrl, `/api/devops/checks/problems?status=all${query}`),
    ]).catch(() => [{ status: 0, body: {} as Record<string, unknown> }, { status: 0, body: {} as Record<string, unknown> }]);
    const wrong = [checkAnswer, problemAnswer].find((answer) => answer.status !== 200);
    setFailure(wrong ? { label: 'the checks', status: wrong.status || undefined, message: 'request failed' } : null);
    if (checkAnswer.status === 200) setChecks(asRows<AppCheck>(checkAnswer.body.checks));
    if (problemAnswer.status === 200) setProblems(asRows<Problem>(problemAnswer.body.problems));
  }, [apiUrl, projectId]);

  useEffect(() => {
    void load();
  }, [load]);

  const running = checks?.some(isOpenCheck);
  useEffect(() => {
    if (!running) return undefined;
    const timer = window.setInterval(() => void load(), 5000);
    return () => window.clearInterval(timer);
  }, [load, running]);

  const get = (key: string) => (router.isReady ? queryText(router.query[key]) : '');
  const set = (changes: Record<string, string>) => {
    const query = Object.fromEntries(Object.entries({ ...router.query, ...changes }).filter(([, value]) => value));
    void router.replace({ pathname: '/security/check', query }, undefined, { shallow: true });
  };
  const filters = { words: get('q'), severity: get('severity'), part: get('part'), state: get('proof'), status: get('status') };
  const field = (key: string, label: string, value: string, options: { value: string; label: string }[]): FilterField => ({ key, label, value, options, multiple: true, onChange: (next) => set({ [key]: next }) });
  const fields: FilterField[] = [
    field('severity', 'Severity', filters.severity, SEVERITIES),
    field('part', 'Part', filters.part, Object.keys(PARTS).map((value) => ({ value, label: partName(value) }))),
    field('proof', 'Proof', filters.state, STATES),
    { key: 'status', label: 'State', value: filters.status, options: STATUS, onChange: (next) => set({ status: next }), always: true },
  ];
  const search = { value: filters.words, onChange: (words: string) => set({ q: words }), placeholder: 'Search problems' };
  const clear = () => set({ q: '', severity: '', part: '', proof: '', status: '' });
  const shown = problems?.filter((problem) => problemMatches(problem, filters)) || [];
  const open = useMemo(() => problems?.filter(openProblem) || [], [problems]);
  const never = checks?.length === 0 && problems?.length === 0;

  return (
    <CheckPage title="Check my app">
      <PageHead eyebrow="Security" title="Check my app" subtitle="Give a web address or a repository. See what is weak, what to fix first, and how." actions={never ? null : <ButtonLink look="primary" href="/security/check/new">Start a check</ButtonLink>} />
      <CheckTabs current="/security/check" />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!checks && !failure ? <Card aria-label="Problems" loading /> : null}
      {never ? (
        <EmptyState
          title="Nothing has been checked yet"
          body="The first check only reads. It never changes your app and takes about five minutes."
          steps={['Enter the address of your site, or choose a repository.', 'Confirm that you may check it.', 'See the three problems to fix first.']}
          action={<ButtonLink look="primary" href="/security/check/new">Start a check</ButtonLink>}
        />
      ) : null}
      {problems && checks && !never ? (
        <>
          <Counts
            label="Open problems"
            items={[
              { label: 'Open problems', value: open.length },
              { label: 'Critical and high', value: open.filter((one) => one.severity === 'critical' || one.severity === 'high').length, act: true },
              { label: 'Used in attacks', value: open.filter((one) => one.used_in_attacks).length, act: true },
              { label: 'No owner', value: open.filter((one) => !one.owner).length },
            ]}
          />
          <FixFirst problems={open} />
          <section className="portal-surface" aria-labelledby="all-problems">
            <h2 className="portal-surface__title" id="all-problems">All problems</h2>
            <FilterBar noun="problem" count={shown.length} total={problems.length} search={search} fields={fields} onClear={clear} old={null} />
            {shown.length ? <ProblemTable rows={shown} /> : filters.words || filters.severity || filters.part || filters.state || filters.status ? (
              <NothingFound nouns="problems" search={search} fields={fields} onClear={clear} />
            ) : <EmptyState title="No open problems" body="Nothing is open in what was checked so far." action={<ButtonLink href="/security/check/new">Check another place</ButtonLink>} />}
          </section>
          <section className="portal-surface" aria-labelledby="last-checks">
            <h2 className="portal-surface__title" id="last-checks">Last checks</h2>
            {checks.length ? <CheckTable rows={checks} /> : <EmptyState title="No checks yet" body="These problems came from package scans." action={<ButtonLink href="/security/check/new">Start a check</ButtonLink>} />}
          </section>
        </>
      ) : null}
    </CheckPage>
  );
}
