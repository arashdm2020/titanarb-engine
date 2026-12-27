const fs=require('node:fs');
const path=require('node:path');
const {createRequire}=require('node:module');
const root=path.resolve(process.argv[2]);
const load=createRequire(path.join(path.resolve(process.argv[3]),'package.json'));
const solc=load('solc');
const names=['ISwapRouter','IQuoter'];
const sources={};
for(const name of names) {
  const file='periphery/contracts/interfaces/'+name+'.sol';
  sources[file]={content:fs.readFileSync(path.join(root,file),'utf8')};
}
const result=JSON.parse(solc.compile(JSON.stringify({language:'Solidity',sources,
  settings:{outputSelection:{'*':{'*':['abi','evm.methodIdentifiers']}}}}),{import(name){
    const file=name.replace('@cryptoalgebra/v1.9-directional-fee-core/','core/');
    try { return {contents:fs.readFileSync(path.join(root,file),'utf8')}; }
    catch { return {error:'missing '+file}; }
  }}));
if(!result.contracts) throw Error(JSON.stringify(result.errors));
fs.writeFileSync(process.argv[4],JSON.stringify(result.contracts));
