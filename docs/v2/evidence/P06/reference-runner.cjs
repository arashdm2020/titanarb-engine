const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');

async function main() {
  const codePath = path.resolve(process.argv[2]);
  const load = createRequire(path.join(path.dirname(codePath), 'package.json'));
  const {EVM} = load('@ethereumjs/evm');
  const evm = await EVM.create();
  const code = Buffer.from(fs.readFileSync(codePath, 'utf8').trim(), 'hex');
  const input = fs.createReadStream(process.argv[3], {highWaterMark: 164 * 512});
  const output = fs.openSync(process.argv[4], 'w');
  let pending = Buffer.alloc(0);
  for await (const chunk of input) {
    pending = Buffer.concat([pending, chunk]);
    const count = Math.floor(pending.length / 164);
    const results = Buffer.alloc(count * 129);
    for (let i = 0; i < count; i++) {
      const request = pending.subarray(i * 164, (i+1) * 164);
      const result = await evm.runCode({code, data: request, gasLimit: 200000n});
      if (result.exceptionError) {
        if (result.exceptionError.error !== 'revert') throw result.exceptionError;
        results[i * 129] = 1;
      } else {
        if (![32,128].includes(result.returnValue.length)) throw Error('unexpected ABI reply');
        Buffer.from(result.returnValue).copy(results, i * 129 + 1);
      }
    }
    fs.writeFileSync(output, results);
    pending = pending.subarray(count * 164);
  }
  fs.closeSync(output);
  if (pending.length) throw Error('incomplete request');
}
main().catch(error => { console.error(error); process.exitCode = 1; });
