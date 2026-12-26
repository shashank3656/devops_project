import Link from 'next/link';
import { useEffect, useState } from 'react';
import { Card, EmptyState, Field, LoadState, PageHead, Status } from '@infragate/ui';
import { CheckPage } from '../components/appCheck';
import { changeText, numberText, type RoleView } from '../lib/platform';
import { usePlatform } from '../lib/usePlatform';

const KEY = 'opstrellis_team_view';

export default function TeamOverviewPage() {
  const { data, failure, load } = usePlatform<{ roles: RoleView[] }>('/api/devops/role-home', 'the overview');
  const [chosen, setChosen] = useState('');
  useEffect(() => setChosen(window.localStorage.getItem(KEY) || ''), []);
  const view = data?.roles.find((role) => role.id === chosen) || data?.roles[0];
  return (
    <CheckPage title="Team overview">
      <PageHead
        eyebrow="Overview"
        title="Team overview"
        subtitle="The few numbers that matter for your work, and what to do next."
        actions={view ? <Field label="Show it for"><select className="input" value={view.id} onChange={(event) => { setChosen(event.target.value); window.localStorage.setItem(KEY, event.target.value); }}>{data?.roles.map((role) => <option key={role.id} value={role.id}>{role.label}</option>)}</select></Field> : null}
      />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!data && !failure ? <Card aria-label="Team overview" loading /> : null}
      {data && !view ? <EmptyState title="Nothing to show yet" body="Ask a manager for access to a project." /> : null}
      {view ? (
        <>
          <section className="portal-surface" aria-labelledby="next">
            <h2 className="portal-surface__title" id="next">Do this next</h2>
            {view.next.length ? <ol className="app-check__plan">{view.next.map((step) => <li key={step.text}><Link href={step.link}>{step.text}</Link></li>)}</ol> : <p>Nothing we know of needs you now.</p>}
          </section>
          <section className="portal-surface" aria-labelledby="numbers">
            <h2 className="portal-surface__title" id="numbers">{view.label}</h2>
            <dl className="cut-cost__numbers">
              {view.numbers.map((row) => {
                const words = changeText(row);
                const worse = row.value !== null && row.before !== null && row.value !== row.before && (row.value > row.before) === row.bad;
                return (
                  <div key={row.label}>
                    <dt><Link href={row.link}>{row.label}</Link></dt>
                    <dd>{numberText(row)}</dd>
                    {words ? <dd><Status level={row.value === row.before ? 'unknown' : worse ? 'warning' : 'healthy'}>{words}</Status></dd> : null}
                  </div>
                );
              })}
            </dl>
            <p className="alert-hint">Only projects that you may see are counted. Managers also get this as a short message every Monday.</p>
          </section>
        </>
      ) : null}
    </CheckPage>
  );
}
