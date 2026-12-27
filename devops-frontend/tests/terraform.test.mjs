import assert from 'node:assert/strict';
import test from 'node:test';
import { readTerraform } from '../lib/terraform.ts';

test('a Terraform state is read, and nothing secret is kept', () => {
  const state = { resources: [
    { mode: 'managed', type: 'aws_db_instance', name: 'main', module: 'module.shop', instances: [{ attributes: { id: 'db-1', arn: 'arn:db', instance_class: 'db.t3.micro', password: 'do-not-send' } }] },
    { mode: 'managed', type: 'aws_instance', name: 'web', instances: [{ attributes: { id: 'i-1', instance_type: 't3.small', user_data: 'do-not-send', root_block_device: [{ volume_id: 'vol-1' }] } }] },
    { mode: 'data', type: 'aws_instance', name: 'other', instances: [{ attributes: { id: 'i-2' } }] }, { mode: 'managed', type: 'random_password', name: 'x', instances: [{ attributes: { result: 'do-not-send' } }] }] };
  const got = readTerraform(JSON.stringify(state));
  assert.deepEqual(got.map(({ id }) => id), ['arn:db', 'i-1', 'vol-1']);
  assert.equal(got[0].address, 'module.shop.aws_db_instance.main');
  assert.ok(!JSON.stringify(got).includes('do-not-send'));
  const shown = { values: { root_module: { child_modules: [{ resources: [{ mode: 'managed', type: 'aws_ebs_volume', address: 'module.a.aws_ebs_volume.data', values: { id: 'vol-9', size: 20, type: 'gp3' } }] }] } } };
  assert.deepEqual(readTerraform(JSON.stringify(shown)), [{ kind: 'disk', id: 'vol-9', address: 'module.a.aws_ebs_volume.data', type: 'gp3', size_gb: 20 }]);
  for (const wrong of ['no json', '[]', '{}', 'null']) assert.equal(readTerraform(wrong), null);
});
