import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { artifactCandidates, sensitiveArtifact } from './artifactCandidates';
import { ConversationArtifacts } from './ConversationArtifacts';
import { ArtifactUpload } from './ArtifactUpload';
import { GitChanges } from './GitChanges';
import { ArtifactDetail } from './ArtifactDetail';
import { ArtifactTree } from './ArtifactTree';
import type { RunEvent } from './session';
import type { Snapshot } from './session';
import type { RegisteredArtifact } from './artifactRegistry';
import type { ArtifactEvidence } from './artifactCandidates';

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
let registry: RegisteredArtifact[] = [];
function registryResponse(url: string) {
    if (url.includes('/artifacts?')) return { data: { items: registry } };
    if (url.includes('/artifact-runs')) return { data: { items: [] } };
    return undefined;
}
beforeEach(() => {
    registry = []; api.get.mockReset(); api.post.mockReset();
    api.get.mockImplementation(async (url: string) => registryResponse(url) ?? { data: { items: [] } });
    api.post.mockImplementation(async (url: string, body: { items: ArtifactEvidence[] }) => {
        if (url.endsWith('/artifacts/sync')) for (const item of body.items) {
            const file_path = item.raw_path.startsWith('/') ? item.raw_path : `${item.root}/${item.raw_path}`;
            if (!registry.some((row) => row.file_path === file_path)) registry.push({ id: file_path, file_path, gateway_id: 'g', status: 'unpublished', published_at: null, sources: { c: { run_id: item.run_id } } });
        }
        return { data: {} };
    });
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
const workspace = { workspace_ref: 'work', path: '/project', display_name: 'project' };
const directory = { workspace_ref: 'docs', path: '/project/docs', display_name: 'docs' };
const context = { requirementID: 'req', workItemID: 'task', nodeID: 'node', taskTitle: '技术方案', canUpload: true };
test('artifact list replaces its initial skeleton with failure and supports an empty retry result', async () => {
    let finish!: (value: unknown) => void;
    let fail!: (error: Error) => void;
    vi.stubGlobal('fetch', vi.fn(() => new Promise((resolve, reject) => { finish = resolve; fail = reject; })));
    mount(<ConversationArtifacts conversationID="c" workspace={workspace} state={{ messages: [], text: '', busy: false, status: '' }} context={context} onDirectory={vi.fn()} onOpen={vi.fn()} />);
    expect(screen.getByRole('status', { name: '正在加载会话产物' })).toBeTruthy();
    expect(screen.queryByText('当前筛选下暂无产物')).toBeNull();
    await act(async () => { fail(new Error('offline')); });
    expect(screen.queryByRole('status', { name: '正在加载会话产物' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(screen.getByRole('status', { name: '正在加载会话产物' })).toBeTruthy();
    await act(async () => { finish({ ok: true, json: async () => ({ data: directory }) }); });
    await screen.findByText('当前筛选下暂无产物');
});
const event = (seq: number, changes: unknown[], extra = {}): RunEvent => ({ run_id: 'r', seq, name: 'tool_result.completed', data: { tool_name: 'fileChange', call_id: `call-${seq}`, output: JSON.stringify(changes), ...extra } });

test('work item artifacts include different directories; opening reuses an authorized binding', async () => {
    registry = [
        { id: 'a', file_path: '/project/docs/a.md', gateway_id: 'g', status: 'unpublished', published_at: null, sources: { c: { run_id: 'r' } } },
        { id: 'b', file_path: '/other/docs/b.md', gateway_id: 'g', status: 'published', published_at: null, sources: { other: { run_id: 'r2' } } },
    ];
    const local = vi.fn(async (url: string) => ({ ok: true, json: async () => ({ data: url.includes('resolve-bound-file') ? { directory: { workspace_ref: 'other-ref', path: '/other/docs', display_name: 'docs' }, path: 'b.md' } : url.includes('files/content') ? { content: '另一目录文档' } : directory }) }));
    vi.stubGlobal('fetch', local);
    mount(<ConversationArtifacts conversationID="c" workspace={workspace} state={{ messages: [], text: '', busy: false, status: '' }} context={context} gatewayID="g" onDirectory={vi.fn()} onOpen={vi.fn()} />);
    await screen.findByRole('button', { name: 'a.md' });
    fireEvent.click(await screen.findByRole('button', { name: 'b.md' }));
    await screen.findByText('另一目录文档');
    expect(api.get.mock.calls.filter(([url]) => url.includes('/artifacts?')).every(([url]) => !url.includes('directory='))).toBe(true);
    expect(local.mock.calls.some(([url]) => url.includes('workspace_ref=other-ref'))).toBe(true);
    expect(local.mock.calls.some(([url]) => url.includes('/workspaces/bind'))).toBe(false);
});

test('work item registry tabs include other conversations and publication survives later reads', async () => {
    registry = [
        { id: 'a', file_path: '/project/docs/a.md', gateway_id: 'g', status: 'unpublished', published_at: null, sources: { c: { run_id: 'r' } } },
        { id: 'b', file_path: '/project/docs/b.md', gateway_id: 'g', status: 'published', published_at: '2026-10-10T00:00:00Z', sources: { other: { run_id: 'b' } } },
        { id: 'encoded', file_path: '/project/docs/100%.md:12', gateway_id: 'g', status: 'published', published_at: null, sources: { other: { run_id: 'b' } } },
    ];
    vi.stubGlobal('fetch',vi.fn(async (url: string) => ({ ok:true, json:async()=>({data:url.includes('/files/content')?{content:'# A'}:directory}),blob:async()=>new Blob(['# A'],{type:'text/markdown'}) })));
    api.post.mockImplementation(async (url: string, form: FormData) => {
        expect(url).toBe('/api/requirements/req/artifacts');
        expect(form.get('local_artifact_id')).toBe('a');
        registry[0] = { ...registry[0],status:'published',published_at:'2026-10-10T01:00:00Z' };
        return {data:{}};
    });
    mount(<ConversationArtifacts conversationID="c" gatewayID="g" workspace={workspace} state={{messages:[],text:'',busy:false,status:'',runs:[]}} context={context} onDirectory={vi.fn()} onOpen={vi.fn()} />);
    await screen.findByRole('button',{name:'a.md'});expect(screen.getByRole('button',{name:'b.md'})).toBeTruthy();expect(screen.getByRole('button',{name:'100%.md:12'})).toBeTruthy();
    fireEvent.click(screen.getByRole('tab',{name:'本会话'}));expect(screen.queryByRole('button',{name:'b.md'})).toBeNull();
    fireEvent.click(screen.getByRole('tab',{name:'已发布'}));expect(screen.queryByRole('button',{name:'a.md'})).toBeNull();expect(screen.getByRole('button',{name:'b.md'})).toBeTruthy();
    fireEvent.click(screen.getByRole('tab',{name:'未发布'}));fireEvent.click(screen.getByRole('button',{name:'a.md'}));
    await screen.findByRole('heading',{name:'A'});fireEvent.click(screen.getByRole('button',{name:'发布到任务文档'}));
    fireEvent.click(await screen.findByRole('button',{name:'确认上传'}));
    await screen.findByText(/已发布过；本地文件后续修改/);
    fireEvent.click(screen.getByRole('button',{name:'← 返回目录'}));await screen.findByText('当前筛选下暂无产物');
    fireEvent.click(screen.getByRole('tab',{name:'已发布'}));expect(screen.getByRole('button',{name:'a.md'})).toBeTruthy();
    expect(api.post).toHaveBeenCalledTimes(1);
});

test('failed publication does not set published state and foreign device cannot be opened', async () => {
    registry = [
        { id: 'a', file_path: '/project/docs/a.md', gateway_id: 'g', status: 'unpublished', published_at: null, sources: { c: { run_id: 'r' } } },
        { id: 'foreign', file_path: '/project/docs/foreign.md', gateway_id: 'old-g', status: 'unpublished', published_at: null, sources: { c: { run_id: 'r2' } } },
    ];
    vi.stubGlobal('fetch',vi.fn(async (url: string) => ({ ok:true,json:async()=>({data:url.includes('/files/content')?{content:'# A'}:directory}),blob:async()=>new Blob(['# A']) })));
    api.post.mockRejectedValue(new Error('publication failed'));
    mount(<ConversationArtifacts conversationID="c" gatewayID="g" workspace={workspace} state={{messages:[],text:'',busy:false,status:'',runs:[]}} context={context} onDirectory={vi.fn()} onOpen={vi.fn()} />);
    expect((await screen.findByRole('button',{name:'foreign.md'})).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button',{name:'a.md'}));await screen.findByRole('heading',{name:'A'});
    fireEvent.click(screen.getByRole('button',{name:'发布到任务文档'}));fireEvent.click(await screen.findByRole('button',{name:'确认上传'}));
    await waitFor(() => expect(screen.getAllByRole('alert').some((item) => item.textContent?.includes('publication failed'))).toBe(true));expect(screen.getByText('尚未发布到任务文档')).toBeTruthy();
});

test('artifact updates ignore streaming, preserve tree and detail, and expose retry only on failure', async () => {
    let fail = false;
    let release: (() => void) | undefined;
    let delay = false;
    const local = vi.fn(async (url: string) => {
        if (url.includes('/artifacts/directory')) {
            if (delay) await new Promise<void>((resolve) => { release = resolve; });
            if (fail) throw new Error('offline');
        }
        return { ok: true, json: async () => ({ data: url.includes('/files/stat') ? { type: 'file' } : url.includes('/files/content') ? { content: '# Autumn' } : directory }) };
    });
    vi.stubGlobal('fetch', local);
    const base: Snapshot = { messages: [], text: '', busy: false, status: '', runs: [{ id: 'old', status: 'completed', persisted_through_seq: 0, final_text: '[秋天](/project/docs/秋天.md)' }] };
    const client = new QueryClient();
    const ui = (state: Snapshot) => <ThemeProvider><QueryClientProvider client={client}><ConversationArtifacts conversationID="c" workspace={workspace} state={state} context={context} onDirectory={vi.fn()} onOpen={vi.fn()} /></QueryClientProvider></ThemeProvider>;
    const view = mount(<ConversationArtifacts conversationID="c" workspace={workspace} state={base} context={context} onDirectory={vi.fn()} onOpen={vi.fn()} />);
    await screen.findByRole('button', { name: '秋天.md' });
    expect(screen.queryByRole('button', { name: '刷新' })).toBeNull();
    const calls = local.mock.calls.length;
    fireEvent.click(screen.getByRole('button', { name: /docs/ }));
    const running = { id: 'new', status: 'running', persisted_through_seq: 10 };
    view.rerender(ui({ ...base, text: 'stream', runs: [running, ...base.runs!] }));
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(local).toHaveBeenCalledTimes(calls);
    view.rerender(ui({ ...base, text: 'more stream', runs: [{ ...running, persisted_through_seq: 20 }, ...base.runs!] }));
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(local).toHaveBeenCalledTimes(calls);
    delay = true;
    const completed = { ...running, status: 'completed', persisted_through_seq: 0 };
    const done = { ...base, runs: [completed, ...base.runs!] };
    view.rerender(ui(done));
    await waitFor(() => expect(release).toBeTruthy());
    expect(screen.getByRole('button', { name: /docs/ }).getAttribute('aria-expanded')).toBe('false');
    delay = false; release!();
    await waitFor(() => expect(local.mock.calls.length).toBe(calls + 1));
    fireEvent.click(screen.getByRole('button', { name: /docs/ }));
    fireEvent.click(screen.getByRole('button', { name: '秋天.md' }));
    await screen.findByRole('heading', { name: 'Autumn' });
    fail = true;
    view.rerender(ui({ ...done, messages: [{ id: 'late', role: 'assistant', run_id: 'new', content: '[冬天](/project/docs/冬天.md)' }] }));
    await screen.findByRole('alert');
    expect(screen.getByRole('heading', { name: 'Autumn' })).toBeTruthy();
    fail = false;
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    expect(screen.getByRole('heading', { name: 'Autumn' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '← 返回目录' }));
    await screen.findByRole('button', { name: '冬天.md' });
});
function mount(ui: React.ReactNode) {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
    return render(<ThemeProvider><QueryClientProvider client={new QueryClient({ defaultOptions: { mutations: { retry: false }, queries: { retry: false } } })}>{ui}</QueryClientProvider></ThemeProvider>);
}

test('artifact candidates use recorded cwd, directory containment and successful conversation changes only', () => {
    const files = artifactCandidates([{ root: '/project', events: [
        event(1, [{ path: 'docs/plan.md', kind: { type: 'add' } }, { path: 'internal/payment/service.go', kind: { type: 'add' } }, { path: 'docs-old/not.md' }, { path: 'docs/service.go' }, { path: '/elsewhere/other.md' }]),
        event(2, [{ path: 'docs/failed.md' }], { is_error: true }), event(3, [{ path: 'docs/truncated.md' }], { truncated: true }),
        event(4, [{ path: 'docs/plan.md', kind: 'delete' }]),
    ] }, { events: [event(5, [{ path: 'docs/unknown-root.md' }, { path: '/project/docs/final.html', kind: 'add' }])] }], '/project/docs');
    expect(files).toEqual([{ path: 'service.go', change: '新增或修改' }, { path: 'final.html', change: '新增' }]);
    expect(sensitiveArtifact('nested/.env.md')).toBe(true);
    expect(sensitiveArtifact('plan.md')).toBe(false);
});

test('final Markdown file links supplement events, never plain paths or code, and never claim an update', () => {
    const finalText = [
        '[秋天.md](/project/docs/秋天.md)', '[same](file:///project/docs/%E7%A7%8B%E5%A4%A9.md#L2)',
        '[relative](docs/design/plan.md:12)', '[html][result]', '[result]: /project/docs/page.html',
        '/project/docs/plain.md', '`[code](/project/docs/code.md)`',
        '```md\n[fenced](/project/docs/fenced.md)\n```',
        '![image](/project/docs/image.png)', '[web](https://example.com/a.md)', '[anchor](#section)',
        '[outside](/elsewhere/a.md)', '[escape](docs/../../secret.md)', '[remote](file://remote/project/docs/a.md)',
    ].join('\n\n');
    expect(artifactCandidates([{ root: '/project', events: [], finalText }], '/project/docs')).toEqual([
        { path: '秋天.md', change: '关联文件' }, { path: 'design/plan.md', change: '关联文件' }, { path: 'page.html', change: '关联文件' },
    ]);
    expect(artifactCandidates([
        { root: '/project', finalText, events: [event(1, [{ path: 'docs/秋天.md', kind: 'add' }])] },
        { events: [], finalText: '[again](/project/docs/秋天.md)' },
        { events: [event(2, [{ path: '/project/docs/page.html', kind: 'delete' }])] },
    ], '/project/docs')).toEqual([{ path: '秋天.md', change: '新增' }, { path: 'design/plan.md', change: '关联文件' }]);
    expect(artifactCandidates([{ events: [], finalText: '[relative](秋天.md)' }], '/project/docs')).toEqual([]);
});

test('late persisted reply links are verified locally, scoped to their run and deduplicated', async () => {
    const local = vi.fn(async (url: string) => {
        if (url.includes('/files/stat')) {
            const path = new URL(url).searchParams.get('path');
            if (path === 'missing.md') return { ok: false, status: 404, json: async () => ({ data: { error_code: 'file_unavailable' } }) };
            return { ok: true, json: async () => ({ data: { type: path === 'folder' ? 'directory' : 'file' } }) };
        }
        return { ok: true, json: async () => ({ data: directory }) };
    });
    vi.stubGlobal('fetch', local);
    const state = { messages: [] as { id: string; role: string; run_id: string; content: string }[], text: '', busy: false, status: '', runs: [{ id: 'r', status: 'completed', persisted_through_seq: 0 }] };
    const props = { conversationID: 'c', workspace, context, onDirectory: vi.fn(), onOpen: vi.fn() };
    const view = mount(<ConversationArtifacts {...props} state={state} />);
    await screen.findByText('当前筛选下暂无产物');
    view.rerender(<ThemeProvider><QueryClientProvider client={new QueryClient()}><ConversationArtifacts {...props} state={{ ...state, messages: [
        { id: 'a', role: 'assistant', run_id: 'r', content: '[秋天](/project/docs/秋天.md) [重复](/project/docs/秋天.md) [missing](/project/docs/missing.md) [folder](/project/docs/folder)\n/project/docs/plain.md' },
        { id: 'b', role: 'assistant', run_id: 'other-run', content: '[other](/project/docs/other.md)' },
        { id: 'u', role: 'user', run_id: 'r', content: '[user](/project/docs/user.md)' },
    ] }} /></QueryClientProvider></ThemeProvider>);
    await screen.findByRole('button', { name: '秋天.md' });
    expect(screen.getByText('按目录浏览 · 1 份文档')).toBeTruthy();
    expect(local.mock.calls.filter(([url]) => url.includes('/files/stat'))).toHaveLength(3);
    expect(api.post.mock.calls.some(([url]) => url.includes('/requirements/'))).toBe(false);
});

test('Gateway offline is an error, not a silently empty reply-artifact list', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
        if (url.includes('/files/stat')) throw new Error('Gateway offline');
        return { ok: true, json: async () => ({ data: directory }) };
    }));
    mount(<ConversationArtifacts conversationID="c" workspace={workspace} state={{ messages: [], text: '', busy: false, status: '', runs: [{ id: 'r', status: 'completed', persisted_through_seq: 0, final_text: '[秋天](/project/docs/秋天.md)' }] }} context={context} onDirectory={vi.fn()} onOpen={vi.fn()} />);
    expect((await screen.findByRole('alert')).textContent).toContain('Gateway offline');
    expect(screen.queryByText('此目录下暂无本会话产物')).toBeNull();
});

test('only completed final replies qualify; relative links use recorded cwd, not current workspace', async () => {
    api.get.mockImplementation(async (url: string) => registryResponse(url) ?? { data: { items: [{ run_id: 'old', seq: 1, event_name: 'run.started', data: { workspace_ref: 'historic' } }] } });
    const local = vi.fn(async (url: string) => ({ ok: true, json: async () => ({ data: url.includes('/files/stat') ? { type: 'file' } : url.includes('/workspaces/resolve') ? { ...workspace, path: '/project' } : directory }) }));
    vi.stubGlobal('fetch', local);
    mount(<ConversationArtifacts conversationID="c" workspace={{ ...workspace, path: '/new-workspace' }} state={{ messages: [], text: '[live](/project/docs/live.md)', busy: true, status: '', runs: [
        { id: 'running', status: 'running', persisted_through_seq: 0, final_text: '[not-final](/project/docs/running.md)' },
        { id: 'failed', status: 'failed', persisted_through_seq: 0, final_text: '[failed](/project/docs/failed.md)' },
        { id: 'old', status: 'completed', persisted_through_seq: 1, final_text: '[history](docs/秋天.md)' },
    ] }} context={context} onDirectory={vi.fn()} onOpen={vi.fn()} />);
    await screen.findByRole('button', { name: '秋天.md' });
    const checks = local.mock.calls.filter(([url]) => url.includes('/files/stat'));
    expect(checks).toHaveLength(1);
    expect(new URL(checks[0][0]).searchParams.get('path')).toBe('秋天.md');
    expect(new URL(checks[0][0]).searchParams.get('workspace_ref')).toBe('docs');
});

test('artifacts default to docs, do not select/upload automatically, allow external directory switch', async () => {
    let bound = directory;
    const local = vi.fn(async (url: string, options?: RequestInit) => {
        if (url.includes('/artifacts/directory') && options?.body) {
            const body = JSON.parse(String(options.body)); if (body.path) bound = { ...directory, path: body.path };
        }
        return { ok: true, json: async () => ({ data: bound }) };
    });
    vi.stubGlobal('fetch', local);
    mount(<ConversationArtifacts conversationID="c" workspace={workspace} state={{ messages: [], text: '', busy: false, status: '', runs: [] }} context={context} onDirectory={vi.fn()} onOpen={vi.fn()} />);
    await screen.findByText('当前筛选下暂无产物');
    expect(screen.getByText('/project/docs')).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '更换产物目录' }));
    fireEvent.change(await screen.findByRole('textbox', { name: '产物目录绝对路径' }), { target: { value: '/external/design' } });
    fireEvent.click(screen.getByRole('button', { name: '使用此目录' }));
    await screen.findByText('/external/design');
    expect(local.mock.calls.some(([,options]) => String(options?.body).includes('"path":"/external/design"'))).toBe(true);
    expect(api.post).not.toHaveBeenCalled();
});

test('artifact history merges paged HTTP and live events without duplicate candidates', async () => {
    api.get.mockImplementation(async (url: string) => registryResponse(url) ?? { data: { items: [{ run_id: 'r', seq: 1, event_name: 'run.started', data: { workspace_ref: 'work' } }, { ...event(2, [{ path: 'docs/plan.md', kind: 'add' }]), event_name: 'tool_result.completed' }] } });
    vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => ({ data: url.includes('/files/stat') ? { type: 'file' } : url.includes('/workspaces/resolve') ? workspace : directory }) })));
    mount(<ConversationArtifacts conversationID="c" workspace={workspace} state={{ messages: [], text: '', busy: false, status: '', runs: [{ id: 'r', status: 'completed', persisted_through_seq: 2 }], events: { r: [event(2, [{ path: 'docs/plan.md', kind: 'add' }])] } }} context={context} onDirectory={vi.fn()} onOpen={vi.fn()} />);
    await screen.findByRole('button', { name: 'plan.md' });
    expect(screen.getAllByRole('button', { name: 'plan.md' })).toHaveLength(1);
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: '上传所选产物到任务' })).toBeNull();
    expect(api.post.mock.calls.some(([url]) => url.includes('/requirements/'))).toBe(false);
});

test('artifact tree groups paths and opens individual files, without publishing filters', () => {
    const open = vi.fn();
    mount(<ArtifactTree root="docs" files={[{ path: 'design/plan.md', change: '新增' }, { path: 'readme.md', change: '新增' }]} onOpen={open} />);
    fireEvent.click(screen.getByRole('button', { name: /design/ }));
    expect(screen.queryByRole('button', { name: 'plan.md' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /design/ }));
    fireEvent.click(screen.getByRole('button', { name: 'plan.md' }));
    expect(open).toHaveBeenCalledWith('design/plan.md');
    expect(screen.queryByText('已发布')).toBeNull();
});

test('artifact detail renders Markdown and publishes a fresh copy each time, without persistent state', async () => {
    let contents = '# Version one';
    const local = vi.fn(async (_url: string) => ({ ok: true, json: async () => ({ data: { content: contents } }), blob: async () => new Blob([contents], { type: 'text/markdown' }) }));
    vi.stubGlobal('fetch', local); api.post.mockResolvedValue({ data: {} });
    const back = vi.fn();
    mount(<ArtifactDetail directory={directory} path="plan.md" context={context} onBack={back} onPreview={vi.fn()} />);
    await screen.findByRole('heading', { name: 'Version one' });
    expect(screen.queryByRole('button', { name: '编辑' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '发布到任务文档' }));
    await screen.findByText(/不覆盖同名文档/);
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认上传' }));
    await screen.findByRole('status');
    contents = '# Version two is longer';
    fireEvent.click(screen.getByRole('button', { name: '发布到任务文档' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认上传' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2));
    expect(api.post.mock.calls[1][1].get('file').size).toBe(new Blob([contents]).size);
    expect(local.mock.calls.filter(([url]) => url.includes('/files/download'))).toHaveLength(2);
    expect(screen.queryByText('已发布')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '← 返回目录' })); expect(back).toHaveBeenCalled();
});

test('artifact HTML stays source-only and preview is explicit; denied task cannot publish', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ data: { content: '<script>bad()</script>' } }) })));
    const preview = vi.fn();
    const { container } = mount(<ArtifactDetail directory={directory} path="a.html" context={{ ...context, canUpload: false }} onBack={vi.fn()} onPreview={preview} />);
    await screen.findByRole('region', { name: 'a.html 源代码' });
    expect(container.querySelector('script')).toBeNull();
    expect((screen.getByRole('button', { name: '发布到任务文档' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '新标签页预览 HTML' })); expect(preview).toHaveBeenCalledOnce();
    expect(api.post).not.toHaveBeenCalled();
});

test('upload sends a document copy to the existing task API only after confirmation', async () => {
    api.post.mockResolvedValue({ data: {} });
    const prepare = vi.fn(async () => [{ path: 'design/plan.md', file: new File(['# Plan'], 'plan.md', { type: 'text/markdown' }) }]);
    const done = vi.fn();
    mount(<ArtifactUpload context={context} prepare={prepare} onUploaded={done} />);
    expect(prepare).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '上传所选产物到任务' }));
    await screen.findByText('目标任务：技术方案');
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认上传' }));
    await waitFor(() => expect(done).toHaveBeenCalledWith(['design/plan.md']));
    const [url, form] = api.post.mock.calls[0];
    expect(url).toBe('/api/requirements/req/artifacts');
    expect(form.get('work_item_id')).toBe('task'); expect(form.get('node_id')).toBe('node'); expect(form.get('artifact_type')).toBe('FINAL');
    expect(form.has('artifact_id')).toBe(false); expect(form.has('workdir')).toBe(false);
    expect(form.get('file').name).toBe('plan.md');
});

test('upload respects task permissions and rejects sensitive files before any request', async () => {
    const prepare = vi.fn(async () => [{ path: '.env.md', file: new File(['secret'], '.env.md') }]);
    const view = mount(<ArtifactUpload context={{ ...context, canUpload: false, disabledReason: '仅负责人可上传' }} prepare={prepare} onUploaded={vi.fn()} />);
    expect((screen.getByRole('button', { name: '上传所选产物到任务' }) as HTMLButtonElement).disabled).toBe(true);
    view.unmount();
    mount(<ArtifactUpload context={context} prepare={prepare} onUploaded={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: '上传所选产物到任务' }));
    await screen.findByText('不允许上传敏感文件：.env.md'); expect(api.post).not.toHaveBeenCalled();
});

test('partial upload reports successes and retains only remaining files for explicit retry', async () => {
    api.post.mockResolvedValueOnce({ data: {} }).mockRejectedValueOnce(new Error('network failed'));
    const done = vi.fn();
    mount(<ArtifactUpload context={context} prepare={async () => ['first.md', 'second.md'].map((path) => ({ path, file: new File(['# doc'], path) }))} onUploaded={done} />);
    fireEvent.click(screen.getByRole('button', { name: '上传所选产物到任务' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认上传' }));
    await waitFor(() => expect(done).toHaveBeenCalledWith(['first.md']));
    expect(api.post).toHaveBeenCalledTimes(2);
    expect(screen.queryByText(/first.md ·/)).toBeNull();
    expect(screen.getByText(/second.md ·/)).toBeTruthy();
    expect(screen.getByText('已上传 1 个文档，可在当前任务详情中查看。')).toBeTruthy();
});

test('Git files independently expand inline, including untracked text, without Git mutation', async () => {
    const local = vi.fn(async (url: string) => ({ ok: true, json: async () => ({ data: url.includes('/files/content') ? { content: '# New\nsecond\n' } : url.includes('/git/diff') ? { patch: '@@ -1 +1 @@\n-before\n+after' } : { files: [{ path: 'service.go', status: 'tracked', added: 1, removed: 1 }, { path: 'new.md', status: 'untracked', added: null, removed: null }], truncated: false } }) }));
    vi.stubGlobal('fetch', local);
    mount(<GitChanges workspace={workspace} />);
    fireEvent.click(await screen.findByRole('button', { name: /service.go/ }));
    await screen.findByText('after');
    expect(screen.queryByText(/包含已暂存/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /new.md/ }));
    await screen.findByText('# New');
    expect(screen.getByText('after').closest('section')?.getAttribute('aria-label')).toBe('service.go');
    expect(screen.getByText('# New').closest('section')?.getAttribute('aria-label')).toBe('new.md');
    fireEvent.click(screen.getByRole('button', { name: /service.go/ }));
    expect(screen.queryByText('after')).toBeNull(); expect(screen.getByText('# New')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /service.go/ }));
    expect(screen.getByText('after')).toBeTruthy();
    expect(local.mock.calls.filter(([url]) => url.includes('/git/diff'))).toHaveLength(1);
    expect(api.post).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '刷新' })).toBeNull();
});

test('untracked read errors stay in their row and can be retried', async () => {
    let failed = true;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => url.includes('/files/content') && failed
        ? { ok: false, status: 400, json: async () => ({ data: { error_code: 'not_utf8_text' } }) }
        : { ok: true, json: async () => ({ data: url.includes('/files/content') ? { content: '' } : { files: [{ path: 'new.bin', status: 'untracked', added: null, removed: null }], truncated: false } }) }));
    mount(<GitChanges workspace={workspace} />);
    fireEvent.click(await screen.findByRole('button', { name: /new.bin/ }));
    await screen.findByText('二进制或非 UTF-8 文件，无法展示文本差异');
    failed = false; fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByText('空文件');
});

test('Git automatically reloads on tab entry, run completion and workspace change', async () => {
    const local = vi.fn(async (_url: string) => ({ ok: true, json: async () => ({ data: { files: [], truncated: false } }) }));
    vi.stubGlobal('fetch', local);
    const view = mount(<GitChanges workspace={workspace} visible={false} />);
    expect(local).not.toHaveBeenCalled();
    view.rerender(<ThemeProvider><GitChanges workspace={workspace} visible revision="" /></ThemeProvider>);
    await waitFor(() => expect(local.mock.calls.filter(([url]) => String(url).includes('/git/changes'))).toHaveLength(1));
    view.rerender(<ThemeProvider><GitChanges workspace={workspace} visible revision="run:completed" /></ThemeProvider>);
    await waitFor(() => expect(local.mock.calls.filter(([url]) => String(url).includes('/git/changes'))).toHaveLength(2));
    view.rerender(<ThemeProvider><GitChanges workspace={{ ...workspace, workspace_ref: 'new-ref' }} visible revision="run:completed" /></ThemeProvider>);
    await waitFor(() => expect(local.mock.calls.filter(([url]) => String(url).includes('/git/changes'))).toHaveLength(3));
    expect(local).toHaveBeenLastCalledWith(expect.stringContaining('workspace_ref=new-ref'), expect.anything());
});


test('artifact toolbar uses labelled icons and computer upload still requires confirmation', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => ({ data: directory }) }));
    mount(<ConversationArtifacts conversationID="c" workspace={workspace} state={{ messages: [], text: '', busy: false, status: '' }} context={context} gatewayID="g" onDirectory={vi.fn()} onOpen={vi.fn()} />);
    const upload = await screen.findByRole('button', { name: '从电脑上传到任务' });
    const change = screen.getByRole('button', { name: '更换产物目录' });
    expect(upload.closest('header')).toBe(change.closest('header'));
    expect(upload.textContent).toBe(''); expect(change.textContent).toBe('');
    expect(upload.querySelector('svg')).toBeTruthy(); expect(change.querySelector('svg')).toBeTruthy();
    const input = document.querySelector('input[type="file"]') as HTMLInputElement;
    const click = vi.spyOn(input, 'click');
    fireEvent.click(upload); expect(click).toHaveBeenCalledOnce(); click.mockRestore();
    fireEvent.change(input, { target: { files: [new File(['# 方案'], 'plan.md', { type: 'text/markdown' })] } });
    await screen.findByRole('button', { name: '确认上传' });
    expect(api.post.mock.calls.some(([url]) => url === '/api/requirements/req/artifacts')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(change);
    await screen.findByRole('textbox', { name: '产物目录绝对路径' });
});
