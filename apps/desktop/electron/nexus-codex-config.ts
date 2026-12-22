import { readFileSync, writeFileSync } from 'node:fs';

const NEXUS_MCP_TARGET = ['mcp_servers', 'nexus'] as const;

interface CodexNexusTomlOptions {
	url: string;
	bearerToken: string;
	xApiKey: string;
}

interface SyncCodexNexusConfigFilesOptions {
	configPath: string;
	url: string;
	bearerRaw: string;
	xApiKey: string;
}

interface SanitizeCodexNexusConfigFileOptions {
	configPath: string;
}

export interface CodexNexusDedupeStats {
	/** Number of [mcp_servers.nexus*] table blocks removed during strip. */
	removedTableCount: number;
	/** Number of inline `nexus = …` lines removed under bare [mcp_servers]. */
	removedInlineCount: number;
	/** True when more than one nexus root table / inline existed before strip. */
	hadDuplicates: boolean;
	/** Nexus root tables ([mcp_servers.nexus]) found before strip. */
	rootTableCountBefore: number;
	/** Duplicate [plugins.*] table blocks removed (kept last). */
	pluginsRemovedTableCount: number;
	/** Inline plugin keys removed under [plugins] due to table/inline redefine. */
	pluginsRemovedInlineCount: number;
	/** True when any plugins redefine/dupe was cleaned. */
	pluginsHadRedefines: boolean;
}

interface TableRange {
	start: number;
	end: number;
	parts: string[];
}

interface Header {
	lineIndex: number;
	parts: string[];
}

/**
 * Upsert `[mcp_servers.nexus]` with surgical line edits only.
 *
 * Install-time dedupe pipeline:
 *   1) dedupe plugins redefine (inline vs table, duplicate tables → keep last)
 *   2) strip every existing nexus MCP form (tables + inline)
 *   3) append exactly one fresh nexus block (streamable_http: http_headers only)
 *   4) assert no duplicate nexus tables remain / no bearer_token field
 *
 * Never whole-file TOML.parse/stringify.
 *
 * Codex streamable_http rejects top-level `bearer_token` on MCP HTTP servers;
 * auth must be `http_headers.Authorization = "Bearer …"`.
 */
export function upsertCodexNexusToml(src: string, options: CodexNexusTomlOptions): string {
	const { text: withoutPluginRedefines } = dedupePluginsToml(src);
	const { text: cleaned } = stripCodexNexusMcpConfig(withoutPluginRedefines);
	const block = formatCodexNexusTomlBlock(options);
	const base = cleaned.replace(/\s*$/, '');
	const next = !base
		? finalizeLines(block.split('\n'))
		: finalizeLines(`${base}\n\n${block}`.split('\n'));

	assertSingleNexusMcpBlock(next);
	assertNoBearerTokenField(next);
	return next;
}

export function hasDuplicateCodexNexusConfig(src: string): boolean {
	const counts = new Map<string, number>();
	for (const header of collectHeaders(src.split('\n'))) {
		if (!isNexusMcpTable(header.parts)) continue;
		const key = header.parts.map(unquoteTomlKey).join('.');
		counts.set(key, (counts.get(key) ?? 0) + 1);
		if ((counts.get(key) ?? 0) > 1) return true;
	}
	return countNexusRootTables(src) > 1;
}

/**
 * Startup / light cleanup:
 * - collapse duplicate nexus MCP tables to the last coherent tree
 * - remove plugins redefine pairs (duplicate tables + conflicting inlines)
 * - migrate legacy `bearer_token` → `http_headers.Authorization` (streamable_http)
 */
export function sanitizeCodexNexusToml(src: string): string {
	const { text: pluginsClean } = dedupePluginsToml(src);
	const lines = pluginsClean.split('\n');
	const analysis = analyzeNexusMcp(lines);
	let next: string;
	if (!analysis.hadDuplicates && analysis.rootTableCount <= 1 && analysis.inlineCount <= 1) {
		next = finalizeLines(lines);
	} else {
		const keep = extractLastNexusTreeLines(lines);
		const { text: stripped } = stripCodexNexusMcpConfig(pluginsClean);
		if (keep.length === 0) {
			next = stripped;
		} else {
			const base = stripped.replace(/\s*$/, '');
			next = finalizeLines(`${base}\n\n${keep.join('\n')}`.split('\n'));
		}
	}
	return migrateBearerTokenToHttpHeaders(next);
}

export function syncCodexNexusConfigFiles(options: SyncCodexNexusConfigFilesOptions): {
	changed: boolean;
	stats: CodexNexusDedupeStats;
} {
	const existingConfig = readExistingTextFile(options.configPath);
	const { text: pluginsClean, stats: pluginStats } = dedupePluginsToml(existingConfig);
	const { text: stripped, stats: nexusStats } = stripCodexNexusMcpConfig(pluginsClean);
	const nextConfig = upsertCodexNexusToml(stripped, {
		url: options.url,
		bearerToken: options.bearerRaw,
		xApiKey: options.xApiKey,
	});
	// upsert re-runs plugins dedupe + strip (idempotent) so result is consistent.

	writeFileSync(options.configPath, nextConfig, { mode: 0o600 });
	return {
		changed: true,
		stats: {
			...nexusStats,
			pluginsRemovedTableCount: pluginStats.removedTableCount,
			pluginsRemovedInlineCount: pluginStats.removedInlineCount,
			pluginsHadRedefines: pluginStats.hadRedefines,
		},
	};
}

export function sanitizeCodexNexusConfigFile(options: SanitizeCodexNexusConfigFileOptions): { changed: boolean } {
	const existingConfig = readExistingTextFile(options.configPath);
	const nextConfig = sanitizeCodexNexusToml(existingConfig);
	if (nextConfig === existingConfig) return { changed: false };
	writeFileSync(options.configPath, nextConfig, { mode: 0o600 });
	return { changed: true };
}

/** Remove all nexus MCP config forms; used by install and tests. */
export function stripCodexNexusMcpConfig(src: string): { text: string; stats: Omit<CodexNexusDedupeStats, 'pluginsRemovedTableCount' | 'pluginsRemovedInlineCount' | 'pluginsHadRedefines'> } {
	const lines = src.split('\n');
	const analysis = analyzeNexusMcp(lines);
	const skip = new Set<number>();

	for (const range of analysis.tableRanges) {
		for (let i = range.start; i < range.end; i++) skip.add(i);
	}
	for (const lineIndex of analysis.inlineLineIndexes) {
		skip.add(lineIndex);
	}

	const text = skip.size === 0
		? finalizeLines(lines)
		: finalizeLines(lines.filter((_, index) => !skip.has(index)));

	return {
		text,
		stats: {
			removedTableCount: analysis.tableRanges.length,
			removedInlineCount: analysis.inlineLineIndexes.length,
			hadDuplicates: analysis.hadDuplicates,
			rootTableCountBefore: analysis.rootTableCount,
		},
	};
}

/**
 * Fix TOML "Can't redefine existing key" under plugins:
 * 1) duplicate [plugins.xxx] / [plugins."xxx"] tables → keep last
 * 2) bare [plugins] inline key that also exists as a child table → drop inline (table wins)
 * 3) duplicate inline keys inside bare [plugins] → keep last assignment
 */
export function dedupePluginsToml(src: string): {
	text: string;
	stats: { removedTableCount: number; removedInlineCount: number; hadRedefines: boolean };
} {
	const lines = src.split('\n');
	const headers = collectHeaders(lines);
	const ranges = toRanges(headers, lines.length);
	const skip = new Set<number>();

	// --- 1) duplicate plugins.* tables: keep last occurrence of each full path ---
	const pluginTableRanges = ranges.filter((r) => isPluginsChildTable(r.parts));
	const seenTableKeys = new Set<string>();
	let removedTableCount = 0;
	for (let i = pluginTableRanges.length - 1; i >= 0; i--) {
		const range = pluginTableRanges[i];
		const key = range.parts.map(unquoteTomlKey).join('.');
		if (!seenTableKeys.has(key)) {
			seenTableKeys.add(key);
			continue;
		}
		removedTableCount++;
		for (let lineIndex = range.start; lineIndex < range.end; lineIndex++) skip.add(lineIndex);
	}

	// Keys that still have a table form (not skipped)
	const pluginKeysWithTable = new Set<string>();
	for (const range of pluginTableRanges) {
		if (skip.has(range.start)) continue;
		// parts: ['plugins', key, ...]; redefine usually on second segment
		if (range.parts.length >= 2) {
			pluginKeysWithTable.add(unquoteTomlKey(range.parts[1]));
		}
	}

	// --- 2 & 3) bare [plugins] inlines ---
	let removedInlineCount = 0;
	for (let h = 0; h < headers.length; h++) {
		const header = headers[h];
		if (header.parts.length !== 1 || unquoteTomlKey(header.parts[0]) !== 'plugins') continue;
		if (skip.has(header.lineIndex)) continue;

		const end = h + 1 < headers.length ? headers[h + 1].lineIndex : lines.length;
		// Walk bottom-up so "keep last" for duplicate inlines is natural
		const seenInlineKeys = new Set<string>();
		for (let i = end - 1; i > header.lineIndex; i--) {
			if (skip.has(i)) continue;
			const key = parseInlineKeyName(lines[i]);
			if (!key) continue;

			// Conflicting table form wins over any inline
			if (pluginKeysWithTable.has(key)) {
				skip.add(i);
				removedInlineCount++;
				continue;
			}
			// Duplicate inlines: keep last only
			if (seenInlineKeys.has(key)) {
				skip.add(i);
				removedInlineCount++;
				continue;
			}
			seenInlineKeys.add(key);
		}
	}

	const text = skip.size === 0
		? finalizeLines(lines)
		: finalizeLines(lines.filter((_, index) => !skip.has(index)));

	return {
		text,
		stats: {
			removedTableCount,
			removedInlineCount,
			hadRedefines: removedTableCount > 0 || removedInlineCount > 0,
		},
	};
}

function analyzeNexusMcp(lines: string[]): {
	tableRanges: TableRange[];
	inlineLineIndexes: number[];
	rootTableCount: number;
	inlineCount: number;
	hadDuplicates: boolean;
} {
	const headers = collectHeaders(lines);
	const ranges = toRanges(headers, lines.length);
	const tableRanges = ranges.filter((range) => isNexusMcpTable(range.parts));
	const inlineLineIndexes: number[] = [];

	for (let h = 0; h < headers.length; h++) {
		const header = headers[h];
		if (header.parts.length !== 1 || unquoteTomlKey(header.parts[0]) !== 'mcp_servers') continue;
		const end = h + 1 < headers.length ? headers[h + 1].lineIndex : lines.length;
		for (let i = header.lineIndex + 1; i < end; i++) {
			if (isInlineKeyAssignment(lines[i], 'nexus')) inlineLineIndexes.push(i);
		}
	}

	const keyCounts = new Map<string, number>();
	for (const range of tableRanges) {
		const key = range.parts.map(unquoteTomlKey).join('.');
		keyCounts.set(key, (keyCounts.get(key) ?? 0) + 1);
	}
	const rootTableCount = tableRanges.filter((r) => isExactNexusRoot(r.parts)).length;
	const hadDuplicates =
		rootTableCount > 1
		|| inlineLineIndexes.length > 1
		|| [...keyCounts.values()].some((n) => n > 1)
		|| (rootTableCount >= 1 && inlineLineIndexes.length >= 1);

	return {
		tableRanges,
		inlineLineIndexes,
		rootTableCount,
		inlineCount: inlineLineIndexes.length,
		hadDuplicates,
	};
}

function extractLastNexusTreeLines(lines: string[]): string[] {
	const headers = collectHeaders(lines);
	const ranges = toRanges(headers, lines.length).filter((r) => isNexusMcpTable(r.parts));
	if (ranges.length === 0) return [];

	let lastRoot = -1;
	for (let i = 0; i < ranges.length; i++) {
		if (isExactNexusRoot(ranges[i].parts)) lastRoot = i;
	}

	const startFrom = lastRoot >= 0 ? ranges[lastRoot].start : ranges[ranges.length - 1].start;
	const keep = new Set<number>();
	for (const range of ranges) {
		if (range.start < startFrom) continue;
		for (let i = range.start; i < range.end; i++) keep.add(i);
	}

	const out: string[] = [];
	for (let i = 0; i < lines.length; i++) {
		if (keep.has(i)) out.push(lines[i]);
	}
	while (out.length > 0 && out[out.length - 1].trim() === '') out.pop();
	return out;
}

/**
 * Codex streamable_http MCP block — auth only via http_headers.
 * Do NOT emit top-level `bearer_token` (rejected by Codex config loader).
 */
function formatCodexNexusTomlBlock(options: CodexNexusTomlOptions): string {
	const token = options.bearerToken.replace(/^Bearer\s+/i, '').trim();
	const authValue = token ? `Bearer ${token}` : '';
	const lines = [
		'[mcp_servers.nexus]',
		`url = ${tomlDoubleQuoted(options.url)}`,
		'enabled = true',
		'# streamable_http: auth via http_headers only (no bearer_token field)',
		'',
		'[mcp_servers.nexus.http_headers]',
	];
	if (authValue) {
		lines.push(`Authorization = ${tomlDoubleQuoted(authValue)}`);
	}
	if (options.xApiKey) {
		lines.push(`x-api-key = ${tomlDoubleQuoted(options.xApiKey)}`);
	}
	lines.push('');
	return lines.join('\n');
}

/**
 * Migrate legacy Codex nexus MCP auth to streamable_http shape:
 * - drop top-level `bearer_token` / `bearer_token_env_var` (rejected by Codex)
 * - fold into `[mcp_servers.nexus.http_headers] Authorization = "Bearer …"`
 * - rename leftover `env_http_headers` → keep keys under `http_headers`
 */
export function migrateBearerTokenToHttpHeaders(src: string): string {
	// Only when legacy bearer fields exist (streamable_http reject).
	// Pure env_http_headers dedupe is handled by sanitize collapse — do not strip those alone.
	const needsMigrate =
		/^\s*bearer_token\s*=/m.test(src)
		|| /^\s*bearer_token_env_var\s*=/m.test(src);
	if (!needsMigrate) return src;

	const lines = src.split('\n');
	const headers = collectHeaders(lines);
	const ranges = toRanges(headers, lines.length);

	let bearerRaw: string | null = null;
	let xApiKey: string | null = null;
	const skip = new Set<number>();

	const quotedString = (line: string): string | null => {
		const m = line.match(/=\s*(?:"([^"]*)"|'([^']*)')\s*$/);
		if (!m) return null;
		return (m[1] ?? m[2] ?? '').trim();
	};

	for (const range of ranges) {
		// nexus root: harvest bearer_token*, drop those lines
		if (isExactNexusRoot(range.parts)) {
			for (let i = range.start + 1; i < range.end; i++) {
				const line = lines[i];
				if (/^\s*bearer_token\s*=/.test(line)) {
					bearerRaw = quotedString(line) ?? bearerRaw;
					skip.add(i);
					continue;
				}
				if (/^\s*bearer_token_env_var\s*=/.test(line)) {
					skip.add(i);
				}
			}
			continue;
		}

		// http_headers / env_http_headers under nexus
		if (
			range.parts.length >= 3
			&& unquoteTomlKey(range.parts[0]) === 'mcp_servers'
			&& unquoteTomlKey(range.parts[1]) === 'nexus'
		) {
			const third = unquoteTomlKey(range.parts[2]);
			if (third === 'env_http_headers' || third === 'http_headers') {
				for (let i = range.start + 1; i < range.end; i++) {
					const line = lines[i];
					if (/^\s*x-api-key\s*=/i.test(line)) {
						const v = quotedString(line);
						// only keep concrete keys, not env var names like NEXUS_MCP_X_API_KEY
						if (v && !v.startsWith('NEXUS_MCP_')) xApiKey = v;
					}
					if (/^\s*Authorization\s*=/i.test(line)) {
						const v = quotedString(line);
						if (v) bearerRaw = v.replace(/^Bearer\s+/i, '').trim() || bearerRaw;
					}
				}
				if (third === 'env_http_headers') {
					for (let i = range.start; i < range.end; i++) skip.add(i);
				}
			}
		}
	}

	// Drop Authorization/x-api-key from remaining http_headers so we rewrite cleanly
	const headers2 = collectHeaders(lines);
	const ranges2 = toRanges(headers2, lines.length);
	for (const range of ranges2) {
		if (
			range.parts.length === 3
			&& unquoteTomlKey(range.parts[0]) === 'mcp_servers'
			&& unquoteTomlKey(range.parts[1]) === 'nexus'
			&& unquoteTomlKey(range.parts[2]) === 'http_headers'
		) {
			for (let i = range.start + 1; i < range.end; i++) {
				if (/^\s*(Authorization|x-api-key)\s*=/i.test(lines[i])) {
					// keep non-env x-api-key already captured; drop line for rewrite
					const line = lines[i];
					if (/^\s*x-api-key\s*=/i.test(line)) {
						const v = quotedString(line);
						if (v && !v.startsWith('NEXUS_MCP_')) xApiKey = v;
					}
					if (/^\s*Authorization\s*=/i.test(line)) {
						const v = quotedString(line);
						if (v) bearerRaw = v.replace(/^Bearer\s+/i, '').trim() || bearerRaw;
					}
					// only rewrite if we have something to put back
					if (bearerRaw || xApiKey) skip.add(i);
				}
			}
		}
	}

	let nextLines = lines.filter((_, i) => !skip.has(i));

	// Ensure [mcp_servers.nexus.http_headers] exists with migrated keys
	const hasConcreteAuth = Boolean(bearerRaw && !bearerRaw.startsWith('NEXUS_MCP_'));
	const hasConcreteKey = Boolean(xApiKey);
	if (!hasConcreteAuth && !hasConcreteKey) {
		return finalizeLines(nextLines);
	}

	const authLine = hasConcreteAuth
		? `Authorization = ${tomlDoubleQuoted(`Bearer ${bearerRaw!.replace(/^Bearer\s+/i, '').trim()}`)}`
		: null;
	const keyLine = hasConcreteKey ? `x-api-key = ${tomlDoubleQuoted(xApiKey!)}` : null;

	const headers3 = collectHeaders(nextLines);
	const ranges3 = toRanges(headers3, nextLines.length);
	const httpRange = ranges3.find(
		(r) =>
			r.parts.length === 3
			&& unquoteTomlKey(r.parts[0]) === 'mcp_servers'
			&& unquoteTomlKey(r.parts[1]) === 'nexus'
			&& unquoteTomlKey(r.parts[2]) === 'http_headers',
	);

	const inject = [authLine, keyLine].filter((x): x is string => Boolean(x));
	if (httpRange) {
		nextLines = [
			...nextLines.slice(0, httpRange.start + 1),
			...inject,
			...nextLines.slice(httpRange.start + 1),
		];
	} else {
		const roots = ranges3.filter((r) => isExactNexusRoot(r.parts));
		const lastRoot = roots[roots.length - 1];
		if (lastRoot) {
			nextLines = [
				...nextLines.slice(0, lastRoot.end),
				'',
				'[mcp_servers.nexus.http_headers]',
				...inject,
				...nextLines.slice(lastRoot.end),
			];
		}
	}

	return finalizeLines(nextLines);
}

function assertSingleNexusMcpBlock(src: string): void {
	const roots = countNexusRootTables(src);
	if (roots !== 1) {
		throw new Error(`codex nexus dedupe failed: expected 1 [mcp_servers.nexus], found ${roots}`);
	}
	if (hasDuplicateCodexNexusConfig(src)) {
		throw new Error('codex nexus dedupe failed: duplicate mcp_servers.nexus* tables remain');
	}
	const headers = (src.match(/\[mcp_servers\.nexus\.http_headers\]/g) ?? []).length;
	if (headers !== 1) {
		throw new Error(`codex nexus dedupe failed: expected 1 http_headers table, found ${headers}`);
	}
	assertNoBearerTokenField(src);
}

function assertNoBearerTokenField(src: string): void {
	// Top-level assignment only (not comments)
	if (/^\s*bearer_token\s*=/m.test(src)) {
		throw new Error(
			'codex nexus config must not use bearer_token (streamable_http rejects it; use http_headers.Authorization)',
		);
	}
}

function countNexusRootTables(src: string): number {
	let n = 0;
	for (const header of collectHeaders(src.split('\n'))) {
		if (isExactNexusRoot(header.parts)) n++;
	}
	return n;
}

function tomlDoubleQuoted(value: string): string {
	return `"${value
		.replace(/\\/g, '\\\\')
		.replace(/"/g, '\\"')
		.replace(/\t/g, '\\t')
		.replace(/\n/g, '\\n')
		.replace(/\r/g, '\\r')}"`;
}

function isInlineKeyAssignment(line: string, key: string): boolean {
	const escaped = key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
	return new RegExp(`^\\s*(?:${escaped}|"${escaped}"|'${escaped}')\\s*=`).test(line);
}

/** Parse key from `key = …` / `"key" = …` / `'key' = …`. */
function parseInlineKeyName(line: string): string | null {
	const m = line.match(/^\s*(?:([A-Za-z0-9_-]+)|"([^"]+)"|'([^']+)')\s*=/);
	if (!m) return null;
	return m[1] ?? m[2] ?? m[3] ?? null;
}

function collectHeaders(lines: string[]): Header[] {
	const headers: Header[] = [];
	for (let i = 0; i < lines.length; i++) {
		const parts = parseTomlTableHeader(lines[i]);
		if (parts) headers.push({ lineIndex: i, parts });
	}
	return headers;
}

function toRanges(headers: Header[], lineCount: number): TableRange[] {
	return headers.map((header, index) => ({
		start: header.lineIndex,
		end: index + 1 < headers.length ? headers[index + 1].lineIndex : lineCount,
		parts: header.parts,
	}));
}

function parseTomlTableHeader(line: string): string[] | null {
	const match = line.match(/^\s*\[([^\[\]]+)\]\s*$/);
	if (!match) return null;
	return splitTomlHeaderParts(match[1]);
}

function splitTomlHeaderParts(raw: string): string[] {
	const parts: string[] = [];
	let buf = '';
	let quote: '"' | "'" | null = null;
	for (let i = 0; i < raw.length; i++) {
		const ch = raw[i];
		if (quote) {
			buf += ch;
			if (ch === quote) quote = null;
			continue;
		}
		if (ch === '"' || ch === "'") {
			quote = ch;
			buf += ch;
			continue;
		}
		if (ch === '.') {
			const part = unquoteTomlKey(buf.trim());
			if (part) parts.push(part);
			buf = '';
			continue;
		}
		buf += ch;
	}
	const last = unquoteTomlKey(buf.trim());
	if (last) parts.push(last);
	return parts;
}

function unquoteTomlKey(part: string): string {
	const t = part.trim();
	if (t.length >= 2) {
		const a = t[0];
		const b = t[t.length - 1];
		if ((a === '"' && b === '"') || (a === "'" && b === "'")) {
			return t.slice(1, -1);
		}
	}
	return t;
}

function isNexusMcpTable(parts: string[]): boolean {
	return isTargetOrChildTable(parts, NEXUS_MCP_TARGET);
}

/** [plugins.xxx] or deeper — not the bare [plugins] parent. */
function isPluginsChildTable(parts: string[]): boolean {
	return parts.length >= 2 && unquoteTomlKey(parts[0]) === 'plugins';
}

function isExactNexusRoot(parts: string[]): boolean {
	return parts.length === 2
		&& unquoteTomlKey(parts[0]) === 'mcp_servers'
		&& unquoteTomlKey(parts[1]) === 'nexus';
}

function isTargetOrChildTable(parts: string[], targetParts: readonly string[]): boolean {
	if (parts.length < targetParts.length) return false;
	return targetParts.every((part, index) => unquoteTomlKey(parts[index]) === unquoteTomlKey(part));
}

function finalizeLines(lines: string[]): string {
	return lines.join('\n').replace(/\n{3,}/g, '\n\n').replace(/\s*$/, '\n');
}

function readExistingTextFile(path: string): string {
	try { return readFileSync(path, 'utf8'); } catch { return ''; }
}
