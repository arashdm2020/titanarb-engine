const test = require('node:test');
const assert = require('node:assert/strict');
const { makeHost, cryptoCall, hex } = require('./nitro_wasi_host.cjs');

const zero = '00'.repeat(32);
function fixture() {
  return { parentHash: zero, sendRoot: zero, targetHash: zero,
    inboxPosition: '0', positionWithinMessage: '0', preimages: {}, inbox: {}, delayedInbox: {} };
}
test('missing witnesses and invalid memory fail closed', () => {
  const memory = new WebAssembly.Memory({ initial: 1 });
  const host = makeHost(fixture(), '', () => memory);
  assert.throws(() => host.imports.wavmio.resolveTypedPreimage(0,0,0,32), /missing authenticated/);
  assert.throws(() => host.imports.wavmio.readInboxMessage(0n,0,32), /missing inbox/);
  assert.throws(() => host.imports.wavmio.getGlobalStateBytes32(0,65530), /bounds/);
  assert.throws(() => host.imports.wavmio.validateCertificate(0,0), /unavailable/);
  assert.throws(() => host.imports.wavmio.getGlobalStateU64(2), /index/);
  host.imports.wavmio.setGlobalStateBytes32(0,0);
  new Uint8Array(memory.buffer)[0] = 1;
  host.imports.wavmio.setGlobalStateBytes32(0,0);
  assert.throws(() => host.finish(), /mismatch/);
});
test('message chunks and unsigned globals', () => {
  const f = fixture();
  f.inbox['3'] = 'ab'.repeat(40);
  const memory = new WebAssembly.Memory({ initial: 1 });
  const h = makeHost(f, '', () => memory).imports.wavmio;
  assert.equal(h.readInboxMessage(3n,32,0), 8);
  assert.equal(Buffer.from(memory.buffer,0,8).toString('hex'), 'ab'.repeat(8));
  h.setGlobalStateU64(0,-1n);
  assert.equal(h.getGlobalStateU64(0), -1n);
  assert.throws(() => hex('xyz'), /hex/);
});
test('pinned crypto helper known vectors', { skip: !process.env.TITANARB_NITRO_CRYPTO }, () => {
  const exe = process.env.TITANARB_NITRO_CRYPTO;
  assert.equal(cryptoCall(exe,'hash',Buffer.alloc(0)).toString('hex'),
    'c5d2460186f7233c927e7db2dcc703c0e500b653ca82273b7bfad8045d85a470');
  // Existing Nitro wavmio sample signature over the zero hash.
  const sig = 'a0b37f8fba683cc68f6574cd43b39f0343a50008bf6ccea9d13231d9e7e2e1e411edc8d307254296264aebfc3dc76cd8b668373a072fd64665b50000e9fcce5201';
  const recovered = cryptoCall(exe,'recover',Buffer.concat([Buffer.alloc(32),hex(sig,65)]));
  assert.equal(recovered[0], 0);
  assert.equal(recovered.subarray(1,34).toString('hex'),
    '0479be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798');
});
