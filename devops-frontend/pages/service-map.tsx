import Link from 'next/link';
import { useState } from 'react';
import { Button, ButtonLink, Card, DataTable, EmptyState, Field, LoadState, PageHead, Status, type DataTableColumn } from '@infragate/ui';
import { CheckPage, When } from '../components/appCheck';
import { type MapResource, type MapService, type ServiceMapData } from '../lib/platform';
import { CloudFacts } from '../components/cloudFacts';
import { TerraformCompare } from '../components/terraformCompare';
import { usePlatform } from '../lib/usePlatform';

const keyOf = (service: MapService) => `${service.project_id}|${service.service}`;

export default function ServiceMapPage() {
  const { data, failure, load, send, busy, error } = usePlatform<ServiceMapData>('/api/devops/service-map', 'the service map');
  const [open, setOpen] = useState('');
  const [search, setSearch] = useState('');
  const rows = (data?.services || []).filter((row) => `${row.service} ${row.team} ${row.project}`.toLowerCase().includes(search.trim().toLowerCase()));
  const one = data?.services.find((row) => keyOf(row) === open);
  const usedBy = one ? data?.services.filter((row) => row.project_id === one.project_id && row.needs.some((need) => need.toLowerCase() === one.service.toLowerCase())) || [] : [];

  const columns: DataTableColumn<MapService>[] = [
    { id: 'service', header: 'Service', cell: (row) => <div className="app-check__cell"><button type="button" className="btn-link" aria-expanded={open === keyOf(row)} onClick={() => setOpen(open === keyOf(row) ? '' : keyOf(row))}>{row.service}</button><small>{row.project}{row.environments.length ? `, ${row.environments.join(', ')}` : ''}</small></div> },
    { id: 'team', header: 'Owner', cell: (row) => row.team || 'No owner' },
    { id: 'release', header: 'Last release', cell: (row) => (row.release ? <><Link href={`/changes/${row.release.id}`}>{row.release.number || 'Change'}</Link> <When value={row.release.at} /></> : 'Unknown') },
    { id: 'incidents', header: 'Open incidents', cell: (row) => row.open_incidents },
    { id: 'problems', header: 'Open problems', cell: (row) => (row.repo ? row.open_problems : 'Unknown') },
    { id: 'resources', header: 'Cloud resources', cell: (row) => row.resources.length || 'Unknown' },
    { id: 'risks', header: 'If something fails', cell: (row) => <Status level={row.risks.length > 2 ? 'warning' : row.risks.length ? 'info' : 'unknown'}>{row.risks.length ? `${row.risks.length} to look at` : 'No known gap'}</Status> },
  ];

  return (
    <CheckPage title="Service map">
      <PageHead eyebrow="Services" title="Service map" subtitle="Each service with its owner, code, releases, cloud resources and open problems." actions={data?.services.length ? <Field label="Find a service"><input className="input" type="search" value={search} onChange={(event) => setSearch(event.target.value)} /></Field> : null} />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!data && !failure ? <Card aria-label="Service map" loading /> : null}
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {data && !data.services.length ? <EmptyState title="No service yet" body="Add your first service. Then its releases, incidents and cloud resources show up here." action={<ButtonLink look="primary" href="/services/new">Add a service</ButtonLink>} /> : null}
      {data?.services.length ? <section className="portal-surface">{rows.length ? <DataTable label="Services" columns={columns} rows={rows} rowKey={keyOf} /> : <p>No service fits this text.</p>}</section> : null}
      {one ? (
        <section className="portal-surface" aria-labelledby="one">
          <h2 className="portal-surface__title" id="one">{one.service}</h2>
          <dl className="cut-cost__numbers">
            <div><dt>Owner</dt><dd>{one.team || 'No owner'}</dd></div>
            <div><dt>Code</dt><dd>{one.repo || 'Unknown'}</dd></div>
            <div><dt>Needs</dt><dd>{one.needs.join(', ') || 'Unknown'}</dd></div>
            <div><dt>Used by</dt><dd>{usedBy.map((row) => row.service).join(', ') || 'Unknown'}</dd></div>
          </dl>
          <h3>Will it survive a failure?</h3>
          {one.risks.length ? <ul>{one.risks.map((risk) => <li key={risk}>{risk}</li>)}</ul> : <p>We found no gap in what we know. This does not prove that it survives.</p>}
          <h3>Cloud resources</h3>
          {one.resources.length ? <ul>{one.resources.map((item) => <li key={item.id}>{item.name || 'No name'} ({item.kind}, {item.region}): {item.state || 'state unknown'}{item.confirmed ? '' : '. Matched by its tag, not confirmed'}</li>)}</ul> : <p>Unknown. Match resources to this service below, or tag them with the service name.</p>}
        </section>
      ) : null}
      {data?.loose.length ? (
        <section className="portal-surface" aria-labelledby="loose">
          <h2 className="portal-surface__title" id="loose">Resources without a service</h2>
          <p>{data.loose.length === 200 ? 'The first 200 resources that belong to no known service.' : data.loose.length === 1 ? 'One resource belongs to no known service.' : `${data.loose.length} resources belong to no known service.`} Until you match them, nobody can say who needs them.</p>
          <Loose data={data} busy={busy !== ''} onSet={async (id, service) => { if (await send('set', '/api/devops/service-map', { resource_id: id, service })) await load(); }} />
        </section>
      ) : null}
      {data ? <CloudFacts data={data} busy={busy !== ''} onRestoreTest={async (test) => { const ok = await send('restore', '/api/devops/service-map/restore-tests', test); if (ok) await load(); return Boolean(ok); }} /> : null}
      {data ? <TerraformCompare /> : null}
    </CheckPage>
  );
}

function Loose({ data, busy, onSet }: { data: ServiceMapData; busy: boolean; onSet: (id: number, service: string) => Promise<void> }) {
  const [picked, setPicked] = useState<Record<number, string>>({});
  const names = [...new Set(data.services.map((row) => row.service))];
  const columns: DataTableColumn<MapResource>[] = [
    { id: 'name', header: 'Resource', cell: (row) => <div className="app-check__cell"><Link href={`/cloud-resources/${row.id}`}>{row.name || 'No name'}</Link><small>{row.kind}, {row.region}</small></div> },
    { id: 'owner', header: 'Owner', cell: (row) => row.owner || 'No owner' },
    ...(data.manager && names.length ? [{ id: 'service', header: 'Belongs to', cell: (row: MapResource) => (
      <div className="app-check__line">
        <select className="input" aria-label={`Service of ${row.name || row.kind}`} value={picked[row.id] || ''} onChange={(event) => setPicked({ ...picked, [row.id]: event.target.value })}><option value="">Choose a service</option>{names.map((name) => <option key={name}>{name}</option>)}</select>
        <Button small disabled={busy || !picked[row.id]} onClick={() => void onSet(row.id, picked[row.id])}>Save</Button>
      </div>
    ) }] : []),
  ];
  return <DataTable label="Resources without a service" columns={columns} rows={data.loose} rowKey={(row) => row.id} />;
}
