const fs = require('node:fs');
const path = require('node:path');
const {createHash} = require('node:crypto');
const {createRequire} = require('node:module');

const root = path.resolve(process.argv[2]);
const load = createRequire(path.join(path.resolve(process.argv[3]), 'package.json'));
const solc = load('solc');
if (!solc.version().startsWith('0.7.6+commit.7338295f')) throw Error('expected solc 0.7.6');
const names = ['AlgebraPool', 'AlgebraPoolDeployer', 'AlgebraFactory', 'DataStorageOperator'];
const sources = {};
for (const name of names) {
  const file = 'contracts/' + name + '.sol';
  sources[file] = {content: fs.readFileSync(path.join(root, file), 'utf8')};
}
const result = JSON.parse(solc.compile(JSON.stringify({
  language: 'Solidity', sources,
  settings: {
    optimizer: {enabled: true, runs: 0},
    metadata: {bytecodeHash: 'none'},
    outputSelection: {'*': {'*': ['storageLayout', 'evm.deployedBytecode'], '': ['ast']}},
  },
}), {import(name) {
  return {contents: fs.readFileSync(path.join(root, name), 'utf8')};
}}));
if (!result.contracts) throw Error(JSON.stringify(result.errors));
const declarations = new Map();
function visit(x) {
  if (!x || typeof x !== 'object') return;
  if (x.nodeType === 'VariableDeclaration') declarations.set(String(x.id), x.name);
  Object.values(x).forEach(visit);
}
Object.values(result.sources).forEach(visit);
const artifacts = {};
for (const name of names) {
  const contract = result.contracts['contracts/' + name + '.sol'][name];
  const runtime = contract.evm.deployedBytecode;
  if (!/^(?:[0-9a-f]{2})+$/.test(runtime.object)) throw Error('unlinked runtime');
  const bytes = Buffer.from(runtime.object, 'hex');
  const immutables = {};
  for (const [id, positions] of Object.entries(runtime.immutableReferences)) {
    if (!declarations.has(id) || positions.some(p => p.length !== 32 ||
        !bytes.subarray(p.start, p.start + p.length).every(b => b === 0))) {
      throw Error('unexpected immutable layout');
    }
    immutables[declarations.get(id)] = positions.map(p => p.start);
  }
  const sha256 = createHash('sha256').update(bytes).digest('hex');
  artifacts[name] = {runtime: runtime.object, sha256, immutables, layout: contract.storageLayout};
  console.log(name, bytes.length, sha256, JSON.stringify(immutables));
}
fs.writeFileSync(process.argv[4], JSON.stringify(artifacts));
