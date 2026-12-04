// Lints a small file in a project whose XO config file cannot be parsed, through the package's
// public API built into dist/, and reports whether the broken config surfaced as a failure.
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import process from 'node:process';
import {pathToFileURL} from 'node:url';

const {default: Xo} = await import(pathToFileURL(path.resolve('dist/index.js')).href);

const cwd = await fs.mkdtemp(path.join(os.tmpdir(), 'xo-config-check-'));
await fs.writeFile(path.join(cwd, 'package.json'), JSON.stringify({name: 'config-check', type: 'module'}));
// The project's own rules are in a config file with a syntax mistake (an unclosed array).
await fs.writeFile(path.join(cwd, 'xo.config.js'), 'export default [\n\t{rules: {\'no-console\': \'error\'}},\n');
const filePath = path.join(cwd, 'app.js');
await fs.writeFile(filePath, 'console.log(\'hello\');\n');

let outcome;
try {
	const report = await new Xo({cwd}).lintText('console.log(\'hello\');\n', {filePath});
	outcome = `linted with ${report.errorCount} errors and ${report.warningCount} warnings`;
} catch (error) {
	console.log(`ok: the unreadable config was reported: ${String(error.message).split('\n')[0]}`);
	process.exit(0);
}

console.log(`BROKEN CONFIG ACCEPTED: the run ${outcome} as if the project had no config file`);
process.exit(1);
