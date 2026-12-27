// Compare the local Foundry artifacts with pinned upstream artifacts.
// Run forge build interfaces/IQuoterV2.sol --offline and forge build --offline first.
const fs = require('node:fs');
const path = require('node:path');
const read = p => JSON.parse(fs.readFileSync(p,'utf8'));
const [out, algebraFile, uni] = process.argv.slice(2);
const algebra = read(algebraFile);
const artifact = name => read(path.join(out,name+'.sol',name+'.json'));
const upstream = (file,name) => read(path.join(uni,'artifacts','contracts','interfaces',file+'.sol',name+'.json'));
const type = p => p.type.startsWith('tuple') ? '('+p.components.map(type).join(',')+')'+p.type.slice(5) : p.type;
const shape = (abi,name) => {
  const f=abi.find(x=>x.type==='function' && x.name===name);
  if (!f) throw Error('missing '+name);
  return [f.inputs.map(type).join(','),f.outputs.map(type).join(','),f.stateMutability];
};
function equal(a,b,label) {
  if(a===undefined || b===undefined) throw Error(label+' missing');
  if(JSON.stringify(a)!==JSON.stringify(b)) throw Error(label+' mismatch');
  console.log(label,'matches');
}
for(const [local,reference,name] of [
  ['ISwapRouter',upstream('ISwapRouter','ISwapRouter'),'exactInputSingle'],
  ['IQuoterV2',upstream('IQuoterV2','IQuoterV2'),'quoteExactInputSingle']
]) equal(shape(artifact(local).abi,name),shape(reference.abi,name),'Uniswap '+name);
const local=artifact('IAlgebraSwapRouter');
const upstreamRouter=algebra['periphery/contracts/interfaces/ISwapRouter.sol'].ISwapRouter;
const upstreamMethods=upstreamRouter.evm.methodIdentifiers;
const sig='exactInputSingle((address,address,address,uint256,uint256,uint256,uint160))';
equal(local.methodIdentifiers[sig],upstreamMethods[sig],'Algebra router selector');
equal(shape(local.abi,'exactInputSingle'),shape(upstreamRouter.abi,'exactInputSingle'),'Algebra router ABI');
const quoterABI=algebra['periphery/contracts/interfaces/IQuoter.sol'].IQuoter;
const quoter=quoterABI.evm.methodIdentifiers;
equal(quoter['quoteExactInputSingle(address,address,uint256,uint160)'],'2d9ebd1d','Algebra quoter selector');
equal(shape(quoterABI.abi,'quoteExactInputSingle'),
  ['address,address,uint256,uint160','uint256,uint16','nonpayable'],'Algebra quoter ABI');
