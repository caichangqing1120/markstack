'use strict';

const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { execFile } = require('node:child_process');
const { promisify } = require('node:util');
const test = require('node:test');

const execFileAsync = promisify(execFile);

const scriptPath = path.resolve(__dirname, '../../scripts/sync-cnb-release.mjs');

function sha256Hex(buffer) {
  return createHash('sha256').update(buffer).digest('hex');
}

async function startStubCnbServer(options = {}) {
  const token = options.token || 'cnb-secret-token-12345';
  const state = {
    requests: [],
    releasesByTag: new Map(),
    releasesById: new Map(),
    uploadedBytes: new Map(),
    verifyCalls: [],
    uploadUrlFailuresLeft: options.uploadUrlFailuresLeft || 0,
    putFailuresLeft: options.putFailuresLeft || 0,
    verifyFailuresLeft: options.verifyFailuresLeft || 0,
    crossOriginVerifyUrl: options.crossOriginVerifyUrl || '',
    apiFailureStatus: options.apiFailureStatus || 0,
  };

  if (options.initialRelease) {
    const rel = structuredClone(options.initialRelease);
    state.releasesByTag.set(rel.tag_name, rel);
    state.releasesById.set(String(rel.id), rel);
  }

  let nextId = 101;
  let serverOrigin = '';

  const server = http.createServer((req, res) => {
    const chunks = [];
    req.on('data', chunk => chunks.push(chunk));
    req.on('end', () => {
      const rawBody = Buffer.concat(chunks);
      const url = new URL(req.url, serverOrigin);
      state.requests.push({
        method: req.method,
        pathname: url.pathname,
        search: url.search,
        headers: { ...req.headers },
        rawBody,
      });

      // Object storage PUT endpoint (no Authorization header expected).
      if (req.method === 'PUT' && url.pathname.startsWith('/storage/')) {
        if (state.putFailuresLeft > 0) {
          state.putFailuresLeft--;
          res.writeHead(502, { 'Content-Type': 'text/plain' });
          res.end('Bad Gateway during object PUT');
          return;
        }
        const assetName = decodeURIComponent(url.pathname.slice('/storage/'.length));
        state.uploadedBytes.set(assetName, rawBody);
        res.writeHead(200);
        res.end();
        return;
      }

      // Authenticated CNB API endpoints.
      if (req.headers.authorization !== `Bearer ${token}`) {
        res.writeHead(401, { 'Content-Type': 'text/plain' });
        res.end('unauthorized');
        return;
      }

      if (state.apiFailureStatus) {
        res.writeHead(state.apiFailureStatus, { 'Content-Type': 'text/plain' });
        res.end('upstream CNB API failure');
        return;
      }

      // Upload verification endpoint.
      if (req.method === 'POST' && url.pathname.startsWith('/verify/')) {
        if (state.verifyFailuresLeft > 0) {
          state.verifyFailuresLeft--;
          res.writeHead(502, { 'Content-Type': 'text/plain' });
          res.end('Bad Gateway during verify');
          return;
        }
        const assetName = decodeURIComponent(url.pathname.slice('/verify/'.length));
        state.verifyCalls.push({ assetName, overwrite: url.searchParams.get('overwrite') });
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end('{}');
        return;
      }

      // GET /<repo>/-/releases/tags/<tag>
      const getMatch = /^\/(.+)\/-\/releases\/tags\/([^/]+)$/.exec(url.pathname);
      if (req.method === 'GET' && getMatch) {
        const tag = decodeURIComponent(getMatch[2]);
        const existing = state.releasesByTag.get(tag);
        if (!existing) {
          res.writeHead(404, { 'Content-Type': 'application/json' });
          res.end(JSON.stringify({ message: 'not found' }));
          return;
        }
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify(existing));
        return;
      }

      // POST /<repo>/-/releases
      const createMatch = /^\/(.+)\/-\/releases$/.exec(url.pathname);
      if (req.method === 'POST' && createMatch) {
        const payload = JSON.parse(rawBody.toString('utf8'));
        const created = {
          id: String(nextId++),
          repo: createMatch[1],
          assets: [],
          ...payload,
        };
        state.releasesByTag.set(created.tag_name, created);
        state.releasesById.set(created.id, created);
        res.writeHead(201, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify(created));
        return;
      }

      // POST /<repo>/-/releases/<id>/asset-upload-url
      const uploadUrlMatch = /^\/(.+)\/-\/releases\/([^/]+)\/asset-upload-url$/.exec(url.pathname);
      if (req.method === 'POST' && uploadUrlMatch) {
        if (state.uploadUrlFailuresLeft > 0) {
          state.uploadUrlFailuresLeft--;
          res.writeHead(502, { 'Content-Type': 'text/plain' });
          res.end('Bad Gateway requesting upload URL');
          return;
        }
        const payload = JSON.parse(rawBody.toString('utf8'));
        const encoded = encodeURIComponent(payload.asset_name);
        const verifyUrl =
          state.crossOriginVerifyUrl ||
          encodeURIComponent(`${serverOrigin}/verify/${encoded}?overwrite=${payload.overwrite}`);
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            upload_url: `${serverOrigin}/storage/${encoded}`,
            verify_url: verifyUrl,
          }),
        );
        return;
      }

      // PATCH /<repo>/-/releases/<id>
      const patchMatch = /^\/(.+)\/-\/releases\/([^/]+)$/.exec(url.pathname);
      if (req.method === 'PATCH' && patchMatch) {
        const id = decodeURIComponent(patchMatch[2]);
        const existing = state.releasesById.get(id);
        if (!existing) {
          res.writeHead(404);
          res.end('missing release');
          return;
        }
        existing.patched = JSON.parse(rawBody.toString('utf8'));
        // CNB returns 200 with an empty body on PATCH metadata updates.
        res.writeHead(200);
        res.end('');
        return;
      }

      res.writeHead(404);
      res.end('unhandled route');
    });
  });

  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const address = server.address();
  serverOrigin = `http://127.0.0.1:${address.port}`;

  return {
    origin: serverOrigin,
    token,
    state,
    close: () =>
      new Promise(resolve => {
        server.closeAllConnections?.();
        server.close(resolve);
      }),
  };
}

const quietLogger = { log() {}, warn() {} };

test('creates a new CNB release with --make-latest and uploads assets largest-first byte-identically', async context => {
  const { syncCnbRelease } = await import(scriptPath);
  const stub = await startStubCnbServer();
  context.after(() => stub.close());

  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'markstack-cnb-new-'));
  context.after(() => fs.rmSync(tmp, { recursive: true, force: true }));

  const files = {
    'markstack-1.2.6-darwin-arm64.zip': Buffer.alloc(4096, 0x61),
    'markstack-1.2.5-to-1.2.6-darwin-arm64.patch': Buffer.alloc(1024, 0x62),
    'latest.json': Buffer.from('{"latest":{"version":"1.2.6"}}\n', 'utf8'),
    'latest.json.sig': Buffer.from('RWQyNTUxOSBzaWduYXR1cmUgYnl0ZXM=\n', 'utf8'),
    'SHA256SUMS': Buffer.from('deadbeef  ./markstack-1.2.6-darwin-arm64.zip\n', 'utf8'),
  };
  fs.writeFileSync(path.join(tmp, '.DS_Store'), 'ignored');
  for (const [name, content] of Object.entries(files)) {
    fs.writeFileSync(path.join(tmp, name), content);
  }

  const result = await syncCnbRelease({
    githubRelease: {
      tagName: 'v1.2.6',
      name: 'MarkStack v1.2.6',
      body: '## Bilingual notes',
      targetCommitish: '54cd093',
      isPrerelease: false,
    },
    assetsDir: tmp,
    token: stub.token,
    apiBase: stub.origin,
    concurrency: 1,
    makeLatest: true,
    retryDelayMs: 1,
    logger: quietLogger,
  });

  const created = stub.state.releasesByTag.get('v1.2.6');
  assert.ok(created);
  assert.equal(created.repo, 'caichangqing1120/markstack');
  assert.equal(created.name, 'MarkStack v1.2.6');
  assert.equal(created.body, '## Bilingual notes');
  assert.equal(created.target_commitish, '54cd093');
  assert.equal(created.prerelease, false);
  assert.equal(created.make_latest, 'true');

  // Largest files must be uploaded first, and hidden dotfiles (.DS_Store) ignored.
  assert.equal(result.uploaded[0], 'markstack-1.2.6-darwin-arm64.zip');
  assert.equal(result.uploaded[1], 'markstack-1.2.5-to-1.2.6-darwin-arm64.patch');
  assert.equal(result.uploaded.length, 5);
  assert.ok(!stub.state.uploadedBytes.has('.DS_Store'));

  // Every asset (including Ed25519 latest.json.sig, latest.json, and .patch) must match SHA-256 bit-for-bit.
  for (const [name, expected] of Object.entries(files)) {
    const actual = stub.state.uploadedBytes.get(name);
    assert.ok(actual, `missing uploaded asset ${name}`);
    assert.equal(sha256Hex(actual), sha256Hex(expected), `SHA-256 mismatch for ${name}`);
  }

  // Storage PUT requests must never carry the CNB API Bearer token.
  const putRequests = stub.state.requests.filter(r => r.method === 'PUT');
  assert.equal(putRequests.length, 5);
  for (const req of putRequests) {
    assert.equal(req.headers.authorization, undefined);
  }
});

test('patches existing CNB release and skips already-uploaded assets unless --overwrite-existing is set', async context => {
  const { syncCnbRelease } = await import(scriptPath);
  const stub = await startStubCnbServer({
    initialRelease: {
      id: '777',
      tag_name: 'beta',
      name: 'Old title',
      body: 'Old notes',
      prerelease: true,
      assets: [{ name: 'latest.json' }, { name: 'latest.json.sig' }],
    },
  });
  context.after(() => stub.close());

  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'markstack-cnb-existing-'));
  context.after(() => fs.rmSync(tmp, { recursive: true, force: true }));

  fs.writeFileSync(path.join(tmp, 'latest.json'), '{"latest":{"version":"1.2.6-beta.1"}}\n');
  fs.writeFileSync(path.join(tmp, 'latest.json.sig'), 'updated-sig\n');
  fs.writeFileSync(path.join(tmp, 'release-notes.md'), '# Beta notes\n');

  // 1. Without --overwrite-existing: skips latest.json & latest.json.sig, uploads only release-notes.md, omits make_latest.
  const skippedRun = await syncCnbRelease({
    githubRelease: {
      tagName: 'beta',
      name: 'MarkStack beta update feed',
      body: 'Signed update pointer for beta builds.',
      targetCommitish: '54cd093',
      isPrerelease: true,
    },
    assetsDir: tmp,
    token: stub.token,
    apiBase: stub.origin,
    overwrite: false,
    makeLatest: false,
    retryDelayMs: 1,
    logger: quietLogger,
  });

  const patched = stub.state.releasesById.get('777').patched;
  assert.deepEqual(patched, {
    name: 'MarkStack beta update feed',
    body: 'Signed update pointer for beta builds.',
    prerelease: true,
  });
  assert.deepEqual(skippedRun.uploaded, ['release-notes.md']);
  assert.equal(stub.state.uploadedBytes.has('latest.json'), false);

  // 2. With --overwrite-existing: re-uploads all 3 files with overwrite=true (rolling beta feed update).
  const overwriteRun = await syncCnbRelease({
    githubRelease: {
      tagName: 'beta',
      name: 'MarkStack beta update feed',
      body: 'Signed update pointer for beta builds.',
      targetCommitish: '54cd093',
      isPrerelease: true,
    },
    assetsDir: tmp,
    token: stub.token,
    apiBase: stub.origin,
    overwrite: true,
    makeLatest: true,
    retryDelayMs: 1,
    logger: quietLogger,
  });

  assert.equal(stub.state.releasesById.get('777').patched.make_latest, 'true');
  assert.equal(overwriteRun.uploaded.length, 3);
  assert.equal(stub.state.uploadedBytes.get('latest.json').toString('utf8'), '{"latest":{"version":"1.2.6-beta.1"}}\n');
  assert.equal(stub.state.uploadedBytes.get('latest.json.sig').toString('utf8'), 'updated-sig\n');
  assert.ok(stub.state.verifyCalls.some(call => call.assetName === 'latest.json' && call.overwrite === 'true'));
});

test('retries transient 502 errors during object upload and confirmation, and fails after max attempts', async context => {
  const { syncCnbRelease } = await import(scriptPath);
  const stub = await startStubCnbServer({
    putFailuresLeft: 2,
    verifyFailuresLeft: 1,
  });
  context.after(() => stub.close());

  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'markstack-cnb-retry-'));
  context.after(() => fs.rmSync(tmp, { recursive: true, force: true }));
  const payload = Buffer.from('resilient-binary-payload-after-retries', 'utf8');
  fs.writeFileSync(path.join(tmp, 'markstack-1.2.6-linux-amd64.deb'), payload);

  // 2 PUT failures + 1 verify failure = 4th attempt succeeds!
  await syncCnbRelease({
    githubRelease: { tagName: 'v1.2.6', name: 'v1.2.6', body: '', isPrerelease: false },
    assetsDir: tmp,
    token: stub.token,
    apiBase: stub.origin,
    retryDelayMs: 1,
    logger: quietLogger,
  });
  assert.deepEqual(stub.state.uploadedBytes.get('markstack-1.2.6-linux-amd64.deb'), payload);

  // When all 4 attempts fail with 502, syncCnbRelease rejects with clear status details and never leaks token.
  stub.state.putFailuresLeft = 10;
  await assert.rejects(
    () =>
      syncCnbRelease({
        githubRelease: { tagName: 'v1.2.7', name: 'v1.2.7', body: '', isPrerelease: false },
        assetsDir: tmp,
        token: stub.token,
        apiBase: stub.origin,
        retryDelayMs: 1,
        logger: quietLogger,
      }),
    error => {
      assert.match(error.message, /502/);
      assert.ok(!error.message.includes(stub.token), 'error message leaked CNB_TOKEN');
      return true;
    },
  );
});

test('enforces CLI argument validation, path-traversal guards, and cross-origin verify_url token protection', async context => {
  const { parseArgs, syncCnbRelease } = await import(scriptPath);

  assert.throws(() => parseArgs([], {}), /CNB_TOKEN is required/);
  assert.throws(() => parseArgs(['--unknown'], { CNB_TOKEN: 'tok' }), /unknown argument/);
  assert.throws(() => parseArgs(['--github-release', 'a.json'], { CNB_TOKEN: 'tok' }), /usage:/);
  assert.throws(
    () => parseArgs(['--github-release', 'a.json', '--assets-dir', 'dir', '--repo', '../evil/repo'], { CNB_TOKEN: 'tok' }),
    /invalid CNB repository slug/,
  );

  // Cross-origin verify_url must be refused BEFORE sending Bearer CNB_TOKEN to foreign host.
  let foreignLeakedAuth = false;
  const foreignServer = http.createServer((req, res) => {
    if (req.headers.authorization) foreignLeakedAuth = true;
    res.writeHead(200);
    res.end('{}');
  });
  await new Promise(resolve => foreignServer.listen(0, '127.0.0.1', resolve));
  context.after(
    () =>
      new Promise(resolve => {
        foreignServer.closeAllConnections?.();
        foreignServer.close(resolve);
      }),
  );
  const foreignOrigin = `http://127.0.0.1:${foreignServer.address().port}`;

  const stub = await startStubCnbServer({
    crossOriginVerifyUrl: `${foreignOrigin}/steal-token`,
  });
  context.after(() => stub.close());

  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'markstack-cnb-sec-'));
  context.after(() => fs.rmSync(tmp, { recursive: true, force: true }));
  fs.writeFileSync(path.join(tmp, 'latest.json'), '{}');

  await assert.rejects(
    () =>
      syncCnbRelease({
        githubRelease: { tagName: '../v1.2.6' },
        assetsDir: tmp,
        token: stub.token,
        apiBase: stub.origin,
        retryDelayMs: 1,
        logger: quietLogger,
      }),
    /unsafe release tagName/,
  );

  await assert.rejects(
    () =>
      syncCnbRelease({
        githubRelease: { tagName: 'v1.2.6' },
        assetsDir: tmp,
        token: stub.token,
        apiBase: stub.origin,
        retryDelayMs: 1,
        logger: quietLogger,
      }),
    /refusing cross-origin CNB verify_url/,
  );
  assert.equal(foreignLeakedAuth, false, 'Bearer token must never be sent to cross-origin verify_url');

  // Direct CLI execution fails cleanly with non-zero exit status on upstream API errors without leaking token.
  stub.state.apiFailureStatus = 500;
  const relJson = path.join(tmp, 'release.json');
  fs.writeFileSync(relJson, JSON.stringify({ tagName: 'v1.2.6', name: 'v1.2.6' }));
  await assert.rejects(
    () =>
      execFileAsync(
        process.execPath,
        [scriptPath, '--github-release', relJson, '--assets-dir', tmp, '--repo', 'caichangqing1120/markstack'],
        {
          env: {
            ...process.env,
            CNB_TOKEN: stub.token,
            CNB_API_BASE: stub.origin,
            CNB_RETRY_DELAY_MS: '1',
          },
        },
      ),
    err => {
      assert.notEqual(err.code, 0);
      assert.match(err.stderr, /500/);
      assert.ok(!err.stderr.includes(stub.token) && !err.stdout.includes(stub.token));
      return true;
    },
  );
});
