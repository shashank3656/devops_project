import assert from 'node:assert/strict';
import { test } from 'node:test';
import { logText, restartClosed, restartState } from '../lib/repair.ts';

const cluster = { connection_id: 1, project_id: 1, project: 'Shop', cluster: 'main', environment: 'prod', on: true, key_ready: true, moved: false, most_per_hour: 2 };
const all = { on: true, may_ask: [1] };

test('a restart is only offered when everything is in place', () => {
  assert.equal(restartClosed(all, cluster), '');
  assert.match(restartClosed({ ...all, on: false }, cluster), /turned off/);
  assert.match(restartClosed(all, undefined), /not allowed/);
  assert.match(restartClosed(all, { ...cluster, on: false }), /not allowed/);
  assert.match(restartClosed(all, { ...cluster, moved: true }), /address/);
  assert.match(restartClosed(all, { ...cluster, key_ready: false }), /key/);
  assert.match(restartClosed({ ...all, may_ask: [] }, cluster), /write access/);
  assert.equal(restartState('lost').text, 'Unknown');
});

test('the start of the problem is marked once between the lines', () => {
  const line = (at, text, level = '') => ({ at: `2026-01-02T${at}Z`, text, level });
  const lines = [line('10:00:00', 'one'), line('10:05:00', 'two', 'error'), line('10:06:00', 'three')];
  assert.equal(logText(lines, '2026-01-02T10:04:00Z', false), '10:00:00  one\n──── It started here ────\n10:05:00  two\n10:06:00  three');
  assert.equal(logText(lines, '2026-01-02T10:04:00Z', true), '──── It started here ────\n10:05:00  two');
  assert.equal(logText([lines[0]], '2026-01-02T10:04:00Z', true), '');
});
