const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');

async function main() {
  const load = createRequire(path.join(path.resolve(process.env.TITANARB_P062_NODE_TOOLS),'package.json'));
  const {EVM} = load('@ethereumjs/evm');
  const {Address, Account} = load('@ethereumjs/util');
  const evm = await EVM.create();
  await evm.stateManager.putAccount(Address.zero(), new Account());
  const code = Buffer.from(fs.readFileSync(process.argv[2],'utf8').trim(),'hex');
  const input = fs.readFileSync(process.argv[3]);
  const width = Number(process.argv[5]);
  if (input.length % width) throw Error('incomplete input');
  const out = fs.openSync(process.argv[4],'w');
  for (let offset=0; offset<input.length; offset+=width) {
    await evm.stateManager.checkpoint();
    const r = await evm.runCode({code,data:input.subarray(offset,offset+width),gasLimit:25000000n});
    await evm.stateManager.revert();
    const reply = Buffer.alloc(129);
    if (r.exceptionError) {
      if (r.exceptionError.error !== 'revert') throw r.exceptionError;
      reply[0]=1;
    } else {
      if (r.returnValue.length !== 32) throw Error('unexpected result');
      Buffer.from(r.returnValue).copy(reply,1);
    }
    fs.writeSync(out,reply);
  }
  fs.closeSync(out);
}
main().catch(e=>{console.error(e);process.exitCode=1;});
