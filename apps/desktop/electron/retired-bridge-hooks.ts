import { existsSync, lstatSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { randomUUID } from 'node:crypto';
import { join } from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import TOML from '@iarna/toml';

export interface BridgeHookCleanupResult {
	file: string;
	status: 'cleaned' | 'error';
	error?: string;
}

// Match the retired Codriver Node script, never Gateway's binary or a user's
// similarly named hook. Quoted paths may contain spaces.
function ownedCommand(command: unknown): boolean {
	return typeof command === 'string' && /\/(?:Codriver(?:[- ](?:Test|Local))?\.app\/Contents\/Resources\/bridge|gateai_aicp\/apps\/(?:bridge|desktop\/resources\/bridge))\/scripts\/vibe-hook\.mjs(?=["'\s]|$)/.test(command);
}

function cleanJson(source: string, claude: boolean): string {
	const data = JSON.parse(source);
	if (!data || typeof data !== 'object' || !data.hooks || typeof data.hooks !== 'object') return source;
	let changed = false;
	for (const [event, entries] of Object.entries(data.hooks)) {
		if (!Array.isArray(entries)) continue;
		const next = entries.flatMap((entry) => {
			if (claude && Array.isArray(entry?.hooks)) {
				const hooks = entry.hooks.filter((hook: { command?: unknown }) => !ownedCommand(hook?.command));
				if (hooks.length === entry.hooks.length) return [entry];
				changed = true;
				return hooks.length ? [{ ...entry, hooks }] : [];
			}
			if (!claude && ownedCommand(entry?.command)) { changed = true; return []; }
			return [entry];
		});
		if (next.length) data.hooks[event] = next;
		else if (entries.length) delete data.hooks[event];
	}
	if (!changed) return source;
	if (Object.keys(data.hooks).length === 0) delete data.hooks;
	return `${JSON.stringify(data, null, 2)}\n`;
}

function cleanRewrittenToml(source: string): string {
	// Codex can reserialize config.toml and discard installer markers. Preserve
	// unrelated text while removing only commands whose script path we own.
	const expected = TOML.parse(source) as any;
	for (const [event, entries] of Object.entries(expected.hooks ?? {})) {
		if (!Array.isArray(entries)) continue;
		const next = entries.flatMap((entry) => {
			if (!Array.isArray(entry.hooks)) return [entry];
			const hooks = entry.hooks.filter((hook: { command?: unknown }) => !ownedCommand(hook.command));
			if (hooks.length === entry.hooks.length) return [entry];
			return hooks.length ? [{ ...entry, hooks }] : [];
		});
		if (next.length) expected.hooks[event] = next;
		else delete expected.hooks[event];
	}
	const sections = source.split(/(?=^\[)/m);
	const output: string[] = [];
	for (let index = 0; index < sections.length; index++) {
		const event = sections[index].match(/^\[\[hooks\.([A-Za-z_][A-Za-z0-9_]*)\]\]/)?.[1];
		if (!event) { output.push(sections[index]); continue; }
		const parent = sections[index];
		const children: string[] = [];
		while (sections[index + 1]?.startsWith(`[[hooks.${event}.hooks]]`)) children.push(sections[++index]);
		const parsed = TOML.parse(parent + children.join('')) as any;
		const hooks = parsed.hooks?.[event]?.[0]?.hooks;
		if (!Array.isArray(hooks) || hooks.length !== children.length) {
			output.push(parent, ...children);
			continue;
		}
		const keep = children.filter((_, i) => !ownedCommand(hooks[i].command));
		if (keep.length || !children.length) output.push(parent, ...keep);
	}
	const next = output.join('');
	const actual = TOML.parse(next) as any;
	for (const data of [expected, actual]) {
		if (data.hooks && Object.keys(data.hooks).length === 0) delete data.hooks;
	}
	// Reject unusual TOML layouts rather than accidentally modifying user data.
	if (!isDeepStrictEqual(actual, expected)) throw new Error('Unsupported hook table layout');
	return next;
}

function cleanToml(source: string): string {
	TOML.parse(source); // Do not edit malformed user configuration.
	const next = source.replace(/^# >>> vibe-hook \(gateai-aicp\) >>>\r?\n[\s\S]*?^# <<< vibe-hook \(gateai-aicp\) <<<[^\S\r\n]*(?:\r?\n|$)/gm, (block) => {
		const parsed = TOML.parse(block) as unknown as { hooks?: Record<string, { hooks?: { command?: unknown }[] }[]> };
		if (Object.keys(parsed).some((key) => key !== 'hooks')) return block;
		const commands = Object.values(parsed.hooks ?? {}).flatMap((entries) => entries.flatMap((entry) => entry.hooks ?? []));
		return commands.length > 0 && commands.every((hook) => ownedCommand(hook.command)) ? '' : block;
	});
	TOML.parse(next);
	// codex_hooks is shared with other integrations; leave it and all unowned text intact.
	return cleanRewrittenToml(next);
}

/** Upgrade migration: each file succeeds independently; unchanged/missing files are untouched. */
export function cleanupRetiredBridgeHooks(home: string): BridgeHookCleanupResult[] {
	const results: BridgeHookCleanupResult[] = [];
	for (const [relative, clean] of [
		['.claude/settings.json', (s: string) => cleanJson(s, true)],
		['.codex/config.toml', cleanToml],
		['.cursor/hooks.json', (s: string) => cleanJson(s, false)],
	] as const) {
		const file = join(home, relative);
		if (!existsSync(file)) continue;
		const temporary = `${file}.${randomUUID()}.tmp`;
		try {
			const stat = lstatSync(file);
			if (!stat.isFile()) throw new Error('配置不是普通文件，保留原文件');
			const source = readFileSync(file, 'utf8');
			const next = clean(source);
			if (next === source) continue;
			const backup = `${file}.pre-bridge-retirement.bak`;
			if (!existsSync(backup)) writeFileSync(backup, source, { flag: 'wx', mode: stat.mode & 0o777 });
			else if (!lstatSync(backup).isFile()) throw new Error('备份路径不是普通文件');
			writeFileSync(temporary, next, { flag: 'wx', mode: stat.mode & 0o777 });
			if (readFileSync(file, 'utf8') !== source) throw new Error('配置已被其他进程修改，下次重试');
			renameSync(temporary, file);
			results.push({ file, status: 'cleaned' });
		} catch (error) {
			// Parser messages can contain user configuration; do not log their contents.
			results.push({ file, status: 'error', error: error instanceof Error ? error.name : 'Error' });
		} finally {
			rmSync(temporary, { force: true });
		}
	}
	return results;
}
