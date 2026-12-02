// Writes a gzip copy (name.gz) next to each text asset of the built app, so the server can send
// it to browsers that accept gzip (internal/httpapi/static.go). gzip only: the Go server, the
// offline pack check and this script all read it with their standard libraries. A copy is kept
// only when it is clearly smaller, and every copy is read back and compared before it is kept.
import { readdir, readFile, rm, stat, writeFile } from 'node:fs/promises';
import { join, extname } from 'node:path';
import { gunzipSync, gzipSync, constants } from 'node:zlib';

const root = new URL('../dist/', import.meta.url);
const EXTENSIONS = new Set(['.js', '.css', '.html', '.svg', '.json']);
const MIN_BYTES = 1024;

async function* files(dir) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* files(path);
    else if (entry.isFile()) yield path;
  }
}

let kept = 0, before = 0, after = 0;
for await (const path of files(root.pathname)) {
  if (path.endsWith('.gz')) { await rm(path); continue; }
  if (!EXTENSIONS.has(extname(path)) || (await stat(path)).size < MIN_BYTES) continue;
  const data = await readFile(path);
  const zipped = gzipSync(data, { level: constants.Z_BEST_COMPRESSION, memLevel: 9 });
  if (zipped.length > data.length * 0.9) continue;
  if (!gunzipSync(zipped).equals(data)) throw new Error(`gzip copy of ${path} does not read back`);
  await writeFile(`${path}.gz`, zipped);
  kept++; before += data.length; after += zipped.length;
}
console.log(`gzip copies: ${kept} files, ${before} -> ${after} bytes`);
