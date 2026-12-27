const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');

const root = path.resolve(process.argv[2]);
const tools = path.resolve(process.argv[3]);
const out = path.resolve(process.argv[4]);
const requireTools = createRequire(path.join(tools, 'package.json'));
const solc = requireTools('solc');
const {keccak256} = requireTools('ethereum-cryptography/keccak');
const sources = {};
function visit(dir) {
  for (const entry of fs.readdirSync(path.join(root, dir), {withFileTypes: true})) {
    const name = dir + '/' + entry.name;
    if (entry.isDirectory() && entry.name !== 'test') visit(name);
    if (entry.isFile() && name.endsWith('.sol')) {
      sources[name] = {content: fs.readFileSync(path.join(root, name), 'utf8')};
    }
  }
}
visit('contracts');
sources['AlgebraReference.sol'] = {content: fs.readFileSync(path.join(__dirname, 'AlgebraReference.sol'), 'utf8')};
const poolOnly = {'*': {'*': ['evm.bytecode.object','evm.deployedBytecode.object','evm.methodIdentifiers']}};
const input = {language: 'Solidity', sources, settings: {
  optimizer: {enabled:true, runs:0}, metadata: {bytecodeHash:'none'}, outputSelection: poolOnly,
}};
const compiled = JSON.parse(solc.compile(JSON.stringify(input)));
if (!compiled.contracts) throw Error(JSON.stringify(compiled.errors));
const pool = compiled.contracts['contracts/AlgebraPool.sol'].AlgebraPool.evm.bytecode.object;
const hash = Buffer.from(keccak256(Buffer.from(pool, 'hex'))).toString('hex');
console.log('pool init keccak256', hash);
if (hash !== '6c1bebd370ba84753516bc1393c0d0a6c645856da55f5393ac8ab3d6dbc861d3') throw Error('unexpected pool creation hash');
fs.writeFileSync(out, JSON.stringify(compiled.contracts));
fs.writeFileSync(path.join(path.dirname(out), 'algebra-math.hex'), compiled.contracts['AlgebraReference.sol'].AlgebraMathReference.evm.deployedBytecode.object);
