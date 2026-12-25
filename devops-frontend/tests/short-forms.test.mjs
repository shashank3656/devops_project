import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

const read = (name) => readFileSync(new URL(`../pages/${name}.tsx`, import.meta.url), 'utf8');
const FORMS = ['changes/new', 'incidents/new', 'requests/new', 'services/new', 'k8s/onboard/new'];

test('a form keeps rare fields under More details, and nothing it cannot be sent without', () => {
  for (const form of FORMS) {
    const folded = [...read(form).matchAll(/<MoreDetails[\s\S]*?<\/MoreDetails>/g)].map(([part]) => part);
    assert.ok(folded.length, `${form} has no More details`);
    for (const part of folded) {
      assert.match(part, /filled=/, `${form}: More details must open when something in it is filled in`);
      assert.doesNotMatch(part, /form-req|\srequired[\s=/>]/, `${form}: a required field is hidden in More details`);
    }
  }
});

test('the short forms use the shared More details', () => {
  for (const form of [...FORMS, 'cloud-accounts/new']) assert.doesNotMatch(read(form), /<details/, form);
});
