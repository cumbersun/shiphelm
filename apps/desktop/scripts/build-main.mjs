import { build } from 'esbuild';
import { readFileSync } from 'node:fs';
import { BUILD_ENV } from './build-env.mjs';

const desktopPackage = JSON.parse(readFileSync('package.json', 'utf-8'));
const desktopAssistantEnabled = process.env.AICP_DESKTOP_ASSISTANT_ENABLED ?? process.env.VITE_DESKTOP_ASSISTANT_ENABLED ?? '';

await build({
	entryPoints: {
		'electron/main': 'electron/main.ts',
		'electron/preload': 'electron/preload.ts',
	},
	outdir: 'dist',
	bundle: true,
	platform: 'node',
	target: 'node20',
	format: 'cjs',
	sourcemap: true,
	external: ['electron'],
	define: {
		'import.meta.dirname': '__dirname',
		__AICP_WEB_URL__: JSON.stringify(BUILD_ENV.webUrl),
		__AICP_API_BASE__: JSON.stringify(BUILD_ENV.apiBase),
		__AICP_API_BASE_UNAUTH__: JSON.stringify(BUILD_ENV.apiBaseUnauth),
		__AICP_NEXUS_API_BASE__: JSON.stringify(BUILD_ENV.nexusApiBase),
		__AICP_ENV__: JSON.stringify(BUILD_ENV.name),
		__AICP_DESKTOP_VERSION__: JSON.stringify(desktopPackage.version ?? '0.0.0'),
		__AICP_PRODUCT_NAME__: JSON.stringify(BUILD_ENV.productName),
		__AICP_DESKTOP_ASSISTANT_ENABLED__: JSON.stringify(desktopAssistantEnabled),
	},
	logLevel: 'info',
});

console.log('[build-main] wrote dist/electron/main.js + preload.js');
