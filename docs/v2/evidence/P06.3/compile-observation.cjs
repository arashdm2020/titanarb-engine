const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');
const root = path.resolve(process.argv[2]);
const tools = path.resolve(process.argv[3]);
const load = createRequire(path.join(tools, 'package.json'));
const solc = load('solc');
const source = fs.readFileSync(path.join(__dirname, 'ObservationReference.sol'), 'utf8');
const input = {language:'Solidity', sources:{'ObservationReference.sol':{content:source}},
  settings:{optimizer:{enabled:true,runs:0},metadata:{bytecodeHash:'none'},
    outputSelection:{'*':{'*':['evm.deployedBytecode.object']}}}};
const compiled = JSON.parse(solc.compile(JSON.stringify(input), {import(name) {
  try { return {contents:fs.readFileSync(path.join(root,name),'utf8')}; }
  catch { return {error:'missing import '+name}; }
}}));
if (!compiled.contracts) throw Error(JSON.stringify(compiled.errors));
fs.writeFileSync(process.argv[4], compiled.contracts['ObservationReference.sol'].ObservationReference.evm.deployedBytecode.object);
