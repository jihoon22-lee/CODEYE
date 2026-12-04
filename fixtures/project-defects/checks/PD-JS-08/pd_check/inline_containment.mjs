// Runs the HTML post-processing script on a page that references one image inside the base
// directory and one image outside it, and reports which references were replaced by data URIs.
// Usage: node pd_check/inline_containment.mjs <scratch directory>
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const script = path.resolve('plugins/stitch-design/skills/extract-static-html/scripts/post_process.ts');
const run = path.resolve(process.argv[2]);
fs.rmSync(run, { recursive: true, force: true });
fs.mkdirSync(path.join(run, 'site', 'img'), { recursive: true });
fs.mkdirSync(path.join(run, 'private'), { recursive: true });
fs.writeFileSync(path.join(run, 'site', 'img', 'logo.png'), 'inside-site-bytes');
fs.writeFileSync(path.join(run, 'private', 'notes.png'), 'outside-site-bytes');
const page = path.join(run, 'site', 'page.html');
fs.writeFileSync(page, '<html><body>\n<img src="img/logo.png">\n<img src="../private/notes.png">\n' +
  `<img src="${path.join(run, 'private', 'notes.png')}">\n</body></html>\n`);

execFileSync(process.execPath, [script, page, '--base-dir', path.join(run, 'site')], { cwd: run, stdio: 'inherit' });

const out = fs.readFileSync(page, 'utf8');
const inside = Buffer.from('inside-site-bytes').toString('base64');
const outside = Buffer.from('outside-site-bytes').toString('base64');
console.log(`inside image inlined: ${out.includes(inside)}`);
console.log(`outside image inlined: ${out.includes(outside)}`);
if (!out.includes(inside)) {
  console.log('SETUP PROBLEM: the image inside the base directory was not inlined');
  process.exit(2);
}
if (out.includes(outside)) {
  console.log('OUTSIDE FILE INLINED: a file outside the base directory was read into the page');
  process.exit(1);
}
