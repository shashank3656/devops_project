import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { test } from 'node:test';
import { checkTwoCopies, refusal } from '../scripts/two-copies.mjs';

/** One address with several copies behind it, which take turns. "shared" says if they share who is signed in. */
async function site({ copies = 2, shared = true, named = true }) {
  const lists = Array.from({ length: copies }, () => new Set());
  const known = (i) => lists[shared ? 0 : i];
  let turn = 0;
  const server = createServer((req, res) => {
    const i = turn++ % copies;
    const token = (req.headers.authorization || '').slice(7);
    const answer = (status, body = {}) => res.writeHead(status, named ? { 'X-Server-Copy': `copy${i}` } : {}).end(JSON.stringify(body));
    if (req.url === '/health') answer(200);
    else if (req.url === '/api/auth/login') answer(200, { token: (known(i).add('t1'), 't1') });
    else if (req.url === '/api/auth/logout') answer(known(i).delete(token) || !shared ? 200 : 401);
    else answer(known(i).has(token) ? 200 : 401);
  });
  await new Promise((done) => server.listen(0, '127.0.0.1', done));
  return { address: `http://127.0.0.1:${server.address().port}`, close: () => server.close() };
}

const run = async (options) => {
  const { address, close } = await site(options);
  try {
    return await checkTwoCopies({ address, user: 'tester', password: 'only-here', tries: 8, say: () => {} });
  } finally {
    close();
  }
};

test('two copies that share the sign-in pass', async () => assert.deepEqual((await run({})).sort(), ['copy0', 'copy1']));
test('copies that do not share the sign-in fail', async () => assert.rejects(run({ shared: false }), /known by both: copy copy\d answered 401/));
test('one copy is not two', async () => assert.rejects(run({ copies: 1 }), /Only 1 copy answered/));
test('an older server is named as the problem', async () => assert.rejects(run({ named: false }), /does not say which copy/));

test('only a test site may be checked', () => {
  for (const address of ['https://api-staging.example.com', 'https://test.example.com', 'http://localhost:8080']) assert.equal(refusal(address), '', address);
  for (const address of ['', 'https://backend-api-production-ed.up.railway.app', 'https://api.example.com', 'http://staging.example.com', 'https://latest.example.com']) assert.notEqual(refusal(address), '', address);
});
