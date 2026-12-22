import { execFileSync, spawn } from 'node:child_process';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

// One-command local dev: start the frontend Vite dev server (proxying /api to the
// LOCAL backend) and launch Electron against it. The backend itself must already
// be running locally (it needs Postgres/Redis): from apps/backend run e.g.
//   NACOS_ENABLED=false go run . -f etc/aicp-local.yaml   (OUTER_PORT defaults to 3460)
const here = dirname(fileURLToPath(import.meta.url));
const desktopRoot = resolve(here, '..');
const frontendRoot = resolve(desktopRoot, '..', 'frontend');

const backendURL = process.env.AICP_BACKEND_URL ?? 'http://127.0.0.1:3460';
const gatewayBackendURL = process.env.CODRIVER_BACKEND_URL ?? process.env.AICP_INNER_URL ?? 'http://127.0.0.1:9580';
const vitePort = process.env.AICP_DEV_PORT ?? '5173';
const viteURL = process.env.AICP_DEV_URL ?? `http://127.0.0.1:${vitePort}`;

const children = [];
const killAll = () => {
	for (const c of children) {
		try {
			c.kill('SIGTERM');
		} catch {
			/* ignore */
		}
	}
};
process.on('SIGINT', () => {
	killAll();
	process.exit(0);
});
process.on('exit', killAll);

// 1) Frontend Vite dev server → proxy /api to the local backend.
console.log(`[dev:full] starting frontend (Vite), /api → ${backendURL}`);
const vite = spawn('pnpm', ['dev', '--port', String(vitePort), '--strictPort'], {
	cwd: frontendRoot,
	stdio: 'inherit',
	env: { ...process.env, VITE_API_PROXY_TARGET: backendURL },
});
children.push(vite);

// 2) Wait until Vite serves, then launch Electron.
const waitVite = async () => {
	for (let i = 0; i < 120; i++) {
		try {
			const res = await fetch(viteURL, { redirect: 'manual' });
			if (res.status > 0) return true;
		} catch {
			/* not up yet */
		}
		await new Promise((r) => setTimeout(r, 500));
	}
	return false;
};

const ok = await waitVite();
if (!ok) {
	console.error(`[dev:full] Vite did not come up at ${viteURL} (是否已在 /etc/hosts 把 dev.gatexsecurity.com 指向 127.0.0.1?)`);
}

const electronBin = resolve(desktopRoot, 'node_modules', '.bin', 'electron');
const env = { ...process.env };
delete env.ELECTRON_RUN_AS_NODE;
env.AICP_BUILD_ENV = env.AICP_BUILD_ENV ?? 'test';
env.AICP_DEV_URL = viteURL;
env.AICP_API_BASE = env.AICP_API_BASE ?? backendURL;
env.CODRIVER_BACKEND_URL = gatewayBackendURL; // spawned gateway → local inner backend

console.log('[dev:full] building electron main…');
execFileSync('node', ['scripts/build-main.mjs'], { cwd: desktopRoot, stdio: 'inherit', env });

console.log(`[dev:full] launching Electron → ${viteURL} (api → ${env.AICP_API_BASE}, gateway backend → ${gatewayBackendURL})`);
const electron = spawn(electronBin, ['dist/electron/main.js'], { cwd: desktopRoot, stdio: 'inherit', env });
children.push(electron);
electron.on('exit', (code) => {
	killAll();
	process.exit(code ?? 0);
});
