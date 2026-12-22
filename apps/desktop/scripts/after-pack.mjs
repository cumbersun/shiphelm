import { readdirSync, rmSync, existsSync } from 'node:fs';
import { join } from 'node:path';

const KEEP = new Set(['zh_CN.lproj', 'en.lproj']);

export default async function afterPack(context) {
	const { appOutDir, packager } = context;
	if (!appOutDir) return;

	const appName = packager.appInfo.productFilename || packager.appInfo.productName;
	const frameworkResources = join(
		appOutDir,
		`${appName}.app`,
		'Contents',
		'Frameworks',
		'Electron Framework.framework',
		'Versions',
		'A',
		'Resources',
	);

	if (!existsSync(frameworkResources)) return;

	let removed = 0;
	for (const entry of readdirSync(frameworkResources)) {
		if (!entry.endsWith('.lproj')) continue;
		if (KEEP.has(entry)) continue;
		rmSync(join(frameworkResources, entry), { recursive: true, force: true });
		removed++;
	}

	if (removed > 0) {
		console.log(`[after-pack] removed ${removed} locale dirs, kept: ${[...KEEP].join(', ')}`);
	}
}
