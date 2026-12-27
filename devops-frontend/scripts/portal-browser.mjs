/**
 * Opens the built portal in Chrome with sample API answers. Nothing leaves this machine:
 * API calls get made-up data and every other outside address is refused.
 */
import { spawn } from 'node:child_process';
import { chromium } from 'playwright-core';

const PORT = 3102;
export const SITE = `http://localhost:${PORT}`;
const API = 'https://backend-api-production-ed.up.railway.app';
const ago = (minutes) => new Date(Date.now() - minutes * 60000).toISOString();

const user = {
  id: 1,
  username: 'sample.person',
  role: 'admin',
  user_type: 'devops_user',
  teams: [],
  grants: { requests: true, daily: true, operations: true, cost: true, infrastructure: true, security: true, records: true, portalAccess: true, manager: true },
};
const project = { id: 1, name: 'Sample shop', code: 'SHOP', status: 'active', environments: ['dev', 'prod'], services: [], clouds: ['aws'], team_access: [], approval_rules: [], ready_for_requests: true, onboarding_stage: 'ready' };
/** A project as the projects page shows it: many services, one team and a rule for each environment. */
export function sampleProject() {
  const services = ['project', 'iam', 'service-accounts', 'compute', 'gke', 'cloud-run', 'vpc', 'dns', 'cdn', 'cloud-nat', 'storage', 'cloudsql', 'bigquery', 'monitoring', 'secret-manager', 'pubsub', 'cloud-build', 'a-new-service'];
  return {
    ...project, description: 'The web shop and its workers', environments: ['dev', 'uat', 'prod'], clouds: ['gcp'], owner_team_id: 5, owner_team: 'Platform', services: services.map((service) => ({ cloud: 'gcp', service })),
    team_access: [{ team_id: 3, team_name: 'Payments', environments: ['dev', 'uat', 'prod'] }], approval_rules: ['dev', 'uat', 'prod'].map((environment) => ({ environment, require_manager_approval: environment !== 'dev', require_devops_approval: true })),
  };
}
const request = {
  id: 41, project_id: 1, project_name: project.name, project_code: project.code, team: 'Payments', env: 'prod', cloud: 'aws', service: 'sample-queue', status: 'pending_devops_approval',
  priority: 'high', due_date: ago(60), due_status: 'overdue', pr_url: '', created_at: ago(3000), updated_at: ago(200), created_by_username: 'dev.one', config: '{}',
  risk: { level: 'high', reasons: ['Changes production'], missing: ['Cost estimate'] },
  evidence: {
    risk: { level: 'high', reasons: ['Deletes 1 resource'], missing: ['No cost estimate'] },
    cards: [
      { key: 'plan', title: 'Plan', state: 'review', summary: 'Deletes 1 resource.', details: ['aws_sqs_queue.old'] },
      { key: 'policy', title: 'Policy', state: 'clear', summary: '12 checks passed.', details: [] },
      { key: 'cost', title: 'Cost', state: 'unknown', summary: 'No estimate has been posted.', details: [] },
    ],
  },
  plan_review: { has_plan: true, add: 0, change: 0, destroy: 1, destroy_only: 1, replace: 0, changes: [{ address: 'aws_sqs_queue.old', action: 'destroy' }], plan_hash: 'plan-1' },
};
const change = {
  id: 7, change_number: 'CHG0000007', project_id: 1, project_name: project.name, project_code: project.code, service: 'checkout', environment: 'prod', title: 'Raise checkout pool size',
  author: 'dev.one', summary: 'Raises the pool from 10 to 20.', files: [], change_type: 'normal', status: 'monitoring', sha: 'abcdef1234567', previous_sha: '1234567abcdef', watch_minutes: 30,
  linked_incidents: 1, risk_level: 'medium', priority: 'medium', policy_status: 'passed', created_at: ago(300), updated_at: ago(90),
};

/** A fresh incident for each page, so a check can change it without affecting the next. */
export function sampleIncident() {
  return {
    id: 4, incident_number: 'INC0000004', request_id: 0, project_id: 1, project_name: project.name, project_code: project.code, team_id: 3, team_name: 'Payments', severity: 'high',
    status: 'investigating', escalation_level: 'monitoring', owner_user_id: 1, owner_username: 'sample.person', summary: 'Checkout is slow', notes: 'Error rate is rising.', source: 'alert',
    alert_source: 'grafana', fingerprint: 'checkout-latency', service: 'checkout', environment: 'prod', category: 'software', subcategory: 'application', created_at: ago(80), updated_at: ago(20),
    sla: { respond_minutes: 30, resolve_minutes: 480, responded_at: ago(70), resolve_remaining: '6h 40m' },
  };
}

function sampleDay() {
  const release = (id, service, title, minutes) => ({ id, number: `CHG000000${id}`, title, service, environment: 'prod', at: ago(minutes) });
  const row = (id, service, title, severity, started, ended) => ({ id, number: `INC000000${id}`, title, service, environment: 'prod', severity, open: ended === undefined, started_at: ago(started), ended_at: ended ? ago(ended) : null });
  return {
    since: ago(1440), now: ago(0), unavailable: [], partial: false,
    incidents: [row(4, 'checkout', 'Checkout is slow', 'high', 300), row(5, 'orders', 'Card retries are high after the last release', 'medium', 240), row(3, 'mail', 'Late emails', 'low', 900, 700)],
    releases: [release(7, 'checkout', 'Checkout speed', 314), release(8, 'orders', 'Orders 2.4', 1300), release(9, 'search', 'Search index', 60)],
  };
}

function otherIncidents() {
  const more = (id, summary, status, severity, environment, owner_username, minutes) => ({ ...sampleIncident(), id, incident_number: `INC000000${id}`, summary, status, severity, environment, owner_username, owner_user_id: owner_username ? 2 : 0, request_service: 'orders', suspected_change_id: 0, created_at: ago(minutes), updated_at: ago(minutes / 2), sla: { respond_minutes: 30, resolve_minutes: 480, response_remaining: '12m', resolve_remaining: '7h' } });
  return [more(5, 'Card retries are high after the last release', 'open', 'medium', 'prod', '', 240), more(6, 'Late emails', 'acknowledged', 'low', 'dev', 'dev.one', 400), more(2, 'Checkout slow after a release', 'resolved', 'high', 'prod', 'dev.one', 90000)];
}

/** Made-up answers for "Cut my cloud cost". */
function sampleCutCost() {
  const saving = (id, title, monthly, risk, more) => ({ id, account: 'Sample AWS', kind: 'unused disk', resource: `vol-000${id}`, name: '', region: 'eu-west-1', environment: 'dev', owner: 'Payments', title, why: 'This 500 GB disk is not attached to a server.', steps: 'Ask the owner. Make a snapshot, then delete the disk.', undo: 'Make a new disk from the snapshot.', risk, code: `aws ec2 delete-volume --region eu-west-1 --volume-id vol-000${id}`, monthly, currency: 'USD', counted: '500 GB × 0.0880 USD, the price on your own bill.', state: 'found', note: '', planned_by: '', approved_by: '', changed_at: null, proven_monthly: null, proof: '', found_at: ago(3000), can_approve: true, ...more });
  return {
    can_operate: true, possible_monthly: 214.4, proven_monthly: 61.2,
    accounts: [{ id: 1, name: 'Sample AWS', number: '111122223333', provider: 'aws', daily: true, weekly_message: true, can_read: true, state: 'done', problem: '', missed: ['Databases in eu-west-1 could not be read. The role has no permission for this.'], read_at: ago(90) }],
    bill: { known: true, currency: 'USD', from: '2026-01-01', to: '2026-01-30', total: 2140.5, forecast: 2210, services: [{ name: 'Amazon Elastic Compute Cloud', amount: 1200 }, { name: 'Amazon RDS', amount: 640.5 }], days: [], rises: [{ service: 'Amazon RDS', day: '2026-01-30', amount: 48, usual: 21 }] },
    savings: [saving(1, 'Turn a test server off at night and at weekends', 170.4, 'low', { state: 'planned', planned_by: 'dev.one' }), saving(2, 'Remove a disk that no server uses', 44, 'medium'), saving(3, 'Remove an old snapshot', null, 'high', { owner: '' }), saving(4, 'Use a smaller server', 61.2, 'medium', { state: 'proven', proven_monthly: 61.2 })],
  };
}

const samplePlan = { copies: 2, ready: 1, images: ['shop/checkout:1.4'], will: ['Each of the 2 copies is replaced by a new one with the same image.'], warn: ['Only 1 of 2 copies work now. If the new copies do not start, a restart will not help.'], undo: 'A restart has no undo. The old copies are gone.' };

function sampleRestarts() {
  const run = (id, state, more) => ({ id, project_id: 1, cluster: 'main', environment: 'prod', namespace: 'shop', workload: 'checkout', reason: 'It hangs since the last release', preview: samplePlan, state, result: '', asked_by: 'dev.one', asked_at: ago(20), decided_by: '', finished_at: null, may_decide: false, mine: false, ...more });
  const cluster = (id, name, more) => ({ connection_id: id, project_id: 1, project: 'Sample', cluster: name, environment: 'prod', on: true, key_name: 'RESTART_KEY_MAIN', key_ready: true, moved: false, most_per_hour: 2, ...more });
  return { on: true, admin: true, may_stop: true, waiting: 1, may_ask: [1, 2], clusters: [cluster(1, 'main'), cluster(2, 'spare', { on: false, key_name: '', key_ready: false, most_per_hour: 0 })], runs: [run(3, 'waiting', { may_decide: true }), run(2, 'failed', { result: 'The restart did not finish in time. 1 of 2 new copies work.', decided_by: 'dev.two' }), run(1, 'done', { result: 'All 2 copies are new and work.', decided_by: 'dev.two' })] };
}

/** Made-up answers for the parts that draft, join and suggest. */
function sampleHelpers(path, body, method) {
  const alert = (id, title, service, minutes, more) => ({ id, source: 'grafana', service, environment: 'prod', severity: 'high', title, firing: true, why: 'checkout needs search', started_at: ago(minutes), last_at: ago(10), times: 3, ...more });
  if (path === '/api/devops/incidents/4/alerts') return { alerts: [alert(1, 'Search answers slowly', 'search', 80, { why: '' }), alert(2, 'Checkout is slow', 'checkout', 78), alert(3, 'Checkout errors', 'checkout', 76, { firing: false, times: 1 })], firing: 2, start: { alert_id: 1, why: 'checkout needs search. It was the first alert.' }, may_move: true, project_id: 1, minutes: 10, may_set: true };
  if (path.startsWith('/api/devops/incidents/4/alerts/')) return { alerts: [], firing: 0, start: null, may_move: true, project_id: 1, new_incident: { id: 5, number: 'INC0000005' } };
  if (path === '/api/devops/incidents/4/runbook-draft') return method === 'POST' ? { id: 2 } : { service: 'checkout', existing: [{ id: 1, title: 'Checkout is slow', content: '1. Look at the pool' }], sources: [{ at: ago(60), kind: 'note', title: 'Note', text: 'Restarted the search workers' }, { at: ago(50), kind: 'rollback', title: 'Rolled back', text: 'to 4.1' }], draft: { title: 'Runbook: Checkout is slow', steps: [{ text: 'Restart the search workers', source: 0 }, { text: 'Roll back to 4.1', source: 1 }] }, note: 'No AI model is connected, so these are the recorded steps in their order.' };
  if (path === '/api/devops/alert-groups') return { minutes: 10 };
  if (path === '/api/devops/helper-counts') return { days: 90, helpers: [{ id: 'runbook_draft', label: 'Runbook drafts', choices: [{ id: 'saved', label: 'Saved as drafted', count: 3 }, { id: 'thrown_away', label: 'Thrown away', count: 1 }] }, { id: 'crash_fix', label: 'Kubernetes crashes', choices: [{ id: 'pull_request', label: 'Pull request opened', count: 0 }] }] };
  const access = (id, roleName, justification, more) => ({ id, status: 'PENDING_DEVOPS_APPROVAL', versionHash: 'v1', accessNumber: `ACC000000${id.slice(1)}`, createdAt: ago(200), evaluation: { roleName, risk: 'LOW', normalizedScope: 'sample/dev', request: { justification, environment: 'dev' } }, timeline: [{ id: 'e1', at: ago(100), action: 'question', detail: 'Until when do you need it?' }], ...more });
  if (path === '/api/devops/iam/approvals') return { approvals: [access('r1', 'Log reader', 'Find out why checkout is slow'), access('r2', 'Storage reader', 'Test data')] };
  if (path === '/api/devops/iam/access-requests' && method === 'GET') return { requests: [access('r1', 'Log reader', 'Find out why checkout is slow')] };
  if (/^\/api\/devops\/iam\/approvals\/r\d\/advice$/.test(path)) return { talk: [{ kind: 'question', text: 'Until when do you need it?', at: ago(100) }, { kind: 'answer', text: 'Until Friday', at: ago(90) }], advice: { kind: 'approve', reasons: ['The risk is low and it is not for a live environment.', 'It ends after 2 hours.'], reply: 'Approved: Log reader for 2 hours.', facts: [{ label: 'Risk', value: 'low' }, { label: 'Asked for', value: '2 hours' }, { label: 'Ticket', value: 'None' }] } };
  if (path.startsWith('/api/devops/iam/') && method === 'POST') return { status: 'ACTIVE', told: true };
  if (path === '/api/devops/k8s-failures/failures/3') return { failure: { id: 3, project_id: 1, environment: 'prod', cluster_uid: 'c', cluster_name: 'main', namespace: 'shop', pod_uid: 'p', pod_name: 'checkout-1', container_name: 'app', execution_key: 'x', workload: 'checkout', owner_ref: 'Deployment/checkout', exit_reason: 'OOMKilled', exit_code: 137, restart_count: 4, failure_kind: 'termination', completeness: 'complete', investigation_status: 'open', resources_json: '{"limits":{"memory":"256Mi"}}', status_json: '{}', occurred_at: ago(60), ingested_at: ago(59) }, note: '' };
  if (path === '/api/devops/k8s-failures/failures/3/fix') return { place: 'prod/shop/checkout/app/memory', project_id: 1, advice: { kind: 'memory', title: 'It ran out of memory', why: ['Kubernetes stopped app because it used more memory than its limit.', 'The limit was 256Mi.'], do: 'Raise the memory limit from 256Mi to 384Mi.', warn: 'If the memory use grows all the time, more memory only delays the next crash. Then look for a leak.', text: 'containers:\n  - name: app\n    resources:\n      limits:\n        memory: 384Mi', can_edit: true } };
  const made = { id: 1, source: 'terraform_fix', source_id: 'i-1', title: 'aws_instance.web: keep the version of the cloud', file: 'main.tf', before: 't3.small', after: 't3.large', address: 'https://github.com/sample/checkout/pull/70', state: 'merged', created_at: ago(5000), merged_at: ago(4000) };
  if (path === '/api/devops/k8s-restarts' && method === 'GET') return sampleRestarts();
  if (path === '/api/devops/k8s-restarts') return { id: 9, preview: samplePlan };
  if (path.startsWith('/api/devops/k8s-restarts/')) return {};
  if (path === '/api/devops/log-source') return { set: true, logs_key_ready: true, traces_key_ready: false, source: { project_id: 1, logs_address: 'https://grafana.example.com/api/datasources/proxy/uid/loki', logs_key: 'LOG_KEY_SHOP', logs_query: '{app="{service}"}', traces_address: '', traces_key: '' } };
  if (path === '/api/devops/incidents/4/logs' || path === '/api/devops/changes/7/logs') return { at: ago(60), link: 'https://grafana.example.com/explore', has_logs: true, has_requests: true, project_id: 1, admin: true, why: '', lines: [{ at: ago(61), text: 'pool has 0 free connections', level: 'warning' }, { at: ago(59), text: 'ERROR checkout failed for [email hidden]', level: 'error' }], requests: [{ at: ago(59), name: 'POST /pay', service: 'checkout', ms: 812, id: 'abc1' }] };
  if (path === '/api/devops/code-changes') return { manager: true, repositories: [{ id: 9, name: 'sample/checkout', project_id: 1, on: true }, { id: 10, name: 'sample/orders', project_id: 1, on: true }], changes: [made] };
  if (path === '/api/devops/code-changes/preview') return { preview: { files: ['k8s/checkout.yaml'], lines: [{ file: 'k8s/checkout.yaml', line: 21, before: '            memory: 256Mi', after: '            memory: 384Mi' }], check: 'abc' } };
  if (path === '/api/devops/code-changes/open') return { change: { ...made, id: 2, state: 'open' } };
  if (path === '/api/devops/code-changes/terraform') return body?.address ? { project_id: 1, record: 'i-1', known_changes: [{ number: 'CHG0000007', title: 'More power', by: 'dev.one', at: ago(900), link: '/changes/7' }], changes: [{ key: 'instance_type', from: 't3.small', to: 't3.large' }], effect: 'Going back stops and starts the server.', steps: ['Run terraform plan, and check that only aws_instance.web changes.'], danger: false } : { project_id: 1, record: 'vol-0002', known_changes: [], import: 'import {\n  to = aws_ebs_volume.imported\n  id = "vol-0002"\n}\n' };
  if (path.startsWith('/api/devops/code-changes/')) return {};
  return null;
}

/** Made-up answers for builds, workflows, the service map and the team overview. */
function samplePlatform(path) {
  if (path === '/api/devops/builds') return { repositories: [{ id: 9, name: 'sample/checkout' }] };
  if (path === '/api/devops/builds/9') {
    return { repository: 'sample/checkout', provider: 'github', runs: 200, manager: true,
      workflows: [{ workflow: 'Tests', runs: 120, failed: 14, minutes: 14.2, was_minutes: 8.1, slower: true, unreliable: 3, signs: ['It takes 14.2 minutes now. Before it took 8.1.', '3 commits passed only after another try, without a new commit.'], last_failed_id: 501 }, { workflow: 'Deploy', runs: 0, failed: 0, minutes: null, was_minutes: null, slower: false, unreliable: 0, signs: [], last_failed_id: null }],
      failed: [{ id: 501, workflow: 'Tests', branch: 'feature/prices', commit: 'abcdef1', title: 'Show new prices', result: 'failure', minutes: 6, started_at: ago(40), url: 'https://github.com/sample/checkout/actions/runs/501' }] };
  }
  if (path === '/api/devops/builds/9/start') return { branch: 'main', builds: [{ id: 2, name: 'Tests', release: false }, { id: 1, name: 'Deploy', release: true }] };
  if (path.startsWith('/api/devops/builds/9/runs/')) return { job: 'unit', step: 'Run tests', url: 'https://github.com/sample/checkout', found: { cause: 'A test failed.', advice: 'Run this test on your own computer and compare the two values.', lines: ['--- FAIL: TestPrice (0.00s)', '    price_test.go:9: 3, want 4'], retry: false, known: true } };
  if (path.startsWith('/api/devops/builds/9/release/')) return { title: 'Show new prices', number: 12, answer: { risk: 'medium', words: 'You can release this. Watch it closely.', reasons: [{ text: 'All checks passed.', level: 'good' }, { text: 'It changes payments.', level: 'careful' }], touches: ['payments'], after: ['Watch the error rate and the speed for the first 30 minutes.'] } };
  if (path === '/api/devops/flows') {
    const step = (id, action, label, risk, preview, state = 'waiting', result = '') => ({ id, action, label, risk, undo: 'Nothing is changed.', can_undo: false, preview, state, result, done_at: null });
    const run = (id, more) => ({ id, title: 'When a release fails: Show new prices', state: 'waiting', automatic: false, runbook: false, incident_id: 0, asked_by: '', decided_by: '', created_at: ago(30), finished_at: null, link: '/changes/7', can_decide: true, steps: [step(id * 10, 'tell_team', 'Tell the managers', 'low', 'Send the managers this message: Release failed'), step(id * 10 + 1, 'open_incident', 'Open an incident', 'medium', 'Open an incident: Release failed')], ...more });
    const flow = (id, name, kind, actions, more) => ({ id, project_id: 1, name, kind, service: '', environment: 'prod', actions, mode: 'ask', mode_note: '', clean_runs: 4, can_run_alone: false, ...more });
    return {
      manager: true, clean_runs_needed: 20, projects: [{ id: 1, name: project.name }], events: [{ id: 'release_failed', label: 'A release fails' }, { id: 'spending_jump', label: 'Spending jumps' }],
      actions: [{ id: 'tell_team', label: 'Tell the managers', risk: 'low', undo: "A sent message can't be taken back.", kinds: null }, { id: 'open_incident', label: 'Open an incident', risk: 'medium', undo: 'The incident is closed with a note.', kinds: null }],
      flows: [flow(1, 'When a release fails', 'release_failed', ['tell_team', 'open_incident']), flow(2, 'When spending jumps', 'spending_jump', ['tell_team'], { mode_note: 'The last run failed, so each run needs approval again.' })],
      ready: [flow(0, 'When a release fails', 'release_failed', ['tell_team', 'open_incident'])],
      runs: [run(1), run(2, { title: 'Runbook: Checkout is slow', state: 'approved', runbook: true, incident_id: 4, link: '', asked_by: 'sample.person', decided_by: 'dev.one', steps: [{ ...step(20, 'manual', 'Step for a person', '', 'Look at the pool'), undo: '' }] }), run(3, { state: 'done', decided_by: 'dev.one', steps: [{ ...step(30, 'open_incident', 'Open an incident', 'medium', 'Open an incident', 'done', 'Opened INC0000004.'), can_undo: true }] })],
    };
  }
  if (path === '/api/devops/terraform-compare') return { accounts: [{ id: 3, name: 'Sample AWS' }], total: 3, read_at: ago(90), differences: [{ state: 'changed', kind: 'server', name: 'aws_instance.web', id: 'i-1', resource: 1, words: 'Type is t3.small in Terraform and t3.large in the cloud.', suggest: 'Put the value you want into the code.' }, { state: 'missing', kind: 'server', name: 'aws_instance.old', id: 'i-0', resource: 0, words: 'Terraform knows it, but it was not found in the cloud.', suggest: 'Somebody may have deleted it by hand.' }, { state: 'not_in_code', kind: 'disk', name: 'vol-0002', id: 'vol-0002', resource: 2, words: 'It is in the cloud, but not in this Terraform file.', suggest: 'Find out who made it.' }] };
  if (path === '/api/devops/evidence/controls') {
    const control = (id, title, state, proof) => ({ id, title, state, proof, link: '/changes', soc2: 'CC8.1', iso: 'A.8.32' });
    return { controls: [control('a', 'The activity record can only grow', 'proven', 'The database refuses to change or delete a record.'), control('b', 'Live changes are approved', 'gap', 'Only 3 of 5 live changes of the last 90 days have a recorded approval.'), control('c', 'Databases have backups', 'unknown', 'There is no record of this yet.')], unused_accounts: [{ id: 5, username: 'dev.old', last_seen_at: ago(200000) }], never_seen: 2 };
  }
  if (path === '/api/devops/service-map') {
    const service = (name, more) => ({ project_id: 1, project: project.name, service: name, team: 'Payments', environments: ['prod'], repo: 'sample/checkout', needs: ['search'], release: { id: 7, number: 'CHG0000007', state: 'monitoring', at: ago(90) }, open_incidents: 1, open_problems: 3, resources: [resource(1, 'checkout-db', 'database')], runbook: true, goal: true, risks: ['No restore test of the database checkout-db is recorded.', 'The database checkout-db can be reached from the internet.'], ...more });
    const resource = (id, name, kind) => ({ id, name, kind, region: 'eu-west-1', state: 'available', environment: 'prod', owner: '', service: '', confirmed: false, network: 'vpc-1', reach: kind === 'database' ? { open: true, ports: ['5432'] } : null, restored: null });
    return { manager: true, services: [service('checkout'), service('search', { team: '', repo: '', needs: [], release: null, open_incidents: 0, open_problems: 0, resources: [], risks: ['No owner. Nobody is told when it breaks.', 'No runbook.', 'No service level goal, so nobody knows when it is too slow.'] })], loose: [resource(2, 'vol-0002', 'disk')], space: [{ name: 'checkout-db', used_gb: 61.4, size_gb: 100, days: 41, state: 'later', words: 'Full in about 41 days, if it goes on like this. It grows by 6.6 GB a week.' }] };
  }
  if (path === '/api/devops/role-home') {
    const row = (label, value, before, link, more) => ({ label, value, before, link, bad: true, money: false, unit: '', ...more });
    const numbers = [row('New incidents this week', 3, 5, '/incidents'), row('Failed releases this week', 2, 1, '/changes'), row('Cloud bill, last 30 days', null, null, '/cost/cut', { money: true, unit: 'USD' }), row('Savings proven on the bill, a month', 61, null, '/cost/cut', { bad: false, money: true, unit: 'USD' })];
    return { roles: [{ id: 'management', label: 'Management', numbers, next: [{ text: 'Find out why 2 releases failed.', link: '/changes' }] }, { id: 'sre', label: 'Reliability', numbers: numbers.slice(0, 2), next: [] }] };
  }
  if (path === '/api/devops/incidents/4/why') return { causes: [{ kind: 'release', title: 'CHG0000007 Show new prices', why: 'This change went to the same service 10 min before.', link: '/changes/7', minutes_before: 10, fit: 'strong', check: 'Compare the errors before and after this change.' }, { kind: 'provider', title: 'Sample Cloud: Slow network', why: 'A provider reported a problem at that time.', link: '/external-status', minutes_before: null, fit: 'weak', check: 'Read the page of the provider.' }], not_checked: ['cloud resources'], logs: '', may_set_logs: true, project_id: 1 };
  return null;
}

/** Made-up answers for "Check my app". Check 8 is still running. */
function sampleCheckAnswer(path, body) {
  const check = (id, more) => ({ id, project_id: 1, target_id: 3, repo_id: 9, kind: 'web', level: 'read', place: 'shop.example.com', state: 'done', percent: 100, step: '', error: '', checked: ['14 pages and 6 scripts', 'Certificate and cookies'], not_checked: ['/account needs a sign-in'], commit: '', package_scan_id: 0, pr_number: 0, stop_asked: false, trigger: 'manual', created_at: ago(30), started_at: ago(30), finished_at: ago(27), open_problems: 4, serious_problems: 2, service: 'checkout', ...more });
  const problem = (id, title, severity, part, file, more) => ({
    id, project_id: 1, place: 'shop.example.com', service: 'checkout', kind: 'web', part, rule: 'web.sample', title, severity, state: 'proven', status: 'open', file, line: 0, proof: 'Access-Control-Allow-Origin: https://other.example', why: 'Another site can read answers of a signed-in person.', fix: 'Allow only your own sites.', cwe: 'CWE-942', tool: 'OpsTrellis 1.0', owner: '', due_at: null, first_seen_at: ago(4000), last_seen_at: ago(27), source_url: '', used_in_attacks: false, internet: 'yes', live: 'yes', has_fix: 'yes', overdue: false, rank: id, reasons: ['It can be reached from the internet', 'High severity'], ai: null, helpful: 0, wrong: 0, last_check_id: 7, target_id: 3, ...more,
  });
  const problems = [
    problem(1, 'A Stripe key is in a public script', 'critical', 'secret', '/app.js', { proof: 'sk_live_…Q3', line: 12 }),
    problem(2, 'Any site may read answers of a signed-in person', 'high', 'web', '/', { ai: { explanation: 'The server trusts every site.', impact: 'Another site could read orders.', fix: 'List your own sites.', code_change: "origin: ['https://shop.example.com']", likely_false_alarm: false, false_alarm_reason: '' } }),
    problem(3, 'lodash has a known weakness', 'medium', 'packages', 'package-lock.json', { state: 'review', owner: 'Payments', internet: 'unknown' }),
    problem(4, 'The page can be shown inside another site', 'low', 'web', '/about', { status: 'fixed' }),
    problem(5, 'sample/crypto 0.31.0: Sign-in can be passed', 'critical', 'packages', 'backend/go.mod', { place: 'sample/orders', service: '', rule: 'CVE-1', package: 'sample/crypto', fixed_version: '0.35.0', internet: 'unknown', kind: 'package' }),
    problem(6, 'sample/crypto 0.31.0: The server can stop', 'medium', 'packages', 'backend/go.mod', { place: 'sample/orders', service: '', rule: 'CVE-2', package: 'sample/crypto', fixed_version: '0.40.1', internet: 'unknown', kind: 'package' }),
    problem(8, 'left-pad 1.2.0 has a known weakness', 'high', 'packages', 'web/package-lock.json', { place: 'sample/orders', service: '', rule: 'CVE-3', package: 'left-pad', fixed_version: '1.3.4', direct: true, internet: 'unknown', kind: 'package' }),
    problem(7, 'Other sites can read the orders', 'high', 'web', '/orders', { rule: 'web.orders', incident: { id: 4, number: 'INC0000004', open: true } }),
  ];
  const target = { id: 3, project_id: 1, environment: 'production', address: 'https://shop.example.com/', host: 'shop.example.com', owner: 'Payments', token: 'opstrellis-sample', proof: 'dns', proof_repo_id: 0, proof_at: ago(3000), proof_until: ago(-90000), hosts: [], paths: [], blocked_paths: ['/admin'], speed: 2, window_from: 0, window_to: 0 };
  if (path === '/api/devops/checks' && body?.confirmed) return { id: 8 };
  if (path === '/api/devops/checks') return { checks: [check(8, { state: 'running', percent: 40, step: 'Reading page 6 of 14' }), check(7), check(6, { kind: 'code', place: 'sample/checkout', service: 'checkout', state: 'failed', error: 'GitHub did not answer.', open_problems: 0 })] };
  if (path === '/api/devops/checks/options') return { manager: true, github_app: true, ai_on: true, secrets_ready: true, projects: [{ id: 1, name: project.name }], targets: [target], repositories: [{ id: 9, project_id: 1, name: 'sample/checkout', provider: 'github', owner_team: '', service_id: 0, service: '', facts: { languages: ['TypeScript'], frameworks: ['React'] }, pr_checks: true, pr_block: false, with_app: true, suggested_service_id: 4, suggested_service: 'checkout', suggested_owner: 'Payments' }] };
  if (path === '/api/devops/checks/problems') return { problems, routes: [{ app: 'checkout', words: 'Someone could come in through the first problem, use the second one to get further. This is possible, not proven. Fixing one step breaks the route.', steps: problems.slice(0, 2).map((one) => ({ id: one.id, title: one.title, place: one.place, why: 'It can be reached from the internet.' })) }] };
  if (path.startsWith('/api/devops/checks/problems/')) return { problem: problems[Number(path.split('/')[5]) - 1] || problems[0], events: [{ kind: 'detected', detail: 'First found', created_at: ago(4000) }], exceptions: [] };
  if (path === '/api/devops/checks/schedules') return { schedules: [{ id: 1, place: 'shop.example.com', kind: 'web', every_days: 7, next_at: ago(-4000), last_problem: '' }] };
  if (path === '/api/devops/checks/8') return { check: check(8, { state: 'running', percent: 40, step: 'Reading page 6 of 14', checked: [], not_checked: [] }), problems: [], pull_request_problems: [] };
  if (path.startsWith('/api/devops/checks/')) return { check: check(7), problems, pull_request_problems: [] };
  if (path === '/api/devops/check-targets/3/api-file') return { file: { base: target.address, first_secret_id: 1, second_secret_id: 0, samples: {}, operations: [{ method: 'GET', path: '/orders/{id}', needs: ['id'] }, { method: 'DELETE', path: '/orders/{id}', needs: [] }] } };
  if (path.startsWith('/api/devops/check-targets/')) return { target, proven: true, file_path: '/.well-known/opstrellis-check.txt', approvals: [{ id: 2, requested_by: 2, requester: 'dev.one', reason: 'Yearly test', state: 'open', approvals: 1, expires_at: ago(-5000) }], events: [{ person: 'dev.one', action: 'prove by dns', outcome: 'allowed', reason: '', at: ago(3000) }] };
  if (path === '/api/devops/github-app') return { ready: true, connections: [{ id: 1, account: 'sample', state: 'connected', detail: '', can_comment: true, repositories: 1, checked_at: ago(60), manage_url: 'https://github.com/settings/installations/1' }] };
  if (path === '/api/devops/secrets') return { ready: true, secrets: [{ id: 1, project_id: 1, name: 'Test user 1', purpose: 'API check', owner_id: 1, owner: 'sample.person', created_at: ago(9000), last_used_at: ago(300), ends_at: null, ended: false }] };
  return {};
}

function sampleHandover() {
  return {
    id: 5, team_name: 'Payments', timezone: 'UTC', shift_date: '2026-12-24', outgoing_name: 'sample.person', incoming_name: 'dev.one', incoming_user_id: 2, state: 'draft', revision: 1, notes: '',
    collection_status: 'partial', missing_sections: ['Maintenance windows could not be read.'], freshness: 'Collected just now', incident_assignment: 'Incidents stay with their owners.',
    items: [{ id: 1, source_type: 'incident', source_ref: 'INC0000004', title: 'Checkout is slow', owner_name: 'Unknown', state: 'investigating', next_action: 'Keep watching', href: '/incidents/4', critical: true, section: 'open_work' }],
    actions: [{ id: 1, title: 'Renew the certificate', owner_name: 'dev.one', next_action: '', status: 'open', carried: true, source_ref: '' }], revisions: [], people: [{ user_id: 2, name: 'dev.one' }], delta: { added: [], removed: [], changed: [], note: '' },
    can_edit: true, can_submit: true, can_acknowledge: false, can_cancel: true, can_reassign: false,
  };
}

const cite = {
  incident: { kind: 'incident', id: 4, number: 'INC0000004', title: 'Checkout is slow', href: '/incidents/4' },
  change: { kind: 'change', id: 7, number: 'CHG0000007', title: change.title, href: '/changes/7' },
};

/** What the server would say. The assistant's own rules are checked by the Go tests. */
function assistantReply(state, body) {
  state.asked.push(body);
  const base = { answer_id: state.asked.length, mode: 'answer', notice: '', unknowns: [], links: [], record: body.record?.kind === 'incident' ? cite.incident : null };
  const cited = (body.history || []).flatMap((turn) => turn.records);
  if (/approved/i.test(body.query)) {
    if (!cited.some((record) => record.kind === 'change')) return { ...base, statements: [], unknowns: ['Nothing says what "it" is.'] };
    return { ...base, statements: [{ text: 'dev.one approved it after the policy checks passed.', citations: [cite.change] }], unknowns: ['No rollback step is recorded on CHG0000007.'] };
  }
  if (/seen this/i.test(body.query)) {
    return { ...base, mode: 'evidence', notice: 'The written answer is unavailable right now. These are the records behind your question.', statements: [{ text: 'INC0000004: Checkout is slow. Status: investigating.', citations: [cite.incident] }] };
  }
  return {
    ...base, links: [{ label: 'Review recent changes', href: '/incidents/4#recent-changes' }],
    statements: [{ text: 'Suspected, not confirmed: the checkout pool change was released 10 minutes before the first alert.', citations: [cite.change] }, { text: 'Not cited, so never shown.', citations: [] }],
  };
}

/** The short summary the server makes of one record. */
function briefReply(state, { record, version }) {
  const said = (text, ...citations) => ({ text, citations });
  if (record.kind === 'request') {
    const place = (key, title) => ({ kind: 'request', id: 41, number: title, title: `${title} evidence`, href: `/tickets?id=41#evidence-${key}` });
    const next = `request ${state.planHash}`;
    if (version === next) return { unchanged: true };
    return {
      answer_id: 900, notice: 'Put together from the records by fixed rules, without AI.', updated_at: ago(0), version: next, plan_hash: state.planHash, record: { kind: 'request', id: 41, number: 'Request #41', href: '/tickets?id=41' },
      sections: [{ key: 'brief', title: '', statements: [said('The plan deletes 1 resource: aws_sqs_queue.old.', place('plan', 'Plan')), said('Not written down or not received yet: a cost estimate and a rollback step.', place('cost', 'Cost')), { text: 'No link, so never shown.', citations: [] }] }],
      question: said('Who has checked that nothing still depends on aws_sqs_queue.old?', place('plan', 'Plan')),
    };
  }
  const draft = { answer_id: 902, notice: 'Put together from the records by fixed rules, without AI.', updated_at: ago(0), version: `${record.kind} 1`, plan_hash: '', record: cite.incident };
  if (record.kind === 'alert') {
    const home = { kind: 'alert', id: 40, number: 'Alert history', title: 'High latency on checkout', href: '/alert-suggestions?alert=40' };
    return { ...draft, record: home, sections: [{ key: 'why', title: 'The change', statements: [said('High latency on checkout fired 6 times in 11 days. 5 recovered with nobody acting.', home)] }] };
  }
  if (record.kind === 'review') {
    return {
      ...draft,
      sections: [
        { key: 'impact', title: 'Impact', statements: [said('Unknown. No record states the impact.', cite.incident)] },
        { key: 'timeline', title: 'Timeline', statements: [said('Acknowledged after 10 minutes.', cite.incident)] },
        { key: 'suspected', title: 'What is suspected', statements: [said('Suspected, not confirmed: CHG0000007 was released before it started.', cite.change)] },
        { key: 'helped', title: 'What helped', statements: [] },
        { key: 'slowed', title: 'What slowed people down', statements: [said('No runbook you can open covers checkout.', cite.incident)] },
        { key: 'actions', title: 'Suggested actions', statements: [said('Write a runbook for checkout.', cite.incident)] },
      ],
    };
  }
  if (record.kind === 'handover') {
    const home = { kind: 'handover', id: 5, number: 'Handover', title: 'Payments', href: '/on-call/handovers/5#summary' };
    return {
      ...draft,
      sections: [
        { key: 'missing', title: 'Could not be read', statements: [said('Not checked: Maintenance windows could not be read.', home)] },
        { key: 'open', title: 'Open work', statements: [said('Critical: Checkout is slow. State: investigating. No owner is recorded.', cite.incident)] },
        { key: 'changed', title: 'What changed', statements: [] },
        { key: 'risks', title: 'Risks for the next shift', statements: [said('Raise checkout pool size. State: scheduled.', cite.change)] },
        { key: 'actions', title: 'Unfinished actions', statements: [said('Not finished: Renew the certificate.', { ...home, href: '/on-call/handovers/5#actions' })] },
      ],
    };
  }
  if (record.kind === 'overview') {
    if (!state.away) return { hidden: true };
    return { ...draft, sections: [{ key: 'news', title: 'Since 24 Dec 2026 08:00 UTC', statements: [said('New incident, high, still open: Checkout is slow.', cite.incident)] }] };
  }
  const next = `incident ${state.notes.length} ${state.ruledOut} ${state.incident.suspected_change_id}`;
  if (version === next) return { unchanged: true };
  const timeline = { ...cite.incident, href: '/incidents/4#timeline' };
  const note = state.notes.at(-1);
  return {
    answer_id: 901, notice: 'Put together from the records by fixed rules, without AI.', updated_at: ago(0), version: next, plan_hash: '', record: cite.incident,
    sections: [
      { key: 'known', title: 'What we know', statements: [said('Checkout is slow. Status: investigating.', cite.incident), ...(note ? [said(`Latest note: “${note.detail}”`, timeline)] : [])] },
      { key: 'suspected', title: 'What is suspected', statements: state.ruledOut ? [] : [said('Suspected, not confirmed: CHG0000007 (Raise checkout pool size) was released 10 min before the incident started.', cite.change)] },
      { key: 'unknown', title: 'Not known yet', statements: [said('The cause is not confirmed.', cite.incident)] },
    ],
  };
}

function answer(state, method, path, body, query = new URLSearchParams()) {
  const incident = state.incident;
  const ok = (value) => ({ status: 200, value: { status: 'ok', ...value } });
  if (path === '/api/devops/me') return ok({ user, devops_profile: { is_manager: true } });
  if (path === '/api/devops/workspace') {
    return ok({
      workspace: {
        title: 'Overview', subtitle: '', viewer: 'sample.person',
        needs_you: [{ id: 'request-41', kind: 'approval', title: 'Approve sample-queue', meta: 'Production request', href: '/approval-center?id=41', tone: 'danger', reason: 'Overdue', at: ago(200) }],
        failed: [], pipeline: { project_name: project.name, stages: [{ env: 'dev', status: 'ok', summary: 'Healthy', href: '/changes', active: true, updated_at: ago(30) }] },
        activity: [{ id: 'a1', summary: 'Change released', detail: 'CHG0000007', href: '/changes/7', tone: 'info', at: ago(90) }],
      },
    });
  }
  if (path === '/api/devops/project-analytics') {
    const row = { id: 1, name: project.name, code: project.code, status: 'active', stage: 'ready', requests: 22, pending: 2, completed: 20, services: 3, teams: 1 };
    const split = (...parts) => parts.map(([label, count]) => ({ key: label, label, count }));
    return ok({
      analytics: {
        summary: { project_count: 1, ready_count: 1, needs_setup_count: 0, archived_count: 0, total_request_count: 22, pending_request_count: 2, completed_request_count: 20, active_user_count: 3, mapped_team_count: 1 },
        environment_request_distribution: split(['dev', 19], ['uat', 3]), cloud_request_distribution: split(['gcp', 22]),
        service_request_distribution: split(['gcp:cloud-storage', 12], ['gcp:storage', 5], ['gcp:gke', 4], ['gcp:cloud-sql', 1]), risk_distribution: split(['high', 1]),
        lead_time: { average_hours: 233.1, completed_requests: 20 }, top_projects_by_requests: [row], approval_bottlenecks: [row], top_risk_projects: [row],
      },
    });
  }
  if (path === '/api/devops/approval-sla') {
    const part = (label, pending) => ({ key: label, label, pending_count: pending, overdue_count: 1, avg_age_hours: 9.4, oldest_age_hours: 26.2 });
    return ok({
      sla: {
        summary: { pending_count: 3, overdue_count: 1, due_soon_count: 1, avg_age_hours: 9.4, oldest_age_hours: 26.2, manager_queue: 1, devops_queue: 2, final_review_queue: 0 },
        by_project: [part(project.name, 3)], by_environment: [part('prod', 2), part('dev', 1)], by_team: [part('Payments', 3)], by_approver: [],
        aging_buckets: [['< 4h', 1], ['4h - 12h', 1], ['12h - 24h', 0], ['24h - 72h', 1], ['> 72h', 0]].map(([label, count]) => ({ key: label, label, count })),
      },
    });
  }
  if (path === '/api/devops/credential-audit') {
    const item = { item_key: 'a', category: 'credential', source: 'env', resource_name: 'SAMPLE_TOKEN', resource_type: 'Long-lived process secret', days_remaining: 0, status: 'expiring_30d', recommendation: 'Replace with a short-lived identity, then remove it from CI.', workflow_state: 'acknowledged', workflow_note: 'Owner notified', workflow_updated_at: ago(300), workflow_updated_by_username: 'dev.one' };
    return ok({
      entries: [],
      expiry_tracker: {
        summary: { total_items: 2, actionable_count: 1, acknowledged_count: 1, in_progress_count: 0, rotated_count: 0, credential_items: 1, secret_items: 1, certificate_items: 0, expired_count: 1, expiring_within_30_days: 1, expiring_within_60_days: 1, healthy_count: 0 },
        items: [item, { ...item, item_key: 'b', resource_name: 'orders-db', resource_type: 'secret', project_name: project.name, project_code: project.code, cloud: 'aws', environment: 'prod', namespace: 'orders', expires_at: ago(3000), status: 'expired', workflow_state: 'open', workflow_note: '', workflow_updated_at: '', workflow_updated_by_username: '' }],
      },
    });
  }
  if (path === '/api/devops/scorecards') {
    const checks = [['owner', 'Owner', 'pass'], ['slo', 'SLO', 'unknown'], ['incidents', 'Open incidents', 'pass'], ['runbook', 'Runbook', 'fail'], ['change', 'Last change', 'unknown']].map(([key, label, state]) => ({ key, label, state, passed: state === 'pass' }));
    return ok({ scorecards: [{ service_id: 3, service: 'checkout', team: 'Payments', score: 67, score_state: 'known', open_incidents: 0, checks, dora: [{ key: 'deploy_frequency', label: 'Deploy frequency', value: 0, unit: '', band: 'none' }] }], items: [] });
  }
  if (path === '/api/devops/promotions') {
    const move = { request_id: 41, project_id: 1, project_name: project.name, project_code: project.code, team: 'Payments', environment: 'dev', next_environment: 'uat', cloud: 'gcp', service: 'checkout', status: 'completed', client_name: 'checkout-api' };
    const check = (key, label, status, detail) => ({ key, label, status, detail });
    const passed = check('incidents', 'Open incidents', 'ready', 'No open incident for this service.');
    const gate = { target_environment: 'uat', status: 'ready', summary: 'All checks passed.', can_promote: true, checks: [passed], approval_history: [] };
    const approval = { id: 3, approved_by: 1, approved_by_username: 'sample.person', approved_at: ago(60), expires_at: ago(-1380), note: 'Tested on Monday', state: 'active' };
    const risky = { ...check('recent_high_risk_merge', 'Recent high-risk merge', 'attention', 'A high-risk merge went in 2 days ago.'), change_brief: { headline: 'Changes the payment retry rules', changing: [], risk_because: ['It touches a payment path'] } };
    return ok({ promotions: [
      { ...move, gate },
      { ...move, request_id: 40, service: 'orders-queue', environment: 'uat', next_environment: 'prod', gate: { ...gate, status: 'attention', summary: 'A recent merge needs a second look.', can_promote: false, requires_acknowledgement: true, comment_required: true, checks: [passed, risky] } },
      { ...move, request_id: 39, service: 'invoices-db', environment: 'uat', next_environment: 'prod', cloud: 'aws', latest_promoted_id: 44, latest_promoted_env: 'prod', latest_promoted_status: 'in_progress', gate: { ...gate, approved: true, approval, approval_history: [approval], summary: 'Approval recorded by sample.person.' } },
      { ...move, request_id: 38, service: 'search', gate: { ...gate, status: 'blocked', can_promote: false, summary: 'One critical incident is still open.', checks: [{ ...passed, status: 'blocked', detail: 'INC0000004 is open.' }] } },
      ...[30, 29, 28].map((request_id) => ({ ...move, request_id, service: 'cloud-storage', gate: { ...gate, checks: [], summary: 'No gate is set.' } })),
    ] });
  }
  if (path === '/api/devops/deploy-intelligence') {
    if (!query.get('owner')) return ok({ repos: [{ id: 1, owner: 'sample', name: 'checkout', merge_count: 2, last_merged_at: ago(400) }, { id: 2, owner: 'sample', name: 'docs', merge_count: 0 }], projects: [] });
    const merge = (pr_number, title, risk_level, minutes) => ({ id: pr_number, repo_owner: 'sample', repo_name: 'checkout', pr_number, title, author: 'dev.one', merged_at: ago(minutes), risk_level, score: 40, commit_count: 3, pr_url: `https://github.com/sample/checkout/pull/${pr_number}` });
    return ok({ events: [merge(61, 'Change payment retry rules', 'high', 400), merge(60, 'Show the order number on the receipt', 'low', 3000)] });
  }
  if (path === '/api/cost/cut') return ok(sampleCutCost());
  const platform = sampleHelpers(path, body, method) || samplePlatform(path);
  if (platform) return ok(platform);
  if (path.startsWith('/api/devops/checks') || path.startsWith('/api/devops/check-targets') || path === '/api/devops/github-app' || path === '/api/devops/secrets') return ok(sampleCheckAnswer(path, body));
  if (path === '/api/devops/ai/settings') return ok({ connected: true, provider: 'openai', model: 'sample-model', all_on: true, areas: [
    { id: 'assistant', label: 'Assistant', hint: 'Answers questions.', uses_code: false, enabled: true, allow_source_code: false, monthly_limit: 2000, used_this_month: 40, tokens_this_month: 90000, cost_this_month: 0.42 },
    { id: 'security', label: 'Security checks', hint: 'Explains a problem and suggests a fix.', uses_code: true, enabled: true, allow_source_code: false, monthly_limit: 500, used_this_month: 12, tokens_this_month: 9000, cost_this_month: null }] });
  if (path === '/api/devops/security/overview') {
    return ok({ critical_findings: 2, high_findings: 5, affected_services: 2, registered_services: 24, scanned_repositories: 6, unscanned_repositories: 3, kev_matches: 1, overdue: 1, intelligence_synced_at: ago(90), intel_new_matches: 1, intel_repos_assessed: 6, intel_open_matches: 4, github_token_configured: true });
  }
  if (path === '/api/devops/security/findings') {
    const finding = (id, package_name, severity, more = {}) => ({ id, repository: 'sample/checkout', service: 'checkout', canonical_id: `CVE-2026-10${id}`, title: `Sample issue in ${package_name}`, severity, priority: 'review', lifecycle: 'open', patch_state: 'fix_available', package_name, installed_version: '4.17.20', first_fixed_version: '4.17.21', kev: false, direct: true, match_source: 'scan', last_seen_at: ago(200), ...more });
    return ok({ findings: [
      finding(11, 'express', 'critical', { priority: 'urgent', due_at: ago(-8000), owner: 'Payments' }),
      finding(12, 'left-over-parser', 'medium', { patch_state: 'no_known_fix', first_fixed_version: '', service: '' }),
      finding(13, 'lodash', 'high', { kev: true, overdue: true, priority: 'emergency', due_at: ago(3000), owner: 'Payments' }),
      finding(14, 'jsonwebtoken', 'high', { priority: 'high', direct: false, parent_package: 'auth-kit', lifecycle: 'in_remediation' }),
    ] });
  }
  if (path === '/api/devops/security/services') {
    const row = { service_id: 3, service: 'checkout', repository: 'sample/checkout', team: 'Payments', technologies: ['Node.js'], critical_findings: 2, high_findings: 3, patch_readiness: 'Upgrade candidate', coverage: 'Scanned', last_scan_at: ago(200) };
    return ok({ services: [row, { ...row, service_id: 4, service: 'search', repository: '', critical_findings: 0, high_findings: 0, technologies: [], patch_readiness: 'Unknown', coverage: 'Not scanned', last_scan_at: '' }] });
  }
  if (path === '/api/devops/security/scans') {
    const scan = { id: 9, state: 'succeeded', stage: 'done', repository: 'sample/checkout', repo_id: 1, commit_sha: 'abcdef1234567', discovered_modules: 3, assessed_modules: 3, finding_count: 4, created_at: ago(205), finished_at: ago(200) };
    return ok({ scans: [scan, { ...scan, id: 8, state: 'failed', stage: 'clone', repository: 'sample/docs', error: 'The repository could not be read.', finding_count: 0, assessed_modules: 0 }] });
  }
  if (path === '/api/devops/security/plans') return ok({ plans: [{ id: 5, repository: 'sample/checkout', package_name: 'lodash', current_version: '4.17.20', target_version: '4.17.21', action: 'upgrade_package', status: 'fix_available', label: 'Upgrade lodash', estimated: true }] });
  if (path === '/api/devops/security/repositories') return ok({ repositories: [{ id: 1, repository: 'sample/checkout', collection_mode: 'hosted', schedule_minutes: 1440, alert_min_severity: 'high', branch: 'main', access_state: 'reachable', last_inventory_at: ago(200), enabled: true }] });
  if (path === '/api/devops/workspace/day') return ok(sampleDay());
  if (path === '/api/devops/services') {
    return ok({ services: [], total: 24, folders: [], gaps: [{ key: 'owner', count: 3, detail: 'Of 24 services' }, { key: 'slo', count: 9, detail: 'Of 24 services' }, { key: 'certificates', count: 1, detail: 'Of 12 certificates' }, { key: 'cost', count: null, detail: 'Billing data could not be checked' }] });
  }
  if (path === '/api/devops/projects') return ok({ projects: [project], owner_teams: [], portal_teams: [] });
  if (path === '/api/devops/outbound-webhooks') {
    return ok({
      webhooks: [{ id: 4, url: 'https://tool.example.com/hooks/opstrellis', events: 'approved,rejected', enabled: true, has_secret: true }],
      events: [{ id: 'approved', label: 'Request approved', hint: 'A person approved a request.' }, { id: 'rejected', label: 'Request rejected', hint: 'A person rejected a request.' }],
    });
  }
  if (path === '/api/devops/inbound-sources') return ok({ sources: [{ id: 1, kind: 'change,grafana', name: 'Checkout deploy', has_secret: true, enabled: true }] });
  if (path === '/api/me/api-keys') return ok({ api_keys: [{ id: 1, name: 'Nightly report', scopes: 'history:read', last_used_at: ago(90), created_at: ago(9000) }, { id: 2, name: 'Old job', scopes: 'history:raed', last_used_at: null, created_at: ago(90000) }] });
  if (path === '/api/copilot') return state.assistantDown ? { status: 500, value: { error: 'internal' } } : ok(assistantReply(state, body));
  if (path === '/api/copilot/brief') {
    state.briefs += 1;
    return state.briefDown ? { status: 500, value: { error: 'internal' } } : ok(briefReply(state, body));
  }
  if (path === '/api/devops/incidents/4/recent-changes/7/not-cause') {
    state.ruledOut = method === 'POST';
    if (state.ruledOut) Object.assign(incident, { suspected_change_id: 0, suspected_change_number: '' });
    return ok({});
  }
  if (path === '/api/copilot/feedback') {
    state.rated.push(body);
    return ok({});
  }
  if (path === '/api/devops/assistant') {
    if (method === 'PATCH') Object.assign(state.assistant, body);
    return ok({
      settings: state.assistant, model_ready: true, complaints: [{ feature: 'incident', reason: 'It named the wrong change', at: ago(500) }],
      weeks: [
        { week: '2026-12-21', feature: 'incident', questions: 14, written: 11, people: 5, useful: 6, not_right: 2, average_ms: 3400 },
        { week: '2026-12-21', feature: 'cost', questions: 2, written: 0, people: 1, useful: 0, not_right: 0, average_ms: 0 },
      ],
    });
  }
  if (path === '/api/devops/alert-suggestions') {
    if (method === 'POST') {
      if (!state.alerts) return { status: 404, value: { error: 'This suggestion is no longer offered.' } };
      state.turnedDown = body.reject ? { reason: body.reason, by: 'sample.person', at: ago(0) } : null;
      return ok({});
    }
    const past = (days, minutes, outcome = 'alone', more = {}) => ({ started_at: ago(days * 1440), minutes, outcome, quiet: minutes !== null && minutes < 5, ...more });
    const item = {
      id: 40, title: 'High latency on checkout', service: 'checkout', service_id: 1, environment: 'prod', change: 'wait', wait_minutes: 5, fired: 6, days: 11, recovered_alone: 5, incidents: 1, acted: 1, unknown: 1, quieted: 4, missed: 0, can_decide: !state.readOnly,
      text: 'Make this alert wait 5 more minutes before it fires. 4 of the last 6 alerts would not have fired, and no alert that somebody acted on would have been missed. A real problem would be reported 5 minutes later.',
      past: [past(1, null), past(3, 45, 'acted', { incident_id: 4, incident_number: 'INC0000004' }), past(5, 2), past(7, 4), past(9, 3), past(11, 0)],
      ...(state.turnedDown ? { rejected: state.turnedDown } : {}),
    };
    return ok({ suggestions: state.alerts && !state.turnedDown ? [item] : [], rejected: state.turnedDown ? [item] : [], alerts: state.alerts ? 4 : 0, too_little: state.alerts ? 2 : 0, kept_as_is: state.alerts ? 1 : 0, period_days: 90 });
  }
  if (path === '/api/devops/approval-queue') {
    const waiting = [request, { ...request, id: 42, service: 'mail-queue', risk: { level: 'low', reasons: [], missing: [] }, due_date: null, due_status: '' }].filter((one) => (one.id === 41 || state.twoWaiting) && !state.decided.some((made) => made.id === one.id));
    return ok({ requests: waiting, total_count: waiting.length });
  }
  const decision = /^\/api\/devops\/requests\/(\d+)\/(approve|reject)$/.exec(path);
  if (decision) {
    state.decided.push({ id: Number(decision[1]), action: decision[2], reason: body.reason });
    return ok({});
  }
  if (path === '/api/devops/requests/42') return ok({ request: { ...request, id: 42, service: 'mail-queue', plan_review: { has_plan: false }, evidence: { ...request.evidence, risk: { level: 'unknown', reasons: [], missing: ['No plan'] } } } });
  if (path === '/api/devops/requests/42/comments' || path === '/api/devops/requests/42/timeline') return ok({ comments: [], timeline: [] });
  if (path === '/api/devops/incidents/4/acknowledge') {
    Object.assign(incident, { status: 'acknowledged', owner_user_id: incident.owner_user_id || 1, owner_username: incident.owner_username || 'sample.person' });
    return ok({ incident });
  }
  if (path === '/api/devops/requests') {
    const past = [['gke', 'in_progress'], ['cloud-storage', 'completed'], ['a-service-with-a-long-name', 'completed'], ['cloud-sql', 'rejected']].map(([service, status], index) => ({ ...request, id: 30 - index, service, status, env: index ? 'dev' : 'prod', created_by_username: 'a.person.with.a.long.name', updated_at: ago(3000 * (index + 1)) }));
    return ok({ requests: [request, ...past], total_count: 5, limit: 25, offset: 0 });
  }
  if (path === '/api/oncall/days') {
    const month = query.get('month') || new Date().toISOString().slice(0, 7);
    const people = [{ user_id: 1, name: 'sample.person' }, { user_id: 2, name: 'dev.one' }, { user_id: 3, name: 'dev.two' }];
    const now = new Date().toISOString().slice(0, 10);
    const count = new Date(Date.UTC(Number(month.slice(0, 4)), Number(month.slice(5)), 0)).getUTCDate();
    const days = Array.from({ length: count }, (_, index) => {
      const date = `${month}-${String(index + 1).padStart(2, '0')}`;
      const turn = Math.floor(Date.parse(date) / 86400000 / 3);
      const [first, second] = [people[turn % 3], people[(turn + 1) % 3]];
      return { date, label: date, weekday: '', today: date === now, teams: [
        { team_id: 1, team_name: 'Payments', ...first, backup_user_id: second.user_id, backup_name: second.name, status: 'scheduled' },
        { team_id: 2, team_name: 'Search and catalogue', ...(turn % 3 ? second : { user_id: 0, name: '' }), status: 'scheduled' },
        { team_id: 3, team_name: 'Platform', user_id: 0, name: '', status: 'scheduled' },
      ] };
    });
    return ok({ days, teams: [1, 2, 3].map((team_id) => ({ team_id, roster: people })) });
  }
  if (path === '/api/devops/requests/41') return ok({ request: { ...request, plan_review: { ...request.plan_review, plan_hash: state.shownPlan || 'plan-1' } } });
  if (path === '/api/devops/requests/41/comments') return ok({ comments: [] });
  if (path === '/api/devops/requests/41/timeline') return ok({ timeline: [{ id: 1, kind: 'audit', action: 'created', details: 'Opened', username: 'dev.one', created_at: ago(3000) }] });
  if (path === '/api/devops/changes') return ok({ changes: [change] });
  if (path === '/api/devops/changes/7') return ok({ change, linked_incidents: [{ id: 4, incident_number: 'INC0000004', summary: incident.summary, severity: 'high', status: incident.status }] });
  if (path === '/api/me') return ok({ user, devops_profile: { is_manager: true }, teams: [] });
  if (path === '/api/devops/incidents' && query.get('mode') === 'count') return ok({ open: [incident, ...otherIncidents()].filter((item) => !['resolved', 'closed', 'cancelled'].includes(item.status)).length });
  if (path === '/api/devops/incidents' || path === '/api/admin/incidents') {
    return ok({
      incidents: [incident, ...otherIncidents()], teams: [{ id: 3, name: 'Payments', slug: 'payments' }], callers: [{ id: 1, username: 'sample.person' }],
      team_members_by_team: { 3: [{ id: 1, user_id: 1, username: 'sample.person', role: 'lead' }, { id: 2, user_id: 2, username: 'dev.one@example.com', role: 'member' }] },
    });
  }
  if (path === '/api/devops/incidents/4/fields' && method === 'PATCH') {
    const [field, wanted] = Object.entries(body.changes)[0];
    if (state.overtake) {
      Object.assign(incident, state.overtake);
      state.overtake = null;
      return { status: 409, value: { error: 'Someone else changed this while you were editing', incident, conflicts: [{ field, label: field === 'summary' ? 'Summary' : field, current: String(incident[field] ?? '') }] } };
    }
    if (String(incident[field] ?? '') !== wanted.from && !(field === 'severity' && wanted.from === 'p2')) return { status: 409, value: { error: 'Changed', incident, conflicts: [{ field, label: field, current: String(incident[field] ?? '') }] } };
    incident[field] = field.endsWith('_id') ? Number(wanted.to) : wanted.to;
    if (field === 'owner_user_id') incident.owner_username = wanted.to === '2' ? 'dev.one@example.com' : 'sample.person';
    return ok({ incident });
  }
  if (path === '/api/devops/incidents/4/journal' && method === 'POST') {
    state.notes.push({ at: new Date().toISOString(), kind: 'note', title: 'Work note', detail: body.body, actor: 'sample.person' });
    return ok({ entry: { id: state.notes.length, created_at: new Date().toISOString() } });
  }
  if (path === '/api/devops/incidents/4/link-change') {
    Object.assign(incident, { suspected_change_id: 7, suspected_change_number: 'CHG0000007' });
    return ok({ incident });
  }
  if (path === '/api/me/teams') return ok({ teams: [{ id: 3, name: 'Payments', slug: 'payments' }] });
  if (path === '/api/request' && method === 'POST') {
    state.raised.push(body);
    return ok({ id: 41 });
  }
  if (path === '/api/requests/describe') {
    if (/password/i.test(body.text)) return { status: 400, value: { error: 'This looks like it holds a password or key. Remove it and try again. Nothing was sent on or saved.' } };
    if (!/database/i.test(body.text)) return ok({ described: { matched: false, title: '', fields: [], questions: [], existing: [], notice: '' } });
    return ok({ described: {
      matched: true, title: 'Database', notice: 'Matched by fixed rules, without AI. Check every value before you raise the request.',
      fields: [
        { id: 'template', label: 'Template', value: 'database', shown: 'Database', from: 'text', why: 'Your words match this approved template.' },
        { id: 'project', label: 'Project', value: '1', shown: project.name, from: 'policy', why: 'The project you are working in.' },
        { id: 'cloud', label: 'Cloud', value: 'aws', shown: 'AWS', from: 'policy', why: `The only cloud ${project.name} uses.` },
        { id: 'service', label: 'Service', value: 'rds', shown: 'rds', from: 'template', why: 'The usual service for this kind of request on AWS.' },
        { id: 'purpose', label: 'Purpose', value: 'customer invoices', shown: 'customer invoices', from: 'text', why: 'Taken from your words.' },
        { id: 'priority', label: 'Priority', value: 'high', shown: 'High', from: 'text', why: 'You said it is urgent.' },
      ],
      questions: [{ id: 'env', text: 'Which environment is this for?' }, { id: 'engine', text: 'Which database engine do you need, for example PostgreSQL or MySQL?' }],
      existing: [{ title: 'invoices-db', meta: 'rds · dev · eu-west-1 · available', href: '/cloud-resources/9' }],
    } });
  }
  if (path === '/api/workspace/away' && method === 'DELETE') {
    state.away = false;
    return ok({});
  }
  if (path === '/api/devops/incidents/4/actions' && method === 'POST') {
    state.actions.push({ id: 10 + state.actions.length, title: body.title, status: 'open' });
    return ok({});
  }
  if (path === '/api/devops/incidents/4/knowledge') return ok({ article_id: 3, created: true });
  if (path === '/api/devops/knowledge/3') {
    if (method === 'PATCH') Object.assign(state.article, body);
    return ok({ article: state.article });
  }
  if (path === '/api/oncall/handovers/5' || path.startsWith('/api/oncall/handovers/5/')) {
    if (path.endsWith('/draft')) state.handover.notes = body.notes;
    if (path.endsWith('/submit')) Object.assign(state.handover, { state: 'submitted', can_edit: false, can_submit: false });
    return ok({ handover: state.handover });
  }
  if (path === '/api/devops/incidents/4/resolve') {
    Object.assign(incident, { status: 'resolved', status_note: body.note });
    return ok({ incident });
  }
  if (path === '/api/devops/incidents/4/recent-changes') {
    return ok({ changes: [{ id: 7, change_number: 'CHG0000007', title: change.title, status: 'monitoring', author: 'dev.one', environment: 'prod', deployed_at: ago(90), relative_before: '10 min before', ruled_out: state.ruledOut, likely_cause: !state.ruledOut, likely_cause_reason: 'Finished shortly before', linked_as_cause: incident.suspected_change_id === 7 }] });
  }
  if (path === '/api/devops/incidents/4/similar') {
    return ok({ similar: [{ id: 2, incident_number: 'INC0000002', summary: 'Checkout slow after a release', why: 'Same service', recovery_note: 'Rolled back.', minutes_to_resolve: 45, created_at: ago(90000) }], articles: [{ id: 3, article_number: 'KB0000003', title: 'Checkout pool runs out', why: 'Same service and category' }], known_error: null, can_dismiss: true });
  }
  if (path === '/api/devops/incidents/4/context') {
    return ok({
      on_call: ['dev.one'], runbooks: [{ id: 1, title: 'Checkout is slow', service: 'checkout', link_url: 'https://example.com/runbook' }], owners: [{ id: 1, username: 'sample.person' }], review: null, can_review: true, unavailable: [],
      gate_approvals: [{ id: 1, source_environment: 'dev', target_environment: 'prod', summary: 'Checks passed', state: 'active', approved_by: 'dev.one', approved_at: ago(100) }],
      rollbacks: [{ id: 1, rollback_request_id: 40, reason: 'Errors rising', notes: '', created_at: ago(50) }],
    });
  }
  if (path === '/api/devops/incidents/4') {
    return ok({
      incident, can_update: !state.readOnly, review: {}, rollback: null, journal: [], downstream: { services: [{ service: 'orders', team: 'Fulfilment' }] },
      actions: [{ id: 1, title: 'Alert on pool use', owner_username: 'dev.one', due_at: ago(-9000), status: 'implemented', evidence_ref: '' }, ...state.actions],
      timeline: [{ at: ago(80), kind: 'alert', title: 'Alert fired', detail: 'grafana: latency' }, { at: ago(70), kind: 'ack', title: 'Acknowledged', actor: 'sample.person' }, ...state.notes],
    });
  }
  if (path.endsWith('/documents')) return ok({ documents: [] });
  if (path === '/api/public/sso/options') return ok({ providers: [] });
  if (path === '/api/me/notifications') return ok({ notifications: [], total_count: 0, unread_count: 0, counts_by_kind: {} });
  state.unknown.add(`${method} ${path}`);
  return ok({});
}

export async function startPortal() {
  const server = spawn(process.execPath, ['node_modules/next/dist/bin/next', 'start', '-p', String(PORT)], { stdio: ['ignore', 'ignore', 'inherit'] });
  for (let tries = 0; ; tries += 1) {
    if (server.exitCode !== null || tries > 120) {
      server.kill();
      throw new Error('The built portal did not start. Run "npm run build" first.');
    }
    if (await fetch(`${SITE}/api/config`).then((response) => response.ok, () => false)) break;
    await new Promise((resolve) => setTimeout(resolve, 500));
  }
  const browser = await chromium.launch({ channel: 'chrome' });
  return {
    browser,
    stop: async () => {
      await browser.close();
      server.kill();
    },
  };
}

export async function openPortal(browser, { theme = 'light', menu = '', signedIn = true, width = 1440, height = 1000 } = {}) {
  const state = { incident: sampleIncident(), decided: [], alerts: true, turnedDown: null, notes: [], actions: [], raised: [], away: true, handover: sampleHandover(), article: { id: 3, article_number: 'KB0000003', title: 'Checkout pool runs out', body: '## Symptom\nCheckout is slow', incident_id: 4, incident_number: 'INC0000004', published: false, can_edit: true }, ruledOut: false, planHash: 'plan-1', briefs: 0, briefDown: false, overtake: null, asked: [], rated: [], assistant: { enabled: true, hourly_limit: 30, written_briefs: false }, assistantDown: false, unknown: new Set(), errors: [] };
  const context = await browser.newContext({ viewport: { width, height }, reducedMotion: 'reduce', colorScheme: theme });
  await context.addInitScript(
    ({ theme: wanted, menu: chosen, person }) => {
      localStorage.setItem('opstrellis-theme', wanted);
      if (chosen) localStorage.setItem('opstrellis-menu', chosen);
      if (!person) return;
      localStorage.setItem('devops_token', 'sample.session.token');
      localStorage.setItem('devops_user', JSON.stringify(person));
    },
    { theme, menu, person: signedIn ? user : null },
  );
  await context.route('**/*', async (route) => {
    const address = new URL(route.request().url());
    if (address.origin === SITE && address.pathname !== '/api/config') return route.continue();
    if (address.pathname === '/api/config') return route.fulfill({ json: { apiUrl: API } });
    if (!address.pathname.startsWith('/api/')) return route.abort();
    const headers = { 'access-control-allow-origin': '*', 'access-control-allow-headers': 'authorization, content-type, idempotency-key', 'access-control-allow-methods': 'GET, POST, PATCH, PUT, DELETE' };
    if (route.request().method() === 'OPTIONS') return route.fulfill({ status: 204, headers });
    let body = {};
    try {
      body = route.request().postDataJSON() || {};
    } catch {
      // Not JSON.
    }
    const result = answer(state, route.request().method(), address.pathname, body, address.searchParams);
    return route.fulfill({ status: result.status, headers, json: result.value });
  });
  const page = await context.newPage();
  page.on('pageerror', (error) => state.errors.push(error.message));
  return { page, state, close: () => context.close() };
}
