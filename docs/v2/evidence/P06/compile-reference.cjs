const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');

const dir = path.resolve(process.argv[2]);
const solc = createRequire(path.join(dir, 'package.json'))('solc');
const source = fs.readFileSync(path.join(__dirname, 'Reference.sol'), 'utf8');
const input = {
  language: 'Solidity',
  sources: {'Reference.sol': {content: source}},
  settings: {
    optimizer: {enabled: true, runs: 200},
    outputSelection: {'*': {'*': ['evm.deployedBytecode.object']}},
  },
};
const result = JSON.parse(solc.compile(JSON.stringify(input), {
  import: name => ({contents: fs.readFileSync(path.join(dir, name), 'utf8')}),
}));
if (!result.contracts) throw Error(JSON.stringify(result.errors));
fs.writeFileSync(path.join(dir, 'reference.hex'), result.contracts['Reference.sol'].Reference.evm.deployedBytecode.object);
