// Run with WILLOW_RPC_MODULE pointing at the installed official package and
// WILLOW_CAPTURE_DIR set to a new external directory. No paid key is used.
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const { createVerifier, VERSION } = require(process.env.WILLOW_RPC_MODULE || '@willow-network/rpc');
const dir = process.env.WILLOW_CAPTURE_DIR;
if (!dir) throw Error('WILLOW_CAPTURE_DIR is required');
fs.mkdirSync(dir, { recursive: false });
const endpoint = 'https://api.willow.tech/v1/rpc/42161/public';
const hash = '0xe7d3f489f5abe1f24834545ce0e6a01d6b0a2304a2c1c8da8920f92ec3b2a0af';
const parent = '0x86c78c1dca5ebfa9bc5a809192363e9b4b7c179e27371e8e259ff1804923a9af';
const nativeFetch = globalThis.fetch;
const cache = new Map();
const replayDir = process.env.WILLOW_REPLAY_DIR;
let calls = 0, bytes = 0;
const sha = b => crypto.createHash('sha256').update(b).digest('hex');
if (replayDir) {
  const manifest = JSON.parse(fs.readFileSync(path.join(__dirname, 'WILLOW_BLOCKREQ_MANIFEST.json')));
  if (VERSION !== manifest.official_verifier.version) throw Error('Verifier version mismatch');
  for (const [name, entry] of Object.entries(manifest.files)) {
    const data = fs.readFileSync(path.join(replayDir, name));
    if (data.length !== entry.bytes || sha(data) !== entry.sha256)
      throw Error('Capture checksum mismatch: ' + name);
  }
}
function log(row) {
  fs.appendFileSync(path.join(dir, 'events.jsonl'), JSON.stringify(row) + '\n');
}
async function capture(input, init) {
  const req = new Request(input, init);
  const url = new URL(req.url);
  if (url.protocol !== 'https:' || url.username || url.password ||
      (url.hostname.endsWith('willow.tech') && url.pathname.includes('/rpc/') &&
       !/\/v1\/rpc\/(1|42161)\/public$/.test(url.pathname)))
    throw Error('Only public, keyless HTTPS requests are permitted');
  const body = req.method === 'POST' ? await req.clone().text() : '';
  let rpc;
  try { rpc = JSON.parse(body); } catch {}
  if (replayDir) {
    const request = Array.isArray(rpc) ? rpc[0] : rpc;
    if (url.origin !== 'https://api.willow.tech' || !request ||
        !['/v1/rpc/1/public', '/v1/rpc/42161/public'].includes(url.pathname))
      throw Error('No recorded response for this request');
    const method = request.method;
    const index = method === 'eth_chainId' ? 4 :
      method === 'willow_getBlockProof' ? (JSON.stringify(request.params).includes(parent) ? 3 : 1) :
      method === 'willow_getBlockAnchor' ? (JSON.stringify(request.params).includes('200db74b') ? 2 : 6) :
      method === 'willow_lightClientBootstrap' ? 7 :
      method === 'willow_lightClientUpdates' ? 8 : 0;
    if (!index) throw Error('Unrecorded method ' + method);
    const recorded = JSON.parse(fs.readFileSync(path.join(replayDir, String(index).padStart(4, '0') + '.bin')));
    const value = Array.isArray(recorded) ? recorded[0] : recorded;
    value.id = request.id;
    log({ kind: 'replay', method, source: index });
    return new Response(JSON.stringify(Array.isArray(rpc) ? [value] : value),
      { status: 200, headers: { 'content-type': 'application/json' } });
  }
  // Reuse the exact captured public proof for the official verifier.
  const key = url.href + '|' + body.replace(/"id":\s*\d+/g, '"id":0');
  if (cache.has(key)) {
    const saved = cache.get(key);
    const data = JSON.parse(saved.body.toString());
    if (rpc && !Array.isArray(rpc)) data.id = rpc.id;
    return new Response(JSON.stringify(data), { status: saved.status, headers: saved.headers });
  }
  if (bytes >= 256 * 1024 * 1024) throw Error('capture storage limit');
  const id = ++calls, start = Date.now();
  log({ kind: 'attempt', id, host: url.hostname, method: rpc?.method || req.method,
        params: rpc?.params, time: start });
  const response = await nativeFetch(req, { redirect: 'error', signal: AbortSignal.timeout(90000) });
  const reader = response.body.getReader(), chunks = [];
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.length;
    if (size > 32 * 1024 * 1024 || bytes + size > 256 * 1024 * 1024) {
      await reader.cancel(); throw Error('capture size limit');
    }
    chunks.push(Buffer.from(value));
  }
  const data = Buffer.concat(chunks);
  bytes += size;
  const file = String(id).padStart(4, '0') + '.bin';
  fs.writeFileSync(path.join(dir, file), data);
  log({ kind: 'response', id, status: response.status, bytes: size, sha256: sha(data),
        file, elapsedMs: Date.now() - start });
  const headers = Object.fromEntries(response.headers);
  // Fetch has already decoded HTTP content encoding.
  delete headers['content-encoding']; delete headers['content-length'];
  if (rpc && response.ok && !Array.isArray(rpc)) {
    const parsed = JSON.parse(data.toString());
    if (parsed.result) cache.set(key, { body: data, status: response.status, headers });
  }
  return new Response(data, { status: response.status, headers });
}
async function proof(method, params, name) {
  const response = await capture(endpoint, { method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method, params }) });
  const value = await response.json();
  fs.writeFileSync(path.join(dir, name + '.json'), JSON.stringify(value, null, 2));
  if (value.error) throw Error(method + ': ' + JSON.stringify(value.error));
  return value.result;
}
async function main() {
  const results = {};
  for (const [method, params, name] of [
    ['willow_getBlockProof', [{ blockHash: hash }], 'target-proof'],
    ['willow_getBlockAnchor', ['0x200db74b'], 'target-anchor'],
    ['willow_getBlockProof', [{ blockHash: parent }], 'parent-proof'],
  ]) {
    try { const r = await proof(method, params, name);
      results[name] = { blockHash: r.blockHash, blockNumber: r.blockNumber,
        kind: r.proof?.kind, level: r.proof?.level };
    } catch (e) { results[name] = { error: String(e) }; }
  }
  const events = [];
  for (const level of ['signed', 'final']) {
    const verifier = createVerifier({ chainId: 42161, minLevel: level,
      unverifiable: 'throw', worker: false, storage: false, anchorWaitMs: 0,
      acceptQuote: false, fetch: capture, onVerification: e => events.push({ level, ...e }) });
    try {
      const block = await verifier.request({ method: 'eth_getBlockByHash', params: [hash, false] });
      results[level] = { hash: block?.hash, number: block?.number };
    } catch (e) {
      results[level] = { error: String(e), code: e.code, kind: e.data?.kind };
    } finally { verifier.close(); }
  }
  const summary = { version: VERSION, levels: ['signed', 'final'], results, events, calls, bytes };
  fs.writeFileSync(path.join(dir, 'summary.json'), JSON.stringify(summary, null, 2));
  console.log(JSON.stringify(summary));
}
main().catch(e => { console.error(String(e)); process.exitCode = 1; });
