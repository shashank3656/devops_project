import { Card, LoadState } from '@infragate/ui';
import type { HelperCount } from '../lib/helpers';
import { usePlatform } from '../lib/usePlatform';

/** What people did with the suggestions, so a manager can see which ones are worth keeping. */
export default function HelperCounts() {
  const { data, failure, load } = usePlatform<{ helpers: HelperCount[]; days: number }>('/api/devops/helper-counts', 'the counts');
  if (failure?.status === 403) return null;
  return (
    <Card aria-labelledby="helper-counts" loading={!data && !failure}>
      <h2 id="helper-counts" className="portal-surface__title">Are the suggestions useful?</h2>
      <LoadState failure={failure} onRetry={() => void load()} />
      {data ? (
        <>
          <p className="alert-hint">What people did with them in the last {data.days} days. Only the choice is counted, never a text.</p>
          <ul className="ai-areas">
            {data.helpers.map((helper) => <li key={helper.id}><div><h3>{helper.label}</h3><p>{helper.choices.some((one) => one.count) ? helper.choices.map((one) => `${one.label}: ${one.count}`).join('. ') : 'Not used yet'}</p></div></li>)}
          </ul>
        </>
      ) : null}
    </Card>
  );
}
