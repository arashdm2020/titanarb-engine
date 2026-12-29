// Restricted host for the pinned Nitro cmd/replay WASI build.
// Unsupported host operations trap. This host alone does not authenticate L1
// messages, finality, or the expected block hash.
const fs = require('node:fs');
const { spawnSync } = require('node:child_process');
const { WASI } = require('node:wasi');

function hex(s, n) {
  if (typeof s !== 'string' || !/^(?:[0-9a-fA-F]{2})*$/.test(s)) throw Error('invalid hex');
  const b = Buffer.from(s, 'hex');
  if (n !== undefined && b.length !== n) throw Error('invalid hex length');
  return b;
}

function cryptoCall(exe, op, input) {
  if (input.length > 32 * 1024 * 1024) throw Error('crypto input too large');
  const p = spawnSync(exe, [op], { input, maxBuffer: 1024, timeout: 30000, windowsHide: true });
  if (p.error || p.status !== 0) throw Error('crypto helper failed');
  return p.stdout;
}

function makeHost(manifest, cryptoExe, memory) {
  const large = [hex(manifest.parentHash, 32), hex(manifest.sendRoot, 32)];
  const small = [BigInt(manifest.inboxPosition), BigInt(manifest.positionWithinMessage)];
  for (const v of small) if (v < 0n || v > 0xffffffffffffffffn) throw Error('invalid u64');
  const expected = hex(manifest.targetHash, 32);
  const preimages = new Map();
  let total = 0;
  for (const [key, value] of Object.entries(manifest.preimages || {})) {
    const k = hex(key, 32), v = hex(value);
    total += v.length;
    if (total > 64 * 1024 * 1024) throw Error('preimage budget exceeded');
    if (!cryptoCall(cryptoExe, 'hash', v).equals(k)) throw Error('preimage hash mismatch');
    preimages.set(k.toString('hex'), v);
  }
  const messages = (obj) => new Map(Object.entries(obj || {}).map(([k,v]) => [BigInt(k), hex(v)]));
  const inbox = messages(manifest.inbox), delayed = messages(manifest.delayedInbox);
  function view(ptr, len) {
    ptr >>>= 0; len >>>= 0;
    const mem = memory();
    if (ptr + len > mem.byteLength) throw Error('guest memory out of bounds');
    return Buffer.from(mem.buffer, ptr, len);
  }
  function index(i) { if (i !== 0 && i !== 1) throw Error('global index'); return i; }
  function chunk(b, offset, out) {
    offset >>>= 0;
    const part = b.subarray(offset, offset + 32);
    part.copy(view(out, part.length));
    return part.length;
  }
  function msg(map, n, offset, out) {
    const b = map.get(BigInt.asUintN(64, n));
    if (!b) throw Error('missing inbox message ' + n);
    return chunk(b, offset, out);
  }
  const imports = {
    hooks: { beforeFirstIO() {} },
    wavmio: {
      getGlobalStateBytes32(i,p) { large[index(i)].copy(view(p,32)); },
      setGlobalStateBytes32(i,p) { large[index(i)] = Buffer.from(view(p,32)); },
      getGlobalStateU64(i) { return BigInt.asIntN(64, small[index(i)]); },
      setGlobalStateU64(i,v) { small[index(i)] = BigInt.asUintN(64,v); },
      readInboxMessage(n,o,p) { return msg(inbox,n,o,p); },
      readDelayedInboxMessage(n,o,p) { return msg(delayed,n,o,p); },
      resolveTypedPreimage(t,p,o,out) {
        if (t !== 0 || (o >>> 0) % 32) throw Error('unsupported preimage type or offset');
        const key = view(p,32).toString('hex'), b = preimages.get(key);
        if (!b) throw Error('missing authenticated preimage ' + key);
        return chunk(b,o,out);
      },
      validateCertificate() { throw Error('certificate verification unavailable'); },
    },
    arbcrypto: {
      keccak256(p,n,out) {
        const h = cryptoCall(cryptoExe,'hash',view(p,n));
        if (h.length !== 32) throw Error('invalid hash output');
        h.copy(view(out,32));
      },
      ecrecovery(p,n,s,m,out) {
        if (n !== 32) return 1;
        if (m !== 65) return 2;
        const r = cryptoCall(cryptoExe,'recover',Buffer.concat([view(p,n),view(s,m)]));
        if (r.length !== 1 && r.length !== 66) throw Error('invalid recovery output');
        if (r[0] === 0) r.subarray(1).copy(view(out,65));
        return r[0];
      },
    },
  };
  return { imports, finish() {
    if (!large[0].equals(expected)) throw Error('resulting block hash mismatch');
    return { blockHash: large[0].toString('hex'), sendRoot: large[1].toString('hex') };
  }};
}

async function main() {
  const [wasmPath, cryptoExe, manifestPath] = process.argv.slice(2);
  if (!wasmPath || !cryptoExe || !manifestPath) throw Error('usage: host wasm crypto-exe manifest');
  if (fs.statSync(manifestPath).size > 140 * 1024 * 1024) throw Error('manifest too large');
  const manifest = JSON.parse(fs.readFileSync(manifestPath,'utf8'));
  const wasi = new WASI({ version: 'preview1', args: ['nitro-replay'], env: {}, preopens: {}, returnOnExit: true });
  let instance;
  const host = makeHost(manifest,cryptoExe,() => instance.exports.memory);
  const mod = await WebAssembly.compile(fs.readFileSync(wasmPath));
  const imports = { wasi_snapshot_preview1: wasi.wasiImport, ...host.imports };
  for (const item of WebAssembly.Module.imports(mod)) {
    if (!imports[item.module]?.[item.name]) {
      (imports[item.module] ||= {})[item.name] = () => {
        throw Error('unsupported Nitro host operation ' + item.module + '.' + item.name);
      };
    }
  }
  instance = await WebAssembly.instantiate(mod, imports);
  const code = wasi.start(instance);
  if (code !== 0) throw Error('Nitro exited ' + code);
  console.log(JSON.stringify(host.finish()));
}

module.exports = { makeHost, cryptoCall, hex };
if (require.main === module) main().catch(e => { console.error(e.message); process.exitCode = 1; });
