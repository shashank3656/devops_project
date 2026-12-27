import Link from 'next/link';
import { useState } from 'react';
import { Button, DataTable, Field, LoadState, Status, type DataTableColumn, type StatusLevel } from '@infragate/ui';
import { When } from './appCheck';
import TerraformFix from './TerraformFix';
import { type Named } from '../lib/platform';
import { readTerraform, type CodeResource, type TerraformDifference } from '../lib/terraform';
import { usePlatform } from '../lib/usePlatform';

const STATES: Record<string, { level: StatusLevel; text: string }> = { missing: { level: 'critical', text: 'Not in the cloud' }, changed: { level: 'warning', text: 'Different' }, not_in_code: { level: 'info', text: 'Not in Terraform' } };

interface Result { differences: TerraformDifference[]; total: number; read_at: string }

export function TerraformCompare() {
  const { data, failure, load, send, busy, error } = usePlatform<{ accounts: Named[] }>('/api/devops/terraform-compare', 'the cloud accounts');
  const [account, setAccount] = useState(0);
  const [items, setItems] = useState<CodeResource[] | null>(null);
  const [problem, setProblem] = useState('');
  const [result, setResult] = useState<Result | null>(null);
  const [fixing, setFixing] = useState<TerraformDifference | null>(null);
  const chosen = account || data?.accounts[0]?.id || 0;

  const read = async (file?: File) => {
    setFixing(null);
    setItems(null);
    setResult(null);
    setProblem('');
    if (!file) return;
    const found = file.size > 50_000_000 ? null : readTerraform(await file.text());
    if (!found) setProblem('This is not a Terraform state. Choose a .tfstate file, or the output of "terraform show -json".');
    else if (!found.length) setProblem('This file has no servers, disks, databases, load balancers, addresses or NAT gateways of AWS.');
    else setItems(found);
  };

  const columns: DataTableColumn<TerraformDifference>[] = [
    { id: 'name', header: 'Resource', cell: (row) => <div className="app-check__cell">{row.resource ? <Link href={`/cloud-resources/${row.resource}`}>{row.name}</Link> : <span>{row.name}</span>}<small>{row.kind}, {row.id}</small></div> },
    { id: 'state', header: 'Difference', cell: (row) => <Status level={STATES[row.state]?.level || 'unknown'}>{STATES[row.state]?.text || 'Unknown'}</Status> },
    { id: 'words', header: 'What we see', cell: (row) => row.words },
    { id: 'suggest', header: 'What to do', cell: (row) => row.suggest },
    { id: 'fix', header: '', cell: (row) => (row.resource && row.state !== 'missing' ? <Button small aria-label={`Fix it: ${row.name}`} onClick={() => setFixing(row)}>Fix it</Button> : null) },
  ];

  return (
    <section className="portal-surface" aria-labelledby="terraform">
      <h2 className="portal-surface__title" id="terraform">Compare Terraform with the cloud</h2>
      <p>Find resources that somebody changed, made or deleted by hand. Your browser reads the file and sends only the name, number, type and size of each resource. Passwords in the file stay on your computer.</p>
      <LoadState failure={failure} onRetry={() => void load()} />
      {data && !data.accounts.length ? <p>Connect an AWS account first. <Link href="/cost/cut">Open Cut my cloud cost</Link></p> : null}
      {data?.accounts.length ? (
        <form className="app-check__form" onSubmit={(event) => { event.preventDefault(); setFixing(null); void send('compare', '/api/devops/terraform-compare', { account_id: chosen, items }).then((got) => setResult(got as unknown as Result | null)); }}>
          <div className="portal-form-grid">
            <Field label="Cloud account"><select className="input" value={chosen} onChange={(event) => { setAccount(Number(event.target.value)); setResult(null); }}>{data.accounts.map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}</select></Field>
            <Field label="Terraform state file"><input className="input" type="file" accept=".tfstate,.json,application/json" onChange={(event) => void read(event.target.files?.[0])} /></Field>
          </div>
          <div className="app-check__line"><Button type="submit" busy={busy === 'compare'} disabled={busy !== '' || !items}>{busy === 'compare' ? 'Comparing…' : 'Compare'}</Button>{items ? <span>{items.length === 1 ? 'One resource' : `${items.length} resources`} found in the file</span> : null}</div>
        </form>
      ) : null}
      {problem || error ? <p className="alert alert-error" role="alert">{problem || error}</p> : null}
      {result ? (
        <div role="status">
          <p>{result.total ? `${result.total} ${result.total === 1 ? 'difference' : 'differences'}${result.total > result.differences.length ? `, the first ${result.differences.length} are shown` : ''}.` : 'No difference in what we can compare.'} The cloud was last read <When value={result.read_at} />.</p>
          {result.differences.length ? <DataTable label="Differences" columns={columns} rows={result.differences} rowKey={(row) => `${row.state} ${row.id}`} /> : null}
          {fixing ? <TerraformFix key={fixing.id} row={fixing} item={items?.find((one) => !one.part && one.id.toLowerCase() === fixing.id.toLowerCase())} onClose={() => setFixing(null)} /> : null}
        </div>
      ) : null}
    </section>
  );
}
