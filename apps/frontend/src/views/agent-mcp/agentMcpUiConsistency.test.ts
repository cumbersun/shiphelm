import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, it } from 'vitest';

const source = (file: string) => readFileSync(path.resolve(process.cwd(), 'src/views/agent-mcp', file), 'utf8');
const layoutSource = readFileSync(path.resolve(process.cwd(), 'src/views/Layout.tsx'), 'utf8');
const pageSource = source('CodriveMcpPage.tsx');
const createDialogSource = source('CreateCredentialDialog.tsx');
const secretDialogSource = source('OneTimeSecretDialog.tsx');
const clientConfigSource = source('ClientConfigPanel.tsx');
const endpointSource = source('McpEndpointPanel.tsx');
const credentialListSource = source('CredentialList.tsx');
const catalogSource = source('ToolCatalogTab.tsx');
const drawerSource = source('ToolDetailDrawer.tsx');

const moduleSources = [
    pageSource,
    createDialogSource,
    secretDialogSource,
    clientConfigSource,
    endpointSource,
    credentialListSource,
    catalogSource,
    drawerSource,
];

describe('agent MCP UI consistency', () => {
    it('uses the shared capability-page shell and Gate UI navigation', () => {
        assert.match(pageSource, /<PageHeader\s+title="MCP"\s+icon=\{<SidebarMcpIcon \/>\}\s*\/>/);
        assert.match(pageSource, /<div className="flex shrink-0 items-center justify-between gap-4">[\s\S]*?<Tabs[\s\S]*?<\/Tabs>[\s\S]*?<CreateButton[\s\S]*?>\s*创建访问凭证/);
        assert.match(pageSource, /<CreateButton[\s\S]*?h=\{28\}[\s\S]*?>\s*创建访问凭证/);
        assert.doesNotMatch(pageSource, /<CreateButton[\s\S]*?h=\{32\}[\s\S]*?>\s*创建访问凭证/);
        assert.match(layoutSource, /const isAgentMcpRoute = currentPath\.startsWith\('\/agent-mcp'\);/);
        assert.match(layoutSource, /shellContentFlush = [^;]*isAgentMcpRoute/);
        assert.match(pageSource, /<main className="min-h-0 flex-1 overflow-hidden bg-\[var\(--color-bg-primary/);
        assert.match(pageSource, /<section className="flex h-full min-h-0 w-full flex-col overflow-hidden bg-\[var\(--color-bg-primary/);
        assert.match(pageSource, /<section className="flex h-full min-h-0 flex-col gap-5 overflow-hidden rounded-\[16px\] bg-\[var\(--color-bg-primary/);
        assert.doesNotMatch(pageSource, /<section className="flex h-full min-h-0 flex-col gap-5 overflow-hidden rounded-\[16px\][^"\n]*border/);
        assert.match(pageSource, /<Tabs[\s\S]*?type="primary"[\s\S]*?<Tabs\.Tab value="config">接入配置/);
    });

    it('keeps the endpoint address container borderless', () => {
        assert.match(endpointSource, /!loading && !error && endpoint[\s\S]*?<div className="flex flex-wrap items-center gap-3 rounded-\[8px\] bg-\[var\(--color-bg-primary[^"\n]*px-4 py-3">/);
    });

    it('renders each credential name and token prefix on the same row', () => {
        assert.match(credentialListSource, /<div className="flex min-w-\[200px\] flex-1 items-center gap-2 overflow-hidden">[\s\S]*?\{item\.name\}[\s\S]*?\{item\.secret_prefix\}…[\s\S]*?<\/div>/);
        assert.doesNotMatch(credentialListSource, /<div className="flex min-w-\[200px\] flex-1 flex-col/);
    });

    it('places tabs inside the lower content card and only scrolls tab content', () => {
        assert.doesNotMatch(pageSource, /将 Codrive 连接到常用 AI Agent/);
        assert.doesNotMatch(pageSource, /className="border-0 border-b[^"\n]*"/);
        assert.doesNotMatch(pageSource, /list: '[^'\n]*border-b/);
        assert.match(pageSource, /className="shrink-0"/);
        assert.match(pageSource, /<\/CreateButton>\s*<\/div>\s*<div className="min-h-0 flex-1 overflow-y-auto">/);
    });

    it('uses Gate UI and shared primitives throughout the MCP page module', () => {
        for (const source of moduleSources) {
            assert.doesNotMatch(source, /from 'antd'/);
            assert.doesNotMatch(source, /from '@ant-design\/icons'/);
        }
        assert.match(createDialogSource, /<Dialog/);
        assert.match(secretDialogSource, /<Dialog/);
        assert.match(clientConfigSource, /<Tabs[\s\S]*?type="tabsCard"/);
        assert.match(drawerSource, /<DrawerClose/);
    });

    it('keeps tool discovery controls visible while results load or fail', () => {
        assert.doesNotMatch(catalogSource, /if \(loading\) return/);
        assert.doesNotMatch(catalogSource, /if \(error\) \{/);
        assert.match(catalogSource, /<SearchInput[\s\S]*?\{loading \? <ToolListSkeleton/);
        assert.match(catalogSource, /<Alert[\s\S]*?工具目录加载失败/);
    });

    it('uses the shared Gate skeleton instead of handwritten pulse blocks', () => {
        assert.match(catalogSource, /<Skeleton/);
        assert.doesNotMatch(catalogSource, /animate-pulse/);
    });
});
