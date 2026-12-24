import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join, relative } from 'node:path';
import { test } from 'node:test';
import { countedOptions, filterWords, isUsed, options, plural, toggleValue, valueWords } from '../../shared-ui/filterFields.ts';
import { incidentMatches, sortIncidents } from '../lib/incidentFilters.ts';

const ROOT = new URL('..', import.meta.url).pathname;
const OLD_FILTERS = /<PageFilters|className="[^"]*(filter-chip|filterbar|svc-filters|iam-filters|delivery-filters|delivery-toolbar|sd-filters|oncall-filters|oncall-toolbar|cost-toolbar|access-filters|template-browser-filter|tickets-filter|portal-toolbar)/;
/** These use an old class for a form, or are the public status page. None of them filters a list in the portal. */
const NOT_LISTS = ['pages/changes/[id].tsx', 'pages/projects/[id].tsx', 'pages/external-status/index.tsx', 'components/RequestReviewPanel.tsx', 'components/OnCallScheduleForm.tsx', 'pages/k8s/pods/[pod]/terminal.tsx'];

function sources(folder) {
  return readdirSync(join(ROOT, folder), { recursive: true }).filter((name) => name.endsWith('.tsx')).map((name) => join(ROOT, folder, name));
}

test('no page shows only the old filters', () => {
  const wrong = [...sources('pages'), ...sources('components')].filter((file) => {
    const text = readFileSync(file, 'utf8');
    return OLD_FILTERS.test(text) && !/<\w*FilterBar\b/.test(text);
  }).map((file) => relative(ROOT, file)).filter((name) => !NOT_LISTS.includes(name));
  assert.deepEqual(wrong, [], 'use FilterBar: see docs/UI_PARTS.md');
});

const field = (more) => ({ key: 'state', label: 'State', value: '', onChange: () => undefined, options: [{ value: 'new', label: 'New' }, { value: 'on_hold', label: 'On hold' }, { value: 'closed', label: 'Closed' }], ...more });

test('a filter says what it does in the words of its choices', () => {
  assert.equal(isUsed(field()), false);
  assert.equal(isUsed(field({ value: 'all', none: 'all' })), false);
  assert.equal(isUsed(field({ value: '30d', always: true })), true);
  assert.equal(filterWords(field({ value: 'on_hold' })), 'State is On hold');
  assert.equal(filterWords(field({ kind: 'yes', label: 'Owned by me', value: '1' })), 'Owned by me');
  assert.equal(valueWords(field({ multiple: true, value: 'new,on_hold,closed' })), 'New, On hold and 1 more');
  assert.equal(valueWords(field({ value: 'gone' })), 'gone', 'a value from an old link is still shown');
  assert.equal(toggleValue('new,on_hold', 'new'), 'on_hold');
  assert.equal(toggleValue('', 'new'), 'new');
  assert.deepEqual(countedOptions([{ s: 'a' }, { s: 'a' }], (row) => row.s, [{ value: 'a', label: 'A' }, { value: 'b', label: 'B' }]).map((one) => one.count), [2, 0]);
  assert.deepEqual(options(['b', '', null, 'b']).map((one) => one.value), ['b']);
  assert.equal(plural(1, 'person', 'people'), '1 person');
});

const incident = (id, more) => ({ id, request_id: 0, severity: 'high', status: 'open', summary: 'Checkout is slow', request_env: 'prod', team_name: 'Payments', owner_username: '', ...more });
const LIST = [
  incident(1, { incident_number: 'INC0000001' }),
  incident(2, { severity: 'critical', status: 'investigating', owner_username: 'Sam', request_id: 41 }),
  incident(3, { severity: 'low', status: 'closed', request_env: 'dev', team_name: 'Orders', summary: 'Late emails' }),
];
const NONE = { requestId: null, severity: '', status: '', environment: '', team: '', mine: false, unassigned: false, words: '' };
const shown = (filters) => LIST.filter((one) => incidentMatches(one, { ...NONE, ...filters }, new Set(['Payments']), 'sam')).map((one) => one.id);

test('old incident links and saved views open the same list', () => {
  assert.deepEqual(shown({}), [1, 2, 3]);
  assert.deepEqual(shown({ severity: 'p2' }), [1]);
  assert.deepEqual(shown({ status: 'in_progress' }), [2]);
  assert.deepEqual(shown({ environment: 'prod' }), [1, 2]);
  assert.deepEqual(shown({ team: 'mine' }), [1, 2]);
  assert.deepEqual(shown({ team: 'orders' }), [3]);
  assert.deepEqual(shown({ mine: true }), [2]);
  assert.deepEqual(shown({ unassigned: true }), [1, 3]);
  assert.deepEqual(shown({ requestId: 41 }), [2]);
});

test('incidents can also be found by several values, and by words', () => {
  assert.deepEqual(shown({ severity: 'p1,p2' }), [1, 2]);
  assert.deepEqual(shown({ status: 'new,closed' }), [1, 3]);
  assert.deepEqual(shown({ words: 'INC0000002' }), [2]);
  assert.deepEqual(shown({ words: 'late EMAILS' }), [3]);
  assert.deepEqual(shown({ words: 'nothing like this' }), []);
  assert.deepEqual(sortIncidents(LIST, 'priority').map((one) => one.id), [2, 1, 3]);
});
