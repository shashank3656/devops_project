import Link from 'next/link';
import { Button } from '@infragate/ui';
import { useEffect, useState } from 'react';
import CodeChange from './CodeChange';
import CopyText from './CopyText';
import type { TerraformHelp } from '../lib/helpers';
import type { CodeResource, TerraformDifference } from '../lib/terraform';
import { usePlatform } from '../lib/usePlatform';

/** Two ways to end one difference. Terraform is never run from here, and nothing is deleted. */
export default function TerraformFix({ row, item, onClose }: { row: TerraformDifference; item?: CodeResource; onClose: () => void }) {
  const { send, busy, error } = usePlatform<null>('', '');
  const [help, setHelp] = useState<TerraformHelp | null>(null);
  const [back, setBack] = useState(false);
  const facts = { resource_id: row.resource, address: item?.address || '', type: item?.type || '', size_gb: item?.size_gb || 0 };
  const key = JSON.stringify(facts);
  useEffect(() => {
    let gone = false;
    setHelp(null);
    void send('help', '/api/devops/code-changes/terraform', JSON.parse(key)).then((got) => { if (!gone && got) setHelp(got as unknown as TerraformHelp); });
    return () => { gone = true; };
  }, [key, send]);
  const count = (choice: string) => void send('count', '/api/devops/code-changes/choice', { helper: 'terraform_fix', choice, record: help?.record, project_id: help?.project_id });

  return (
    <section className="app-check__form" aria-labelledby="terraform-fix">
      <div className="app-check__head"><h3 id="terraform-fix">Fix the difference of {row.name}</h3><Button small onClick={onClose}>Close</Button></div>
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {busy === 'help' ? <p role="status">Looking…</p> : null}
      {help ? (
        <>
          {help.known_changes.length ? <p>Approved changes that name it: {help.known_changes.map((one, index) => <span key={one.link}>{index ? ', ' : ''}<Link href={one.link}>{one.number} {one.title}</Link>{one.by ? ` by ${one.by}` : ''}</span>)}.</p> : <p>No approved change of the last six months names it, so we don&apos;t know who asked for it.</p>}
          {help.changes ? (
            <>
              <h4>Keep the version of the cloud</h4>
              <p>Write {help.changes.map((one) => `${one.key} = ${one.to}`).join(' and ')} into the Terraform code. The cloud does not change.</p>
              <CodeChange ask={{ source: 'terraform_fix', ...facts }} projectId={help.project_id} record={help.record} />
              <h4>Go back to the code</h4>
              <p className={help.danger ? 'alert alert-error' : undefined}>{help.effect}</p>
              {back || help.danger ? <ol>{help.steps?.map((step) => <li key={step}>{step}</li>)}</ol> : <div><Button small onClick={() => { setBack(true); count('back_to_code'); }}>Show the steps</Button></div>}
            </>
          ) : null}
          {help.import ? (
            <>
              <h4>Take it into Terraform</h4>
              <p>Add this text to your code. Then run <code>terraform plan -generate-config-out=new.tf</code> and read the result before you apply it.</p>
              <CopyText label="Import text" text={help.import} onCopy={() => count('import')} />
            </>
          ) : null}
          {!help.changes && !help.import ? <p>There is no safe text for this kind of resource. Import it by hand.</p> : null}
        </>
      ) : null}
    </section>
  );
}
