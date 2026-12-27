import Link from 'next/link';
import { Button, Card, Field, LoadState, MoreDetails, Status } from '@infragate/ui';
import { useState } from 'react';
import { When } from '../appCheck';
import RunbookDraft from './RunbookDraft';
import type { IncidentAlerts } from '../../lib/helpers';
import { usePlatform } from '../../lib/usePlatform';

/** The alerts that joined this incident, and a runbook draft once it is finished. */
export default function IncidentHelpers({ incidentId, number, canUpdate, finished }: { incidentId: number; number: string; canUpdate: boolean; finished: boolean }) {
  const path = `/api/devops/incidents/${incidentId}/alerts`;
  const { data, failure, load, send, busy, error } = usePlatform<IncidentAlerts>(path, 'the alerts');
  const [made, setMade] = useState<IncidentAlerts['new_incident']>();
  const [minutes, setMinutes] = useState<number | null>(null);
  const alerts = data?.alerts || [];

  const moveOut = async (id: number) => {
    const got = await send(`move-${id}`, `${path}/${id}/move-out`, {});
    if (!got) return;
    setMade((got as unknown as IncidentAlerts).new_incident);
    void load();
  };

  return (
    <>
      {alerts.length || failure ? (
        <Card className="incident-section" aria-labelledby="alerts-title">
          <h2 id="alerts-title" className="portal-surface__title">Alerts</h2>
          <LoadState failure={failure} onRetry={() => void load()} />
          {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
          {made ? <p className="alert alert-success" role="status">The alert has its own incident now: <Link href={`/incidents/${made.id}`}>{made.number}</Link></p> : null}
          {alerts.length ? <p className="access-hint">{alerts.length === 1 ? 'One alert belongs to this incident.' : `${alerts.length} alerts joined this incident.`} {data?.firing ? `${data.firing} still ${data.firing === 1 ? 'fires' : 'fire'}.` : 'All have recovered.'}</p> : null}
          <ol className="platform-causes">
            {alerts.map((alert) => (
              <li key={alert.id}>
                <p><strong>{alert.title}</strong></p>
                <p><Status level={alert.firing ? 'critical' : 'healthy'}>{alert.firing ? 'Fires' : 'Recovered'}</Status> {alert.service || 'Unknown service'}, started <When value={alert.started_at} />{alert.times > 1 ? `, seen ${alert.times} times` : ''}</p>
                {data?.start?.alert_id === alert.id ? <p><Status level="info">Most likely start</Status> {data.start.why} This is a guess, not a proof.</p> : null}
                {alert.why ? <p className="access-hint">Joined because: {alert.why}.</p> : null}
                {canUpdate && data?.may_move && alerts.length > 1 ? <Button small busy={busy === `move-${alert.id}`} disabled={busy !== ''} aria-label={`Move out: ${alert.title}`} onClick={() => void moveOut(alert.id)}>Move out</Button> : null}
              </li>
            ))}
          </ol>
          {data?.may_set && data.minutes !== undefined ? (
            <MoreDetails title="When alerts join" note={data.minutes ? `Within ${data.minutes} minutes` : 'Off for this project'}>
              <form onSubmit={(event) => { event.preventDefault(); void send('set', '/api/devops/alert-groups', { project_id: data.project_id, minutes: minutes ?? data.minutes }, 'PUT').then((ok) => { if (ok) { setMinutes(null); void load(); } }); }}>
                <Field label="Minutes between alerts" hint="Alerts join when they are about the same service, or services that need each other. 0 turns it off for this project."><input className="input" type="number" min={0} max={60} required value={minutes ?? data.minutes} onChange={(event) => setMinutes(Number(event.target.value))} /></Field>
                <Button type="submit" small busy={busy === 'set'} disabled={busy !== ''}>Save</Button>
              </form>
            </MoreDetails>
          ) : null}
        </Card>
      ) : null}
      {finished && data?.may_set ? <RunbookDraft incidentId={incidentId} number={number} /> : null}
    </>
  );
}
