import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { ButtonLink, Card, EmptyState, FilterBar, LoadState, MoreDetails, NothingFound, PageHead, SegmentedControl, type FilterField, type LoadFailure } from '@infragate/ui';
import { AppCards, CheckPage, CheckTable, FixList } from '../../../components/appCheck';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { appFinder, appsOf, fixesOf, inView, isOpenCheck, partName, PARTS, problemMatches, type AppCheck, type AttackRoute, type FixView, type Problem } from '../../../lib/appCheck';
import { asRows, queryText, vulnRequest } from '../../../lib/securityVuln';
import { useWorkspaceScope } from '../../../shared-ui/useWorkspaceScope';

const STATES = [{ value: 'proven', label: 'Proven' }, { value: 'review', label: 'Needs a look' }, { value: 'likely_false', label: 'May be a false alarm' }];
const VIEWS: { value: FixView; label: string; hint: string; empty: string }[] = [
  { value: 'now', label: 'Fix now', hint: 'Critical and high problems. The first one is the most urgent.', empty: 'Nothing critical or high is open in what was checked.' },
  { value: 'later', label: 'Fix later', hint: 'Medium and low problems, and problems nobody has rated yet.', empty: 'Nothing is waiting here.' },
  { value: 'incidents', label: 'Incidents', hint: 'Problems that people work on now as an incident.', empty: 'No open problem has an open incident.' },
  { value: 'closed', label: 'Closed', hint: 'Fixed, accepted for now, or not a real problem.', empty: 'Nothing has been closed yet.' },
];

export default function CheckMyAppPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const projectId = scope.projectId;
  const [checks, setChecks] = useState<AppCheck[] | null>(null);
  const [problems, setProblems] = useState<Problem[] | null>(null);
  const [routes, setRoutes] = useState<AttackRoute[]>([]);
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
    if (problemAnswer.status === 200) {
      setProblems(asRows<Problem>(problemAnswer.body.problems));
      setRoutes(asRows<AttackRoute>(problemAnswer.body.routes));
    }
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
  const queryWith = (changes: Record<string, string>) => Object.fromEntries(Object.entries({ ...router.query, ...changes }).filter(([, value]) => value)) as Record<string, string>;
  const set = (changes: Record<string, string>) => void router.replace({ pathname: '/security/check', query: queryWith(changes) }, undefined, { shallow: true });
  const hrefOf = (app: string) => {
    const query = new URLSearchParams(queryWith({ app, view: '' })).toString();
    return `/security/check${query ? `?${query}` : ''}`;
  };

  const find = useMemo(() => appFinder(checks || [], problems || []), [checks, problems]);
  const apps = useMemo(() => appsOf(checks || [], problems || []), [checks, problems]);
  const app = apps.find((one) => one.key === get('app'));
  const filters = { words: get('q'), part: get('part'), state: get('proof') };
  const inApp = problems?.filter((problem) => !app || find(problem).key === app.key) || [];
  const fixes = fixesOf(inApp.filter((problem) => problemMatches(problem, filters)));
  const counts = Object.fromEntries(VIEWS.map(({ value }) => [value, fixes.filter((fix) => inView(fix, value)).length])) as Record<FixView, number>;
  // Without a choice, open the first part that has something in it.
  const view = VIEWS.find((one) => one.value === get('view'))?.value || (counts.now || !counts.later ? 'now' : 'later');
  const shown = fixes.filter((fix) => inView(fix, view));
  const ways = routes.filter((route) => !app || route.steps.some((step) => inApp.some((problem) => problem.id === step.id)));
  const toDo = apps.reduce((sum, one) => sum + one.now, 0);

  const field = (key: string, label: string, value: string, options: { value: string; label: string }[]): FilterField => ({ key, label, value, options, multiple: true, onChange: (next) => set({ [key]: next }) });
  const fields: FilterField[] = [field('part', 'Part', filters.part, Object.keys(PARTS).map((value) => ({ value, label: partName(value) }))), field('proof', 'Proof', filters.state, STATES)];
  const search = { value: filters.words, onChange: (words: string) => set({ q: words }), placeholder: 'Search by problem, file or owner' };
  const clear = () => set({ q: '', part: '', proof: '' });
  const filtered = Boolean(filters.words || filters.part || filters.state);
  const never = checks?.length === 0 && problems?.length === 0;
  const last = app?.last[0];

  return (
    <CheckPage title="Check my app">
      <PageHead
        eyebrow="Security"
        title="Check my app"
        subtitle={never || !problems ? 'Give a web address or a repository. See what is weak, what to fix first, and how.' : toDo ? `${toDo} ${toDo === 1 ? 'thing' : 'things'} to fix now. Choose an app to see only its problems.` : 'Nothing has to be fixed now in what was checked.'}
        actions={<><ButtonLink href="/security/check/setup">Places and settings</ButtonLink>{never ? null : <ButtonLink look="primary" href="/security/check/new">Start a check</ButtonLink>}</>}
      />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!checks && !failure ? <Card aria-label="Your apps" loading /> : null}
      {never ? (
        <EmptyState
          title="Nothing has been checked yet"
          body="The first check only reads. It never changes your app and takes about five minutes."
          steps={['Enter the address of your site, or choose a repository.', 'Confirm that you may check it.', 'See what to fix first in each app.']}
          action={<ButtonLink look="primary" href="/security/check/new">Start a check</ButtonLink>}
        />
      ) : null}
      {problems && checks && !never ? (
        <>
          <section aria-labelledby="your-apps">
            <h2 className="portal-surface__title" id="your-apps">Your apps</h2>
            <AppCards apps={apps} chosen={app?.key || ''} hrefOf={hrefOf} />
          </section>
          <section className="portal-surface" aria-labelledby="what-to-fix">
            <div className="app-check__head">
              <h2 className="portal-surface__title" id="what-to-fix">{app ? `What to fix in ${app.name}` : 'What to fix in all apps'}</h2>
              {app ? <div className="app-check__line">{last ? <Link href={`/security/check/run?id=${last.id}`}>What was checked</Link> : null}<ButtonLink small href={hrefOf('')}>Show all apps</ButtonLink></div> : null}
            </div>
            <SegmentedControl label="Show" value={view} onChange={(next) => set({ view: next })} options={VIEWS.map((one) => ({ value: one.value, label: `${one.label} (${counts[one.value]})` }))} />
            <p className="alert-hint">{VIEWS.find((one) => one.value === view)?.hint}</p>
            <FilterBar noun="thing to do" nouns="things to do" count={shown.length} search={search} fields={fields} onClear={clear} old={null} />
            {shown.length ? <FixList key={`${app?.key || ''} ${view}`} fixes={shown} back={hrefOf(app?.key || '')} appName={app || apps.length < 2 ? undefined : (problem) => find(problem).name} />
              : filtered ? <NothingFound nouns="problems" search={search} fields={fields} onClear={clear} />
                : <p>{VIEWS.find((one) => one.value === view)?.empty}</p>}
          </section>
          {ways.length ? (
            <MoreDetails title="Possible attack routes" note={`${ways.length} in the list`}>
              <ul className="ai-areas">
                {ways.map((route) => (
                  <li key={route.steps.map((step) => step.id).join('-')}>
                    <div>
                      <h3>{route.app}</h3>
                      <p>{route.words}</p>
                      <ol className="app-check__plan">{route.steps.map((step) => <li key={step.id}><Link href={`/security/check/problem?id=${step.id}`}>{step.title}</Link> <span>{step.place}. {step.why}</span></li>)}</ol>
                    </div>
                  </li>
                ))}
              </ul>
            </MoreDetails>
          ) : null}
          {checks.length ? <MoreDetails title="Last checks" note={`${checks.length} in the list`}><CheckTable rows={checks} /></MoreDetails> : null}
        </>
      ) : null}
    </CheckPage>
  );
}
