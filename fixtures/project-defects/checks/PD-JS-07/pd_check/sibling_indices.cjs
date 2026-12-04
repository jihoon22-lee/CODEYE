'use strict';
// Streams documents with several arrays at one nesting depth through the library with array
// indices in the reported path, and compares every reported path with the expected one.
// Usage: node pd_check/sibling_indices.cjs <prefix with out/ and node_modules>
const path = require('node:path');

const prefix = path.resolve(process.argv[2]);
const yajs = require(path.join(prefix, 'out', 'yajs.js')).default;

function run(json, query) {
  return new Promise((resolve, reject) => {
    const result = [];
    const stream = yajs(query, { pathIncludeArrayIndex: true });
    stream.on('data', (d) => result.push(d)).on('end', () => resolve(result)).on('error', reject);
    stream.write(Buffer.from(json));
    stream.end();
  });
}

const cases = [
  ['[[10,11],[20,21],[30,31]]', '$.*.*',
    [[0, 0], [0, 1], [1, 0], [1, 1], [2, 0], [2, 1]]],
  ['{"g":[{"items":[1,2]},{"items":[3,4]}]}', '$..items.*',
    [['g', 0, 'items', 0], ['g', 0, 'items', 1], ['g', 1, 'items', 0], ['g', 1, 'items', 1]]],
  ['[5,6,7]', '$.*', [[0], [1], [2]]],
];

(async () => {
  let bad = 0;
  for (const [json, query, want] of cases) {
    const got = (await run(json, query)).map((d) => d.path);
    const ok = JSON.stringify(got) === JSON.stringify(want);
    console.log(`${ok ? 'ok      ' : 'MISMATCH'} ${query} on ${json}: got ${JSON.stringify(got)} want ${JSON.stringify(want)}`);
    if (!ok) bad++;
  }
  if (bad) {
    console.log(`INDEX MISMATCH in ${bad} document(s)`);
    process.exit(1);
  }
})().catch((err) => {
  console.error(err);
  process.exit(2);
});
