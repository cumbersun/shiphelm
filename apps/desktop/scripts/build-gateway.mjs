import { execFileSync } from 'node:child_process';
import { mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const desktopRoot = resolve(here, '..');
const gatewayRoot = resolve(desktopRoot, '..', 'local-gateway');
const outDir = join(desktopRoot, 'resources', 'local-gateway');
const binName = process.platform === 'win32' ? 'codriver-gateway.exe' : 'codriver-gateway';
const outBin = join(outDir, binName);

mkdirSync(outDir, { recursive: true });

// macOS arm64 by default; override via GOOS/GOARCH env for other targets.
const env = { ...process.env, CGO_ENABLED: process.env.CGO_ENABLED ?? '0' };
console.log(`[build-gateway] go build → ${outBin}`);
execFileSync('go', ['build', '-o', outBin, '.'], { cwd: gatewayRoot, env, stdio: 'inherit' });
console.log('[build-gateway] done');
