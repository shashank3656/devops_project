import assert from 'node:assert/strict';
import test from 'node:test';
import { initials, runPlaces } from '../lib/onCallRuns.ts';

const bars = (keys) => runPlaces(keys).filter(({ starts }) => starts).map(({ length }) => length);

test('days in a row with the same people become one bar', () => {
  assert.deepEqual(bars(['a', 'a', 'b', 'a', 'a', 'a', 'a']), [2, 1, 4]);
  assert.deepEqual(runPlaces(['a', 'a', 'b']), [{ starts: true, ends: false, length: 2 }, { starts: false, ends: true, length: 2 }, { starts: true, ends: true, length: 1 }]);
  assert.deepEqual(runPlaces([]), []);
});

test('days with nothing planned are not joined', () => {
  assert.deepEqual(bars(['', '', 'a']), [1, 1, 1]);
});

test('a person has two letters, and a missing name does not get invented ones', () => {
  assert.equal(initials('dev.one'), 'DO');
  assert.equal(initials('Gowtham'), 'GO');
  assert.equal(initials(''), '?');
});
