import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';

const ROOT = new URL('..', import.meta.url).pathname;
const PLAIN = /<(p|div) className="(?:[^"]* )?(?:empty-state|portal-empty|delivery-empty|cnet-empty|kfr-empty|sre-empty|sd-empty|work-empty|crcl-empty|ig-table-empty|ops-caught)(?: [^"]*)?"[^>]*>((?:(?!<\1\b)[\s\S])*?)<\/\1>/g;
const HAS_ACTION = /<(button|Link|ScopedLink|a)\b/;
/** Short lines inside one record or beside the control that fills them. The number is how many each file may have. */
const SHORT_LINES = {
  'components/IncidentRecentChanges.tsx': 1, 'components/IncidentSimilar.tsx': 1, 'components/MyWorkPanel.tsx': 1,
  'components/ServiceActivityTimeline.tsx': 1, 'components/ServiceEnvironmentMatrix.tsx': 1, 'components/SreServiceWorkspace.tsx': 2,
  'pages/approval-notification-analytics.tsx': 1, 'pages/certificates.tsx': 1, 'pages/cost/budgets.tsx': 1, 'pages/cost/configuration.tsx': 2,
  'pages/gitops-projects.tsx': 1, 'pages/k8s-failures/[id].tsx': 2, 'pages/k8s/ingresses/[ingress].tsx': 6, 'pages/k8s/namespaces/[name].tsx': 3,
  'pages/k8s/pods/[pod].tsx': 4, 'pages/k8s/pods/[pod]/terminal.tsx': 3, 'pages/k8s/services.tsx': 5, 'pages/k8s/services/[name].tsx': 6,
  'pages/k8s/workloads/[workload]/rollout.tsx': 3, 'pages/my-teams.tsx': 1, 'pages/operations/freezes.tsx': 1, 'pages/portal-access/teams/[id].tsx': 1,
  'pages/portal-access/teams/new.tsx': 1, 'pages/projects/[id].tsx': 6, 'pages/requests/[id].tsx': 2, 'pages/team.tsx': 1, 'pages/workload.tsx': 1,
};

const files = ['pages', 'components'].flatMap((folder) => readdirSync(join(ROOT, folder), { recursive: true }).filter((name) => name.endsWith('.tsx')).map((name) => `${folder}/${name}`));
const messages = files.flatMap((file) => [...readFileSync(join(ROOT, file), 'utf8').matchAll(PLAIN)]
  .filter((found) => !HAS_ACTION.test(found[2]))
  .map((found) => ({ file, words: found[2].replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim() })));

test('a list that is empty because of a filter offers to clear it', () => {
  const wrong = messages.filter((one) => /\bmatch(es)? (this|these|the|your)\b/.test(one.words));
  assert.deepEqual(wrong, [], 'use NothingFound: see docs/UI_PARTS.md');
});

test('an empty list says what to do first', () => {
  const seen = {};
  for (const one of messages) if (/^(No|Nothing|None)\b/.test(one.words)) (seen[one.file] ||= []).push(one.words);
  const wrong = Object.entries(seen).filter(([file, words]) => words.length > (SHORT_LINES[file] || 0));
  assert.deepEqual(wrong, [], 'use EmptyState with an action or a blockedHint: see docs/UI_PARTS.md');
});
