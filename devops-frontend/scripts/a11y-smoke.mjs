#!/usr/bin/env node
/**
 * Lightweight axe smoke for SHA-33. Renders key UI patterns in jsdom and fails on
 * serious/critical violations. Does not require a running Next server.
 */
import { createRequire } from 'node:module';
import { JSDOM } from 'jsdom';

const require = createRequire(import.meta.url);
const axeCore = require('axe-core');
const axeSource = axeCore.source;

const fixtures = [
  {
    name: 'overview-action-row',
    html: `
      <main>
        <h1>Overview</h1>
        <button type="button" aria-label="Create new">+ New</button>
        <a href="/incidents/1">Open INC</a>
        <button type="button">Ack</button>
        <span class="ig-status-badge ig-status-badge--danger"><span aria-hidden="true">!!</span><span>SEV1</span></span>
      </main>
    `,
  },
  {
    name: 'record-header',
    html: `
      <header class="ig-record-header">
        <h1>CHG0000001</h1>
        <button type="button">Approve</button>
        <button type="button">Rollback</button>
        <label>Status note <input aria-invalid="true" aria-describedby="err1" /><span id="err1">Required</span></label>
      </header>
    `,
  },
  {
    name: 'shortcut-and-scope',
    html: `
      <div>
        <button type="button" aria-label="Open more navigation" aria-expanded="false">More</button>
        <button type="button" title="Clear project scope">Project: Demo ×</button>
        <a href="/getting-started">Setup 2/5</a>
      </div>
    `,
  },
];

let failed = false;

for (const fixture of fixtures) {
  const dom = new JSDOM(
    `<!doctype html><html lang="en"><head><title>${fixture.name}</title></head><body>${fixture.html}</body></html>`,
    {
      runScripts: 'dangerously',
      pretendToBeVisual: true,
      url: 'http://localhost:3002/dashboard',
    },
  );
  const { window } = dom;
  // Stub canvas so axe color-contrast rule can short-circuit without the canvas package.
  window.HTMLCanvasElement.prototype.getContext = () => ({
    fillRect: () => undefined,
    clearRect: () => undefined,
    getImageData: () => ({ data: new Uint8ClampedArray(4) }),
    putImageData: () => undefined,
    createImageData: () => [],
    setTransform: () => undefined,
    drawImage: () => undefined,
    save: () => undefined,
    fillText: () => undefined,
    restore: () => undefined,
    beginPath: () => undefined,
    moveTo: () => undefined,
    lineTo: () => undefined,
    closePath: () => undefined,
    stroke: () => undefined,
    translate: () => undefined,
    scale: () => undefined,
    rotate: () => undefined,
    arc: () => undefined,
    fill: () => undefined,
    measureText: () => ({ width: 0 }),
    transform: () => undefined,
    rect: () => undefined,
    clip: () => undefined,
  });
  window.eval(axeSource);

  const results = await new Promise((resolve, reject) => {
    window.axe.run(
      window.document,
      {
        resultTypes: ['violations'],
        runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa'] },
        rules: {
          // jsdom cannot compute real contrast; skip in unit smoke.
          'color-contrast': { enabled: false },
        },
      },
      (err, res) => (err ? reject(err) : resolve(res)),
    );
  });

  const blocking = results.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical');
  if (blocking.length) {
    failed = true;
    console.error(`\n[a11y] ${fixture.name}: ${blocking.length} serious/critical`);
    for (const v of blocking) {
      console.error(`  - ${v.id}: ${v.help} (${v.nodes.length} nodes)`);
    }
  } else {
    console.log(`[a11y] ${fixture.name}: ok`);
  }
}

if (failed) {
  process.exit(1);
}
console.log('[a11y] smoke passed');
