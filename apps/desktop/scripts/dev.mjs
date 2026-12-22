import { execFileSync, spawn } from 'node:child_process';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { resolveDevEnvironment } from './dev-env.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const desktopRoot = resolve(here, '..');

const electronBin = resolve(desktopRoot, 'node_modules', '.bin', 'electron');
const env = resolveDevEnvironment();
// Some shells export ELECTRON_RUN_AS_NODE=1 → Electron runs as plain Node. Strip it.
delete env.ELECTRON_RUN_AS_NODE;

// Launch Electron only — attaches to an ALREADY-RUNNING Vite dev server.
// For a one-command "frontend + backend + desktop" local run, use `pnpm dev:full`.
execFileSync('node', ['scripts/build-main.mjs'], { cwd: desktopRoot, stdio: 'inherit', env });

console.log(`[dev] launching Electron env=${env.AICP_BUILD_ENV} → ${env.AICP_DEV_URL} (api → ${env.AICP_API_BASE})`);
const child = spawn(electronBin, ['dist/electron/main.js'], { cwd: desktopRoot, stdio: 'inherit', env });
child.on('exit', (code) => process.exit(code ?? 0));
