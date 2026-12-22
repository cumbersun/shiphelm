import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import TOML from '@iarna/toml';

import {
    dedupePluginsToml,
    hasDuplicateCodexNexusConfig,
    sanitizeCodexNexusToml,
    stripCodexNexusMcpConfig,
    syncCodexNexusConfigFiles,
    upsertCodexNexusToml,
} from './nexus-codex-config.ts';

test('upsertCodexNexusToml writes Authorization header and x-api-key (no bearer_token field)', () => {
    const src = [
        '[mcp_servers.nexus]',
        'url = "https://old.example/mcp"',
        'enabled = true',
        'bearer_token_env_var = "NEXUS_MCP_BEARER_TOKEN"',
        '',
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
        '[other]',
        'value = "keep"',
        '',
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
    ].join('\n');

    const next = upsertCodexNexusToml(src, {
        url: 'https://new.example/mcp',
        bearerToken: 'bearer-token',
        xApiKey: 'api-key',
    });

    assert.equal((next.match(/\[mcp_servers\.nexus\.http_headers\]/g) ?? []).length, 1);
    assert.equal((next.match(/x-api-key = "api-key"/g) ?? []).length, 1);
    assert.match(next, /\[other\]\nvalue = "keep"/);
    assert.match(next, /\[mcp_servers\.nexus\]\nurl = "https:\/\/new\.example\/mcp"/);
    assert.match(next, /Authorization = "Bearer bearer-token"/);
    assert.equal(/^\s*bearer_token\s*=/m.test(next), false);

    const parsed = TOML.parse(next) as {
        other?: { value?: string };
        mcp_servers?: {
            nexus?: {
                url?: string;
                enabled?: boolean;
                bearer_token?: string;
                http_headers?: { 'x-api-key'?: string; Authorization?: string };
            };
        };
    };
    assert.equal(parsed.other?.value, 'keep');
    assert.equal(parsed.mcp_servers?.nexus?.url, 'https://new.example/mcp');
    assert.equal(parsed.mcp_servers?.nexus?.enabled, true);
    assert.equal(parsed.mcp_servers?.nexus?.bearer_token, undefined);
    assert.equal(parsed.mcp_servers?.nexus?.http_headers?.Authorization, 'Bearer bearer-token');
    assert.equal(parsed.mcp_servers?.nexus?.http_headers?.['x-api-key'], 'api-key');
});

test('hasDuplicateCodexNexusConfig detects duplicate nexus subtables', () => {
    const src = [
        '[mcp_servers.nexus]',
        'url = "https://new.example/mcp"',
        'enabled = true',
        'bearer_token_env_var = "NEXUS_MCP_BEARER_TOKEN"',
        '',
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
    ].join('\n');

    assert.equal(hasDuplicateCodexNexusConfig(src), true);
    assert.equal(hasDuplicateCodexNexusConfig(upsertCodexNexusToml(src, {
        url: 'https://new.example/mcp',
        bearerToken: 'bearer-token',
        xApiKey: 'api-key',
    })), false);
});

test('sanitizeCodexNexusToml collapses duplicate nexus child tables without server config', () => {
    const src = [
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
        '[desktop]',
        'ambient-suggestions-enabled = false',
        '',
    ].join('\n');

    const next = sanitizeCodexNexusToml(src);
    assert.equal((next.match(/\[mcp_servers\.nexus\.env_http_headers\]/g) ?? []).length, 1);
    assert.equal((next.match(/x-api-key = "NEXUS_MCP_X_API_KEY"/g) ?? []).length, 1);
    assert.match(next, /\[desktop\]\nambient-suggestions-enabled = false/);
    assert.equal(hasDuplicateCodexNexusConfig(next), false);
});

test('sanitizeCodexNexusToml keeps the last nexus header block when stale duplicates appear earlier', () => {
    const src = [
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
        '[desktop]',
        'ambient-suggestions-enabled = false',
        '',
        '[mcp_servers.nexus]',
        'url = "https://nexus-wiki-test.gateio.tech/mcp"',
        'enabled = true',
        'bearer_token_env_var = "NEXUS_MCP_BEARER_TOKEN"',
        '',
        '[mcp_servers.nexus.env_http_headers]',
        'x-api-key = "NEXUS_MCP_X_API_KEY"',
        '',
    ].join('\n');

    const next = sanitizeCodexNexusToml(src);
    // env_http_headers collapsed / migrated; root block kept
    assert.equal((next.match(/\[mcp_servers\.nexus\]/g) ?? []).length, 1);
    assert.equal((next.match(/\[mcp_servers\.nexus\.env_http_headers\]/g) ?? []).length, 0);
    assert.match(next, /\[desktop\]\nambient-suggestions-enabled = false/);
    assert.match(next, /\[mcp_servers\.nexus\]\nurl = "https:\/\/nexus-wiki-test\.gateio\.tech\/mcp"/);
    assert.equal(/^\s*bearer_token(_env_var)?\s*=/m.test(next), false);
});

test('syncCodexNexusConfigFiles rewrites temp config.toml with inline secrets', () => {
    const dir = mkdtempSync(join(tmpdir(), 'aicp-nexus-codex-'));
    try {
        const configPath = join(dir, 'config.toml');

        writeFileSync(configPath, [
            '[mcp_servers.nexus]',
            'url = "https://new.example/mcp"',
            'enabled = true',
            'bearer_token_env_var = "NEXUS_MCP_BEARER_TOKEN"',
            '',
            '[mcp_servers.nexus.env_http_headers]',
            'x-api-key = "NEXUS_MCP_X_API_KEY"',
            '',
            '[mcp_servers.nexus.env_http_headers]',
            'x-api-key = "NEXUS_MCP_X_API_KEY"',
            '',
        ].join('\n'));
        const result = syncCodexNexusConfigFiles({
            configPath,
            url: 'https://new.example/mcp',
            bearerRaw: 'bearer-token',
            xApiKey: 'api-key',
        });

        assert.equal(result.changed, true);
        const nextConfig = readFileSync(configPath, 'utf8');
        assert.equal(hasDuplicateCodexNexusConfig(nextConfig), false);
        assert.equal((nextConfig.match(/\[mcp_servers\.nexus\.http_headers\]/g) ?? []).length, 1);
        assert.match(nextConfig, /Authorization = "Bearer bearer-token"/);
        assert.match(nextConfig, /x-api-key = "api-key"/);
        assert.equal(/^\s*bearer_token\s*=/m.test(nextConfig), false);
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
});

test('sanitizeCodexNexusToml migrates bearer_token to http_headers.Authorization', () => {
    const src = [
        '[mcp_servers.nexus]',
        'url = "https://nexus-wiki-test.gateio.tech/mcp"',
        'enabled = true',
        'bearer_token = "nxs_ext_legacy"',
        '',
        '[mcp_servers.nexus.http_headers]',
        'x-api-key = "ak_legacy"',
        '',
        '[desktop]',
        'ambient-suggestions-enabled = false',
        '',
    ].join('\n');

    const next = sanitizeCodexNexusToml(src);
    assert.equal(/^\s*bearer_token\s*=/m.test(next), false);
    assert.match(next, /Authorization = "Bearer nxs_ext_legacy"/);
    assert.match(next, /x-api-key = "ak_legacy"/);
    assert.match(next, /\[desktop\]\nambient-suggestions-enabled = false/);
});

test('syncCodexNexusConfigFiles overwrites even when config already matches', () => {
    const dir = mkdtempSync(join(tmpdir(), 'aicp-nexus-codex-'));
    try {
        const configPath = join(dir, 'config.toml');
        const config = upsertCodexNexusToml('', {
            url: 'https://new.example/mcp',
            bearerToken: 'bearer-token',
            xApiKey: 'api-key',
        });
        writeFileSync(configPath, config);

        const result = syncCodexNexusConfigFiles({
            configPath,
            url: 'https://new.example/mcp',
            bearerRaw: 'bearer-token',
            xApiKey: 'api-key',
        });

        assert.equal(result.changed, true);
        assert.equal(readFileSync(configPath, 'utf8'), config);
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
});

test('upsertCodexNexusToml survives whole-file TOML redefine errors outside nexus block', () => {
    // Mimics real Codex configs that @iarna/toml rejects (plugins key redefined),
    // which used to abort the entire MCP install during full-file parse/stringify.
    const src = [
        '[plugins]',
        '"nexus@aimarkt-marketplace" = { enabled = true }',
        '[plugins."nexus@aimarkt-marketplace"]',
        'enabled = true',
        '',
        '[tui.model_availability_nux]',
        "'gpt-5.5' = 4",
        '',
        '[mcp_servers.nexus]',
        'url = "https://old.example/mcp"',
        'enabled = true',
        'bearer_token = "old"',
        '',
        '[mcp_servers.nexus.http_headers]',
        'x-api-key = "old-key"',
        '',
        '[desktop]',
        'ambient-suggestions-enabled = false',
        '',
    ].join('\n');

    assert.throws(() => TOML.parse(src));

    const next = upsertCodexNexusToml(src, {
        url: 'https://new.example/mcp',
        bearerToken: 'bearer-token',
        xApiKey: 'api-key',
    });

    assert.match(next, /\[plugins\]/);
    assert.match(next, /\[plugins\."nexus@aimarkt-marketplace"\]/);
    assert.match(next, /\[tui\.model_availability_nux\]/);
    assert.match(next, /\[desktop\]\nambient-suggestions-enabled = false/);
    assert.equal((next.match(/\[mcp_servers\.nexus\]/g) ?? []).length, 1);
    assert.match(next, /url = "https:\/\/new\.example\/mcp"/);
    assert.match(next, /Authorization = "Bearer bearer-token"/);
    assert.match(next, /x-api-key = "api-key"/);
    assert.equal(next.includes('bearer_token = "old"'), false);
});

test('upsertCodexNexusToml removes quoted headers and inline nexus under [mcp_servers]', () => {
    const src = [
        '[mcp_servers]',
        'nexus = { url = "https://inline.example/mcp", enabled = true }',
        'other = { url = "https://keep.example" }',
        '',
        '[mcp_servers."nexus"]',
        'url = "https://quoted.example/mcp"',
        '',
        '[mcp_servers."nexus".http_headers]',
        'x-api-key = "old"',
        '',
        '[plugins."nexus@aimarkt-marketplace"]',
        'enabled = true',
        '',
    ].join('\n');

    const next = upsertCodexNexusToml(src, {
        url: 'https://new.example/mcp',
        bearerToken: 'bearer-token',
        xApiKey: 'api-key',
    });

    assert.match(next, /\[mcp_servers\]/);
    assert.match(next, /other = \{ url = "https:\/\/keep\.example" \}/);
    assert.equal(next.includes('inline.example'), false);
    assert.equal(next.includes('quoted.example'), false);
    assert.match(next, /\[plugins\."nexus@aimarkt-marketplace"\]\nenabled = true/);
    assert.equal((next.match(/\[mcp_servers\.nexus\]/g) ?? []).length, 1);
    assert.match(next, /Authorization = "Bearer bearer-token"/);
});

test('upsert is idempotent across multiple runs with plugins redefine noise', () => {
    const noise = [
        '[plugins]',
        '"nexus@aimarkt-marketplace" = { enabled = true }',
        '[plugins."nexus@aimarkt-marketplace"]',
        'enabled = true',
        '',
    ].join('\n');

    let next = noise;
    for (let i = 0; i < 3; i++) {
        next = upsertCodexNexusToml(next, {
            url: 'https://new.example/mcp',
            bearerToken: 'bearer-token',
            xApiKey: 'api-key',
        });
    }

    assert.equal((next.match(/\[mcp_servers\.nexus\]/g) ?? []).length, 1);
    assert.equal((next.match(/\[mcp_servers\.nexus\.http_headers\]/g) ?? []).length, 1);
    assert.equal((next.match(/Authorization = "Bearer bearer-token"/g) ?? []).length, 1);
});

test('install strip removes stacked duplicate nexus trees before write', () => {
    const src = [
        '[mcp_servers.nexus]',
        'url = "https://old-1.example/mcp"',
        'bearer_token = "t1"',
        '',
        '[mcp_servers.nexus.http_headers]',
        'x-api-key = "k1"',
        '',
        '[desktop]',
        'x = 1',
        '',
        '[mcp_servers.nexus]',
        'url = "https://old-2.example/mcp"',
        'bearer_token = "t2"',
        '',
        '[mcp_servers.nexus.http_headers]',
        'x-api-key = "k2"',
        '',
        '[mcp_servers.nexus]',
        'url = "https://old-3.example/mcp"',
        'bearer_token = "t3"',
        '',
        '[mcp_servers.nexus.http_headers]',
        'x-api-key = "k3"',
        '',
        '[mcp_servers]',
        'nexus = { url = "https://inline.example/mcp" }',
        'keep = true',
        '',
    ].join('\n');

    assert.equal(hasDuplicateCodexNexusConfig(src), true);

    const { text: stripped, stats } = stripCodexNexusMcpConfig(src);
    assert.equal(stats.rootTableCountBefore, 3);
    assert.equal(stats.removedTableCount, 6); // 3 root + 3 headers
    assert.equal(stats.removedInlineCount, 1);
    assert.equal(stats.hadDuplicates, true);
    assert.equal((stripped.match(/\[mcp_servers\.nexus/g) ?? []).length, 0);
    assert.match(stripped, /\[desktop\]\nx = 1/);
    assert.match(stripped, /\[mcp_servers\]\nkeep = true/);

    const next = upsertCodexNexusToml(src, {
        url: 'https://new.example/mcp',
        bearerToken: 'bearer-token',
        xApiKey: 'api-key',
    });
    assert.equal((next.match(/\[mcp_servers\.nexus\]/g) ?? []).length, 1);
    assert.equal((next.match(/\[mcp_servers\.nexus\.http_headers\]/g) ?? []).length, 1);
    assert.equal(next.includes('old-1.example'), false);
    assert.equal(next.includes('old-3.example'), false);
    assert.equal(next.includes('inline.example'), false);
    assert.match(next, /Authorization = "Bearer bearer-token"/);
});

test('syncCodexNexusConfigFiles reports dedupe stats', () => {
    const dir = mkdtempSync(join(tmpdir(), 'aicp-nexus-codex-'));
    try {
        const configPath = join(dir, 'config.toml');
        writeFileSync(configPath, [
            '[mcp_servers.nexus]',
            'url = "https://a.example/mcp"',
            '',
            '[mcp_servers.nexus]',
            'url = "https://b.example/mcp"',
            '',
        ].join('\n'));

        const result = syncCodexNexusConfigFiles({
            configPath,
            url: 'https://new.example/mcp',
            bearerRaw: 'bearer-token',
            xApiKey: 'api-key',
        });

        assert.equal(result.changed, true);
        assert.equal(result.stats.hadDuplicates, true);
        assert.equal(result.stats.rootTableCountBefore, 2);
        assert.ok(result.stats.removedTableCount >= 2);
        assert.equal(hasDuplicateCodexNexusConfig(readFileSync(configPath, 'utf8')), false);
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
});

test('dedupePluginsToml removes inline+table redefine for same plugin key', () => {
    const src = [
        '[plugins]',
        '"nexus@aimarkt-marketplace" = { enabled = true }',
        '"browser@openai-bundled" = { enabled = true }',
        '',
        '[plugins."nexus@aimarkt-marketplace"]',
        'enabled = true',
        '',
        '[plugins."browser@openai-bundled"]',
        'enabled = true',
        '',
        '[plugins.nexus-plugin]',
        'enabled = true',
        '',
    ].join('\n');

    assert.throws(() => TOML.parse(src));

    const { text, stats } = dedupePluginsToml(src);
    assert.equal(stats.hadRedefines, true);
    assert.ok(stats.removedInlineCount >= 2);
    // table forms kept
    assert.match(text, /\[plugins\."nexus@aimarkt-marketplace"\]\nenabled = true/);
    assert.match(text, /\[plugins\."browser@openai-bundled"\]\nenabled = true/);
    assert.match(text, /\[plugins\.nexus-plugin\]\nenabled = true/);
    // conflicting inlines gone
    assert.equal(text.includes('"nexus@aimarkt-marketplace" = {'), false);
    assert.equal(text.includes('"browser@openai-bundled" = {'), false);
    // should be parseable now
    TOML.parse(text);
});

test('dedupePluginsToml keeps last of duplicate plugin tables', () => {
    const src = [
        '[plugins."nexus@aimarkt-marketplace"]',
        'enabled = false',
        '',
        '[plugins."ray@aimarkt-marketplace"]',
        'enabled = true',
        '',
        '[plugins."nexus@aimarkt-marketplace"]',
        'enabled = true',
        '',
    ].join('\n');

    const { text, stats } = dedupePluginsToml(src);
    assert.equal(stats.removedTableCount, 1);
    assert.equal((text.match(/\[plugins\."nexus@aimarkt-marketplace"\]/g) ?? []).length, 1);
    assert.match(text, /\[plugins\."nexus@aimarkt-marketplace"\]\nenabled = true/);
    assert.match(text, /\[plugins\."ray@aimarkt-marketplace"\]\nenabled = true/);
});

test('install upsert cleans plugins redefine then writes single nexus block', () => {
    const src = [
        '[plugins]',
        '"nexus@aimarkt-marketplace" = { enabled = true }',
        '[plugins."nexus@aimarkt-marketplace"]',
        'enabled = true',
        '',
        '[tui.model_availability_nux]',
        "'gpt-5.5' = 4",
        '',
        '[mcp_servers.nexus]',
        'url = "https://old.example/mcp"',
        '',
        '[mcp_servers.nexus]',
        'url = "https://older.example/mcp"',
        '',
    ].join('\n');

    assert.throws(() => TOML.parse(src));

    const next = upsertCodexNexusToml(src, {
        url: 'https://new.example/mcp',
        bearerToken: 'bearer-token',
        xApiKey: 'api-key',
    });

    // plugins redefine fixed (inline dropped)
    assert.equal(next.includes('"nexus@aimarkt-marketplace" = {'), false);
    assert.match(next, /\[plugins\."nexus@aimarkt-marketplace"\]\nenabled = true/);
    // single nexus mcp
    assert.equal((next.match(/\[mcp_servers\.nexus\]/g) ?? []).length, 1);
    assert.match(next, /Authorization = "Bearer bearer-token"/);
    // remainder still parseable for plugins+nexus sections at least via full parse
    // (tui single-quoted keys are fine for iarna)
    TOML.parse(next);
});
