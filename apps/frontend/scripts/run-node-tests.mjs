import { spawnSync } from 'node:child_process';
import { frontendRoot, nodeTestFiles } from './node-test-files.mjs';

const entries = process.argv.slice(2);
const files = nodeTestFiles(entries.length ? entries : undefined);
if (!files.length) {
    console.error('No node:test suites found in the requested paths.');
    process.exitCode = 1;
} else {
    const result = spawnSync(process.execPath, ['--import', 'tsx', '--test', ...files], {
        cwd: frontendRoot, stdio: 'inherit',
    });
    if (result.error) console.error(result.error.message);
    process.exitCode = result.status ?? 1;
}
