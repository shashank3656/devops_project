import { useState } from 'react';
import { Button, DataTable, Field, Status, type DataTableColumn } from '@infragate/ui';
import { When } from './appCheck';
import { reachText, spaceLevel, spaceWord, type MapResource, type ServiceMapData, type SpaceForecast } from '../lib/platform';

const today = () => new Date().toISOString().slice(0, 10);

/** What the internet can reach, what fills up, and which databases were restored as a test. */
export function CloudFacts({ data, busy, onRestoreTest }: { data: ServiceMapData; busy: boolean; onRestoreTest: (test: Record<string, unknown>) => Promise<boolean> }) {
  const all = [...data.services.flatMap((service) => service.resources.map((item) => ({ ...item, service: service.service }))), ...data.loose];
  const doors = all.filter((item) => ['server', 'database', 'load balancer'].includes(item.kind));
  const open = doors.filter((item) => item.reach?.open);
  const unknown = doors.filter((item) => !item.reach).length;
  const databases = all.filter((item) => item.kind === 'database');
  const reach: DataTableColumn<MapResource>[] = [
    { id: 'name', header: 'Resource', cell: (row) => <div className="app-check__cell"><span>{row.name || 'No name'}</span><small>{row.kind}, {row.region}{row.network ? `, ${row.network}` : ''}</small></div> },
    { id: 'service', header: 'Service', cell: (row) => row.service || 'No service' },
    { id: 'ports', header: 'Open to everyone', cell: (row) => <Status level={row.kind === 'load balancer' ? 'info' : 'warning'}>{reachText(row)}</Status> },
  ];
  const space: DataTableColumn<SpaceForecast>[] = [
    { id: 'name', header: 'Database', cell: (row) => row.name },
    { id: 'used', header: 'Used', cell: (row) => `${row.used_gb} of ${row.size_gb} GB` },
    { id: 'state', header: 'Forecast', cell: (row) => <div className="app-check__cell"><Status level={spaceLevel(row.state)}>{spaceWord(row.state)}</Status><small>{row.words}</small></div> },
  ];
  const restores: DataTableColumn<MapResource>[] = [
    { id: 'name', header: 'Database', cell: (row) => row.name },
    { id: 'service', header: 'Service', cell: (row) => row.service || 'No service' },
    { id: 'last', header: 'Last restore test', cell: (row) => (row.restored ? <><Status level={row.restored.worked ? 'healthy' : 'critical'}>{row.restored.worked ? 'Worked' : 'Failed'}</Status> <When value={row.restored.on} />, {row.restored.minutes} min</> : <Status level="unknown">None recorded</Status>) },
  ];
  if (!doors.length && !data.space.length) return null;
  return (
    <>
      {doors.length ? (
        <section className="portal-surface" aria-labelledby="reach">
          <h2 className="portal-surface__title" id="reach">What the internet can reach</h2>
          {open.length ? <DataTable label="Open to the internet" columns={reach} rows={open} rowKey={(row) => row.id} /> : <p>{unknown === doors.length ? 'Unknown. The network rules were not read yet.' : 'We found no server or database that is open to everyone.'}</p>}
          {unknown ? <p>{unknown === 1 ? 'For one resource' : `For ${unknown} resources`} it is not known.</p> : null}
          <p className="alert-hint">Counted from the address and the firewall rules of each resource. Another rule in the network may still stop a visitor.</p>
        </section>
      ) : null}
      {data.space.length ? (
        <section className="portal-surface" aria-labelledby="space">
          <h2 className="portal-surface__title" id="space">What fills up</h2>
          <DataTable label="Space forecast" columns={space} rows={data.space} rowKey={(row) => row.name} />
        </section>
      ) : null}
      {databases.length ? (
        <section className="portal-surface" aria-labelledby="restores">
          <h2 className="portal-surface__title" id="restores">Restore tests</h2>
          <p>A backup counts only after somebody restored it. Restore a copy, then write down how it went.</p>
          <DataTable label="Restore tests" columns={restores} rows={databases} rowKey={(row) => row.id} />
          {data.manager ? <RestoreForm databases={databases} busy={busy} onSave={onRestoreTest} /> : null}
        </section>
      ) : null}
    </>
  );
}

function RestoreForm({ databases, busy, onSave }: { databases: MapResource[]; busy: boolean; onSave: (test: Record<string, unknown>) => Promise<boolean> }) {
  const [id, setId] = useState(0);
  const [day, setDay] = useState('');
  const [worked, setWorked] = useState('yes');
  const [minutes, setMinutes] = useState('');
  return (
    <form className="app-check__line app-check__line--fields" onSubmit={(event) => { event.preventDefault(); void onSave({ resource_id: id || databases[0].id, tested_on: day, worked: worked === 'yes', minutes: Number(minutes) }).then((ok) => { if (ok) { setDay(''); setMinutes(''); } }); }}>
      <Field label="Database"><select className="input" value={id || databases[0].id} onChange={(event) => setId(Number(event.target.value))}>{databases.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}</select></Field>
      <Field label="Day of the test"><input className="input" type="date" required max={today()} value={day} onChange={(event) => setDay(event.target.value)} /></Field>
      <Field label="Did it work?"><select className="input" value={worked} onChange={(event) => setWorked(event.target.value)}><option value="yes">Yes, the data was complete</option><option value="no">No</option></select></Field>
      <Field label="Minutes it took"><input className="input" type="number" min={1} max={20000} required value={minutes} onChange={(event) => setMinutes(event.target.value)} /></Field>
      <Button type="submit" disabled={busy}>Save the test</Button>
    </form>
  );
}
