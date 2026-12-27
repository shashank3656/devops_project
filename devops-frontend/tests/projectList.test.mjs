import assert from 'node:assert/strict';
import test from 'node:test';
import { CLOUD_SERVICES, servicesByArea } from '../lib/cloudServices.ts';
import { approvalText, approversOf, editOf, saveBody, servicesText, stageOf, summaryText } from '../lib/projectList.ts';

const rule = (environment, manager, devops = true) => ({ environment, require_manager_approval: manager, require_devops_approval: devops });
const project = {
  id: 1, name: 'Shop', code: 'shop', description: '', status: 'active', onboarding_stage: 'ready', ready_for_requests: true, owner_team_id: 5, environments: ['dev', 'prod'], clouds: ['gcp'],
  services: [{ cloud: 'gcp', service: 'vpc' }, { cloud: 'gcp', service: 'dns' }], team_access: [{ team_id: 3, team_name: 'Payments', environments: ['dev', 'prod'] }], approval_rules: [rule('dev', false), rule('prod', true)],
};

test('one short row says how much there is', () => {
  assert.equal(servicesText([...project.services, { cloud: 'aws', service: 'ec2' }]), '2 on Google Cloud, 1 on AWS');
  assert.equal(servicesText([]), 'None yet');
  assert.deepEqual([approvalText(project.approval_rules), approvalText([rule('dev', false)]), approvalText([rule('dev', true)]), approvalText([])], ['Manager for 1 of 2', 'No manager needed', 'Manager for all', 'Unknown']);
  assert.deepEqual([rule('a', true), rule('a', true, false), rule('a', false), rule('a', false, false)].map(approversOf), ['Manager and DevOps', 'Manager', 'DevOps', 'Final approval only']);
});

test('only a project that is being set up counts as onboarding', () => {
  const at = (onboarding_stage) => ({ onboarding_stage, ready_for_requests: onboarding_stage === 'ready' });
  assert.equal(summaryText([at('ready')]), '1 project, 1 ready, 0 still onboarding');
  assert.equal(summaryText(['ready', 'created', 'configured', 'inactive', 'archived'].map(at)), '5 projects, 1 ready, 2 still onboarding');
  assert.equal(stageOf({}).text, 'Unknown');
});

test('a save keeps what another person changed in the meantime', () => {
  const opened = editOf(project);
  const latest = { ...project, description: 'New words', environments: ['dev'], services: [...project.services, { cloud: 'gcp', service: 'gke' }], approval_rules: [rule('dev', true)] };
  const body = saveBody(opened, { ...opened, name: ' Shop two ' }, latest);
  assert.deepEqual([body.name, body.description, body.code, body.services.length], ['Shop two', 'New words', 'shop', 3]);
  assert.deepEqual(body.approval_rules, [rule('dev', true)]);
  assert.deepEqual(body.team_access, [{ team_id: 3, environments: ['dev'] }], 'an environment that is gone is not sent');
});

test('every service has an area, and none is lost', () => {
  for (const [cloud, list] of Object.entries(CLOUD_SERVICES)) {
    const groups = servicesByArea(cloud, list.map((one) => one.id));
    assert.equal(groups.length, 9, cloud);
    assert.equal(groups.flatMap((group) => group.services).length, list.length);
    assert.ok(!groups.some((group) => group.area === 'Other'));
  }
  assert.deepEqual(servicesByArea('gcp', ['new-one', 'vpc']).map((group) => group.area), ['Network', 'Other']);
});
