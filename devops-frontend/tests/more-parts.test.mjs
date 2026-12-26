import assert from 'node:assert/strict';
import { test } from 'node:test';
import { buildTemplates } from '../lib/buildTemplates.ts';

test('a ready build file only tests, and asks for no rights or keys', () => {
  for (const provider of ['github', 'gitlab']) {
    const all = buildTemplates(provider);
    assert.equal(all.length, 3);
    for (const one of all) {
      assert.doesNotMatch(one.text, /secrets\.|write|deploy|publish|undefined|\t/i, `${provider} ${one.id}`);
      assert.match(one.text, /timeout/);
    }
    assert.ok(all.every((one) => one.file === (provider === 'gitlab' ? '.gitlab-ci.yml' : '.github/workflows/tests.yml')));
  }
  assert.match(buildTemplates('github')[0].text, /permissions:\n {2}contents: read/);
  assert.match(buildTemplates('github')[0].text, /\n {6}- run: npm ci\n {6}- run: npm run lint/);
});
