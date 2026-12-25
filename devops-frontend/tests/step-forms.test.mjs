import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

test('forms with several steps use the shared step bar and footer', () => {
  for (const form of ['projects/new', 'connectivity/new', 'k8s-failures/connect', 'cleanup/runs/new']) {
    const page = readFileSync(new URL(`../pages/${form}.tsx`, import.meta.url), 'utf8');
    assert.match(page, /<Stepper /, `${form} draws its own step bar`);
    assert.match(page, /<StepFooter /, `${form} draws its own footer`);
    assert.doesNotMatch(page, /Step \{/, `${form} counts its own steps`);
  }
});
