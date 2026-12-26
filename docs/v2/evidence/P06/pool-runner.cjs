const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');

async function main() {
  const dir = path.resolve(process.argv[2]);
  const load = createRequire(path.join(dir, 'package.json'));
  const solc = load('solc');
  const {EVM} = load('@ethereumjs/evm');
  const {Address} = load('@ethereumjs/util');
  const source = fs.readFileSync(path.join(__dirname, 'PoolReference.sol'), 'utf8');
  const compiled = JSON.parse(solc.compile(JSON.stringify({
    language: 'Solidity',
    sources: {'PoolReference.sol': {content: source}},
    settings: {optimizer: {enabled: true, runs: 200}, outputSelection: {'*': {'*': ['evm.bytecode.object','evm.methodIdentifiers']}}},
  }), {import: name => ({contents: fs.readFileSync(path.join(dir, name), 'utf8')})}));
  if (!compiled.contracts) throw Error(JSON.stringify(compiled.errors));
  const harness = compiled.contracts['PoolReference.sol'].PoolReference.evm;
  const factory = JSON.parse(fs.readFileSync(path.join(dir, 'package/artifacts/contracts/UniswapV3Factory.sol/UniswapV3Factory.json')));
  const evm = await EVM.create();
  const caller = Address.fromString('0x0000000000000000000000000000000000001234');
  async function call(data, to, allowRevert = false) {
    const result = await evm.runCall({caller, data: Buffer.from(data.replace(/^0x/,'') ,'hex'), to, gasLimit: 20_000_000n});
    if (result.execResult.exceptionError) {
      if (allowRevert && result.execResult.exceptionError.error === 'revert') return null;
      throw Error(result.execResult.exceptionError.error);
    }
    return result;
  }
  const factoryAddress = (await call(factory.bytecode)).createdAddress;
  const contract = (await call(harness.bytecode.object)).createdAddress;
  const word = value => BigInt.asUintN(256, BigInt(value)).toString(16).padStart(64,'0');
  const request = JSON.parse(fs.readFileSync(process.argv[3]));
  const config = Array.isArray(request) ? null : request;
  if (config) {
    // The test factory deployer owns the factory and enables the 100 fee tier.
    if (config.fee === 100) {
      const {keccak256} = load('ethereum-cryptography/keccak');
      const selector = Buffer.from(keccak256(Buffer.from('enableFeeAmount(uint24,int24)'))).toString('hex').slice(0, 8);
      await call(selector + word(config.fee) + word(config.spacing), factoryAddress);
    }
    await call(harness.methodIdentifiers['setupTier(address,uint24,int24)'] + word(factoryAddress.toString()) + word(config.fee) + word(config.spacing), contract);
    const read = async (method, argument) => Buffer.from((await call(harness.methodIdentifiers[method] + word(argument), contract)).execResult.returnValue).toString('hex');
    const words = [];
    for (let i = 0; i < config.words; i++) words.push(await read('bitmap(int16)', config.firstWord + i));
    const ticks = [];
    for (const tick of config.ticks) ticks.push(await read('tickState(int24)', tick));
    console.log(JSON.stringify({words, ticks}));
  } else {
    await call(harness.methodIdentifiers['setup(address)'] + word(factoryAddress.toString()), contract);
  }
  for (const [left, amount, price] of config ? config.swaps : request) {
    await evm.stateManager.checkpoint();
    const result = await call(harness.methodIdentifiers['quote(bool,int256,uint160)'] + word(left ? 1 : 0) + word(amount) + word(price), contract, true);
    await evm.stateManager.revert();
    console.log(result ? Buffer.from(result.execResult.returnValue).toString('hex') : 'revert');
  }
}
main().catch(error => { console.error(error); process.exitCode = 1; });
