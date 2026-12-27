const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');

async function main() {
  const load = createRequire(path.join(path.resolve(process.argv[2]), 'package.json'));
  const {EVM} = load('@ethereumjs/evm');
  const {Address} = load('@ethereumjs/util');
  const {keccak256} = load('ethereum-cryptography/keccak');
  const contracts = JSON.parse(fs.readFileSync(process.argv[3]));
  const scenarios = JSON.parse(fs.readFileSync(process.argv[4]));
  const evm = await EVM.create();
  const caller = Address.fromString('0x0000000000000000000000000000000000001234');
  const word = n => BigInt.asUintN(256, BigInt(n)).toString(16).padStart(64,'0');
  const selector = signature => Buffer.from(keccak256(Buffer.from(signature))).toString('hex').slice(0,8);
  const decode = bytes => Buffer.from(bytes).toString('hex').match(/.{64}/g) || [];
  const address = value => Address.fromString('0x' + value.slice(-40));
  const timestamp = 100000n;
  async function invoke(to, data, time, revertAllowed = false) {
    const block = {header: {timestamp: time, number: time, coinbase: Address.zero(), gasLimit: 30_000_000n}};
    const r = await evm.runCall({caller, to, data: Buffer.from(data, 'hex'), block, gasLimit: 25_000_000n});
    if (r.execResult.exceptionError) {
      if (revertAllowed && r.execResult.exceptionError.error === 'revert') return null;
      throw Error(r.execResult.exceptionError.error + ' ' + data.slice(0,8));
    }
    return r;
  }
  async function create(file, name, args = []) {
    const code = contracts[file][name].evm.bytecode.object;
    return (await invoke(undefined, code + args.map(word).join(''), timestamp)).createdAddress;
  }
  async function call(to, signature, args = [], time = timestamp, revertAllowed = false) {
    const r = await invoke(to, selector(signature) + args.map(word).join(''), time, revertAllowed);
    return r === null ? null : decode(r.execResult.returnValue);
  }
  const deployer = await create('contracts/AlgebraPoolDeployer.sol','AlgebraPoolDeployer');
  const factory = await create('contracts/AlgebraFactory.sol','AlgebraFactory',[deployer.toString(),caller.toString()]);
  await call(deployer,'setFactory(address)',[factory.toString()]);
  const fixture = await create('AlgebraReference.sol','AlgebraPoolReference');
  await call(fixture,'setup(address)',[factory.toString()]);
  const pool = address((await call(fixture,'pool()'))[0]);
  const operator = address((await call(pool,'dataStorageOperator()'))[0]);
  const zto = [2400, 12000, 360, 60000, 59, 8500, 0, 10, 100];
  const otz = [4200, 8000, 280, 36000, 90, 4000, 1, 8, 500];
  const change = 'changeFeeConfiguration(bool,(uint16,uint16,uint32,uint32,uint16,uint16,uint32,uint16,uint16))';
  await call(operator,change,[1,...zto]);
  await call(operator,change,[0,...otz]);
  const q96 = (1n << 96n);
  // Give the next observation nonzero swap volume at a different current tick.
  const warm = await call(fixture,'quote(bool,int256,uint160)',[1,3500,q96 - (q96 >> 8n)]);
  const activeLiquidity = await call(pool,'liquidity()');
  // The pool starts with zero in-block volume and the warm swap is its only
  // swap so far. Reconstruct the private accumulator from its actual amounts.
  const inBlockVolume = (await call(operator,'calculateVolumePerLiquidity(uint128,int256,int256)',[
    BigInt('0x'+activeLiquidity[0]), BigInt('0x'+warm[0]), -BigInt('0x'+warm[1])
  ]))[0];
  const pre = await call(pool,'globalState()');
  const tickIndexes = [-300,-240,-180,-120,-60,60,120,180,240,300];
  const words = [];
  for (const index of [-2,-1,0,1]) words.push((await call(pool,'tickTable(int16)',[index]))[0]);
  const ticks = [];
  for (const index of tickIndexes) ticks.push((await call(pool,'ticks(int24)',[index])).slice(0,2));
  const old = await call(operator,'timepoints(uint256)',[0]);
  console.log(JSON.stringify({pool:pool.toString(), operator:operator.toString(), pre, words, ticks, tickIndexes, old,
    liquidity:activeLiquidity[0],inBlockVolume,zto,otz}));
  for (const [left, amount, limit, seconds] of scenarios) {
    await evm.stateManager.checkpoint();
    const time = timestamp + BigInt(seconds);
    const result = await call(fixture,'quote(bool,int256,uint160)',[left ? 1 : 0,amount,limit],time,true);
    if (result === null) console.log('revert');
    else {
      const state = await call(pool,'globalState()',[],time);
      const end = await call(operator,'timepoints(uint256)',[BigInt('0x' + state[4])],time);
      const liquidity = (await call(pool,'liquidity()',[],time))[0];
      console.log(JSON.stringify({result,state,end,liquidity}));
    }
    await evm.stateManager.revert();
  }
}
main().catch(error => { console.error(error); process.exitCode = 1; });
