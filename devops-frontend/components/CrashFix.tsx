import { Button, Card, LoadState } from '@infragate/ui';
import { useState } from 'react';
import CodeChange from './CodeChange';
import CopyText from './CopyText';
import type { CrashFix as Fix } from '../lib/helpers';
import { usePlatform } from '../lib/usePlatform';

/** Why a container stopped, and one small change that may help. The cluster is never touched from here. */
export default function CrashFix({ failureId }: { failureId: number }) {
  const { data, failure, load, send } = usePlatform<Fix>(`/api/devops/k8s-failures/failures/${failureId}/fix`, 'the suggestion');
  const [told, setTold] = useState(false);
  const advice = data?.advice;
  const count = (choice: string) => send('count', '/api/devops/code-changes/choice', { helper: 'crash_fix', choice, record: data?.place, project_id: data?.project_id });
  return (
    <Card aria-labelledby="crash-fix" loading={!data && !failure}>
      <h2 id="crash-fix" className="portal-surface__title">What may help</h2>
      <LoadState failure={failure} onRetry={() => void load()} />
      {data && advice ? (
        <div className="app-check__form">
          <h3>{advice.title}</h3>
          {advice.why.map((line) => <p key={line}>{line}</p>)}
          <p><strong>Try this:</strong> {advice.do}</p>
          {advice.warn ? <p className="access-hint">{advice.warn}</p> : null}
          {data.after ? <p className={data.after.again ? 'alert alert-error' : 'alert alert-success'} role="status">{data.after.words}</p> : null}
          {advice.text ? <CopyText label="Text to copy" text={advice.text} onCopy={() => void count('copied')} /> : null}
          {advice.can_edit ? <CodeChange ask={{ source: 'crash_fix', failure_id: failureId }} projectId={data.project_id} record={data.place} /> : null}
          {advice.kind !== 'unknown' ? (told ? <p role="status">Thank you.</p> : <div><Button small look="ghost" onClick={() => { setTold(true); void count('not_useful'); }}>This is not useful</Button></div>) : null}
        </div>
      ) : null}
    </Card>
  );
}
