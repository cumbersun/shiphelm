import { afterEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { ThemeProvider } from '@gate/gate-ui';
import { ExecutionTools } from './ExecutionTools';
import { RequestContextChips, RequestContextPicker, selectionPayload, type RequestContextChoice } from './RequestContextPicker';
import { DraftImages, MessageImages, useImageDrafts } from './MessageImages';

const api = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
function mount(child: React.ReactNode) {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {} }));
    return render(<ThemeProvider>{child}</ThemeProvider>);
}
test('tool picker exposes Cursor without Beta and Claude Beta and hides session settings and selects missing tools', async () => {
    const select = vi.fn();
    mount(<ExecutionTools value="codex" disabled={false} model="" onSelect={select} />);
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    expect(screen.getByRole('button', { name: /Cursor/ }).hasAttribute('disabled')).toBe(false);
    expect(screen.getAllByText('Beta')).toHaveLength(1);
    expect(screen.queryByText(/Cursor Beta：支持文本/)).toBeNull();
    expect(screen.getByRole('button', { name: /Claude Code.*未检测到安装.*Beta/ }).hasAttribute('disabled')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: /Codex.*未检测到安装/ }));
    expect(select).toHaveBeenCalledWith('codex');
    expect(screen.queryByRole('button', { name: '会话设置' })).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
});
function ContextHarness({ initial = { skills: [] }, provider = 'codex' }: { initial?: RequestContextChoice; provider?: string }) {
    const [value, change] = useState<RequestContextChoice>(initial);
    return <><RequestContextPicker provider={provider} value={value} disabled={false} onChange={change} /><RequestContextChips value={value} disabled={false} onChange={change} /><output>{JSON.stringify(value)}</output></>;
}
test.each(['Skills', 'Agent'])('%s picker shows skeleton until the list arrives and exits on failure or empty results', async (kind) => {
    let fail!: (error: Error) => void;
    const request = new Promise((_, reject) => { fail = reject; });
    api.get.mockReturnValue(request);
    mount(<ContextHarness />);
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    fireEvent.click(screen.getByRole('button', { name: kind === 'Skills' ? /Skills.*从 Skills Hub/ : /@ Agent.*从 Agent Hub/ }));
    expect(await screen.findByRole('status', { name: `正在加载 ${kind}` })).toBeTruthy();
    expect(screen.queryByText('暂无可用资源')).toBeNull();
    await act(async () => { fail(new Error('offline')); });
    expect(screen.queryByRole('status', { name: `正在加载 ${kind}` })).toBeNull();
    api.get.mockResolvedValue({ data: { list: [] } });
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByText('暂无可用资源');
});
test.each(['codex', 'cursor'])('%s Skills selection uses platform resources', async (provider) => {
    api.get.mockImplementation(async (path) => ({ data: path.endsWith('/package') ? { available: true } : { list: [{ id: 'skill-1', name: '技术方案', description: '创建方案' }] } }));
    mount(<ContextHarness provider={provider} />);
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    expect(screen.queryByText('文件与文件夹')).toBeNull(); expect(screen.queryByText('计划模式')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /Skills.*从 Skills Hub/ }));
    fireEvent.click(await screen.findByRole('button', { name: /技术方案.*创建方案/ }));
    expect(api.get).toHaveBeenCalledWith('/api/execution/skills', { skipErrorToast: true });
    await waitFor(() => expect(screen.getByRole('button', { name: /技术方案.*创建方案/ }).getAttribute('aria-pressed')).toBe('true'));
    expect(screen.getByRole('status').textContent).toContain('skill-1');
    expect(api.get).toHaveBeenCalledWith('/api/execution/skills/skill-1/package', { skipErrorToast: true });
});
function expectUnavailableResource() {
    const label = screen.getByText('不可用', { exact: true });
    expect(label.closest('strong')).toBeTruthy();
    expect(label.className).toBe('cli-resource-unavailable');
    const refresh = screen.getByRole('button', { name: '重新检查可用资源' });
    expect(refresh.textContent).toBe('');
    expect(refresh.querySelector('svg')).toBeTruthy();
    expect(refresh.closest('.cli-resource-footer')).toBeTruthy();
    expect(refresh.nextElementSibling).toBe(screen.getByRole('button', { name: '完成' }));
}
test.each(['package missing', 'unavailable', 'too-large'])('unusable Skill is not added and can be checked again: %s', async (failure) => {
    let available = false;
    api.get.mockImplementation(async (path) => {
        if (!path.endsWith('/package')) return { data: { list: [{ id: 'catalog', name: '工具介绍' }] } };
        if (available) return { data: { available: true } };
        if (failure !== 'unavailable') throw new Error(failure);
        return { data: { available: false } };
    });
    mount(<ContextHarness />);
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    fireEvent.click(screen.getByRole('button', { name: /Skills.*从 Skills Hub/ }));
    fireEvent.click(await screen.findByRole('button', { name: '工具介绍' }));
    await screen.findByRole('button', { name: '重新检查可用资源' });
    expectUnavailableResource();
    expect(screen.getByRole('status').textContent).not.toContain('catalog');
    expect(screen.getByRole('button', { name: /工具介绍/ }).hasAttribute('disabled')).toBe(true);
    available = true;
    fireEvent.click(screen.getByRole('button', { name: '重新检查可用资源' }));
    fireEvent.click(await screen.findByRole('button', { name: '工具介绍' }));
    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('catalog'));
});
test('closing the picker during validation does not attach a late Skill', async () => {
    let resolveContent!: (value: unknown) => void;
    api.get.mockImplementation(async (path) => path.endsWith('/package') ? new Promise((resolve) => { resolveContent = resolve; }) : { data: { list: [{ id: 'late', name: '慢 Skill' }] } });
    mount(<ContextHarness />);
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    fireEvent.click(screen.getByRole('button', { name: /Skills.*从 Skills Hub/ }));
    fireEvent.click(await screen.findByRole('button', { name: '慢 Skill' }));
    fireEvent.click(screen.getByRole('button', { name: '完成' }));
    resolveContent({ data: { available: true } });
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(screen.getByRole('status').textContent).not.toContain('late');
});
test.each(['codex', 'cursor'])('%s Agent choices include Hub and current user accessible agents', async (provider) => {
    api.get.mockImplementation(async (path) => ({ data: path.endsWith('/context') ? { skills: [] } : { list: [{ id: 'private', name: '个人角色' }, { id: 'public', name: '平台角色' }] } }));
    mount(<ContextHarness provider={provider} />);
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    fireEvent.click(screen.getByRole('button', { name: /@ Agent.*从 Agent Hub/ }));
    await screen.findByRole('button', { name: '平台角色' });
    expect(api.get).toHaveBeenCalledWith('/api/execution/agents', { skipErrorToast: true });
    expect(api.get).not.toHaveBeenCalledWith('/api/agents', expect.anything());
    fireEvent.click(screen.getByRole('button', { name: '个人角色' }));
    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('个人角色'));
});

async function openAgentPicker() {
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    fireEvent.click(screen.getByRole('button', { name: /@ Agent.*从 Agent Hub/ }));
    fireEvent.click(await screen.findByRole('button', { name: '角色 A' }));
}
test('Agent dependencies are deduplicated, labelled and removed with Agent while manual choices survive', async () => {
    api.get.mockImplementation(async (path) => ({ data: path.endsWith('/context') ? { skills: [{ id: 'shared', name: '共同技能' }, { id: 'dependency', name: '关联技能' }] } : { list: [{ id: 'a', name: '角色 A' }] } }));
    mount(<ContextHarness initial={{ skills: [{ id: 'shared', name: '共同技能' }] }} />);
    await openAgentPicker();
    await screen.findByTitle(/来自 Agent · 角色 A · 同时手动选择/);
    expect(screen.getByText('关联 Skills 2 个').closest('.cli-resource-footer')).toBeTruthy();
    expect(screen.getByText('选择后将使用该 Agent 的指令及关联 Skills')).toBeTruthy();
    expect(screen.getAllByText('共同技能')).toHaveLength(1);
    expect(screen.getByText('关联技能')).toBeTruthy();
    const choice = JSON.parse(screen.getByRole('status').textContent!) as RequestContextChoice;
    expect(selectionPayload(choice)).toEqual({ agent_id: 'a', skill_ids: ['shared'] });
    fireEvent.click(screen.getByRole('button', { name: '完成' }));
    fireEvent.click(screen.getByRole('button', { name: '移除 Agent 角色 A' }));
    expect(screen.queryByText('关联技能')).toBeNull();
    expect(screen.getByRole('button', { name: '移除 Skill 共同技能' })).toBeTruthy();
});
test('combined limit rejects Agent without replacing the existing selection', async () => {
    api.get.mockImplementation(async (path) => ({ data: path.endsWith('/context') ? { skills: [{ id: 'ninth', name: '第九个' }] } : { list: [{ id: 'a', name: '角色 A' }] } }));
    mount(<ContextHarness initial={{ skills: Array.from({ length: 8 }, (_, i) => ({ id: String(i), name: `Skill ${i}` })) }} />);
    await openAgentPicker();
    await screen.findByRole('alert');
    expect(screen.getByRole('alert').textContent).toContain('最多 8 个');
    expect(JSON.parse(screen.getByRole('status').textContent!).agent).toBeUndefined();
});
test('unavailable Agent dependency shows status and can be retried from the footer', async () => {
    let available = false;
    api.get.mockImplementation(async (path) => {
        if (path.endsWith('/context')) {
            if (available) return { data: { skills: [] } };
            throw new Error('Agent 关联的 Skill 无权使用');
        }
        return { data: { list: [{ id: 'a', name: '角色 A' }] } };
    });
    mount(<ContextHarness />);
    await openAgentPicker();
    await screen.findByText(/Agent 及关联 Skills 校验失败/);
    expectUnavailableResource();
    expect(JSON.parse(screen.getByRole('status').textContent!).agent).toBeUndefined();
    available = true;
    fireEvent.click(screen.getByRole('button', { name: '重新检查可用资源' }));
    fireEvent.click(await screen.findByRole('button', { name: '角色 A' }));
    await waitFor(() => expect(JSON.parse(screen.getByRole('status').textContent!).agent?.id).toBe('a'));
    expect(screen.queryByText('不可用', { exact: true })).toBeNull();
});
test('closing Agent preflight ignores its late dependency response', async () => {
    let resolveContext!: (value: unknown) => void;
    api.get.mockImplementation(async (path) => path.endsWith('/context') ? new Promise((resolve) => { resolveContext = resolve; }) : { data: { list: [{ id: 'a', name: '角色 A' }] } });
    mount(<ContextHarness />);
    await openAgentPicker();
    fireEvent.click(screen.getByRole('button', { name: '完成' }));
    resolveContext({ data: { skills: [{ id: 'late', name: '迟到依赖' }] } });
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(JSON.parse(screen.getByRole('status').textContent!).agent).toBeUndefined();
});
test('switching Agent replaces inherited Skills and keeps manually selected Skills', async () => {
    api.get.mockImplementation(async (path) => ({ data: path.endsWith('/context') ? { skills: [{ id: 'new', name: '新依赖' }] } : { list: [{ id: 'a', name: '角色 A' }] } }));
    mount(<ContextHarness initial={{ agent: { id: 'old', name: '旧角色', skills: [{ id: 'old-skill', name: '旧依赖' }] }, skills: [{ id: 'manual', name: '手动技能' }] }} />);
    await openAgentPicker();
    await screen.findByText('新依赖');
    expect(screen.queryByText('旧依赖')).toBeNull();
    expect(screen.getByRole('button', { name: '移除 Skill 手动技能' })).toBeTruthy();
});
test('unmounting on conversation switch ignores a late Agent preflight', async () => {
    let resolveContext!: (value: unknown) => void;
    api.get.mockImplementation(async (path) => path.endsWith('/context') ? new Promise((resolve) => { resolveContext = resolve; }) : { data: { list: [{ id: 'a', name: '角色 A' }] } });
    const change = vi.fn();
    const view = mount(<RequestContextPicker value={{ skills: [] }} disabled={false} onChange={change} />);
    await openAgentPicker();
    view.unmount();
    resolveContext({ data: { skills: [{ id: 'late', name: '迟到依赖' }] } });
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(change).not.toHaveBeenCalled();
});
function ImageHarness() {
    const draft = useImageDrafts('c', 'g');
    return <><button onClick={() => draft.add([new File(['png'], 'paste.png', { type: 'image/png' })])}>paste</button><DraftImages images={draft.images} disabled={false} onRemove={draft.remove} /><button disabled={draft.blocked || !draft.references.length}>send</button></>;
}
test('image paste stages locally and only enables send after upload; remove does not delete local history', async () => {
    const fetcher = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ data: { id: 'image', gateway_id: 'g' } }) });
    vi.stubGlobal('fetch', fetcher); URL.createObjectURL = vi.fn(() => 'blob:test'); URL.revokeObjectURL = vi.fn();
    mount(<ImageHarness />); fireEvent.click(screen.getByText('paste'));
    await waitFor(() => expect(screen.getByRole('button', { name: 'send' }).hasAttribute('disabled')).toBe(false));
    expect(fetcher.mock.calls[0][0]).toContain('127.0.0.1:18082/api/execution/v1/attachments/images');
    expect(fetcher.mock.calls[0][1].credentials).toBe('omit');
    fireEvent.click(screen.getByRole('button', { name: '移除图片 paste.png' }));
    expect(screen.queryByAltText('paste.png')).toBeNull(); expect(fetcher).toHaveBeenCalledOnce();
});
test('missing image remains visible as an explicit retry placeholder', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false }));
    mount(<MessageImages images={[{ id: 'image', gateway_id: 'g', name: 'a.png', mime_type: 'image/png', size_bytes: 3 }]} />);
    await screen.findByRole('button', { name: /图片已失效或本机未连接/ });
});

test('ready Cursor selects its own provider and locked conversations cannot open the picker', async () => {
    const select = vi.fn();
    const props = { value: 'codex', disabled: false, model: '', onSelect: select, capabilities: [{ provider: 'cursor', available: true, installed: true, version: '2026.09.08', model_catalog_source: 'dynamic' as const, models: [] }] };
    mount(<ExecutionTools {...props} />);
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    fireEvent.click(screen.getByRole('button', { name: /Cursor.*已安装/ }));
    expect(select).toHaveBeenCalledWith('cursor');
    cleanup();
    mount(<ExecutionTools {...props} disabled />);
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    const trigger = screen.getByRole('button', { name: '选择执行工具' });
    expect(trigger.hasAttribute('disabled')).toBe(true);
    expect(screen.queryByRole('button', { name: /Cursor.*已安装/ })).toBeNull();
    fireEvent.mouseEnter(trigger.parentElement!);
    expect(await screen.findByRole('tooltip')).toHaveProperty('textContent', '已有对话，无法切换客户端。请新建会话后选择。');
    expect(select).toHaveBeenCalledTimes(1);
});


test('Cursor can select, preview and remove text task materials with Skills and Agent enabled', async () => {
    api.get.mockImplementation(async (path: string) => ({ data: path.includes('?id=') ? { id: 'task:t', name: '任务说明', content: '正文内容' } : { items: [{ id: 'task:t', name: '任务说明' }] } }));
    function CursorHarness() {
        const [value, change] = useState<RequestContextChoice>({ skills: [], permissionMode: 'ask' });
        return <><RequestContextPicker provider="cursor" workItemID="t" value={value} disabled={false} onChange={change} /><RequestContextChips workItemID="t" value={value} disabled={false} onChange={change} /><output aria-label="本次选择">{JSON.stringify(selectionPayload(value))}</output></>;
    }
    mount(<CursorHarness />);
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    for (const name of [/Skills/, /@ Agent/]) expect(screen.getByRole('button', { name }).hasAttribute('disabled')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: /任务资料/ }));
    fireEvent.click(await screen.findByRole('checkbox', { name: '选择 任务说明' }));
    fireEvent.click(screen.getByRole('button', { name: '预览 任务说明' }));
    await screen.findByText('正文内容');
    fireEvent.click(screen.getByRole('button', { name: '完成' }));
    expect(screen.getByRole('status', { name: '本次选择' }).textContent).toContain('"material_ids":["task:t"]');
    expect(screen.getByRole('button', { name: '查看已选资源 任务说明' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '移除资料 任务说明' }));
    expect(screen.getByRole('status', { name: '本次选择' }).textContent).not.toContain('material_ids');
});


test('Claude Beta can be selected regardless of readiness', () => {
    const select = vi.fn();
    const props = { value: 'codex', disabled: false, model: '', onSelect: select };
    mount(<ExecutionTools {...props} />);
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    fireEvent.click(screen.getByRole('button', { name: /Claude Code.*未检测到安装.*Beta/ }));
    expect(select).toHaveBeenCalledWith('claude');
    cleanup();
    mount(<ExecutionTools {...props} capabilities={[{ provider: 'claude', installed: true, available: true, version: '2.1.296', model_catalog_source: 'dynamic', models: [] }]} />);
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    fireEvent.click(screen.getByRole('button', { name: /Claude Code.*已安装.*Beta/ }));
    expect(select).toHaveBeenCalledWith('claude');
});

test('Skills footer counts manual and Agent skills once, without technical help text', async () => {
    api.get.mockResolvedValue({ data: { list: [] } });
    mount(<ContextHarness initial={{ skills: [{ id: 'a', name: 'A' }], agent: { id: 'agent', name: 'Writer', skills: [{ id: 'a', name: 'A' }, { id: 'b', name: 'B' }] } }} />);
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    fireEvent.click(screen.getByRole('button', { name: /Skills.*从 Skills Hub/ }));
    expect((await screen.findByText('已选 2/8 · 含 Agent 关联 2 个')).closest('.cli-resource-footer')).toBeTruthy();
    expect(screen.queryByText(/发送时重新校验权限与版本/)).toBeNull();
    expect(screen.queryByText('选择后将使用该 Agent 的指令及关联 Skills')).toBeNull();
    await screen.findByText('暂无可用资源');
});

test('Workflow plus directly opens an inline material list, preserves choices and closes with Escape', async () => {
    api.get.mockResolvedValue({ data: { items: [{ id: 'doc', name: '业务规则', source: '上下文检索' }] } });
    function WorkflowHarness() {
        const [value, change] = useState<RequestContextChoice>({ skills: [] });
        return <div className="cli-composer"><RequestContextPicker workflowStepID="step" workItemID="task" value={value} disabled={false} onChange={change} /><output aria-label="所选资料">{JSON.stringify(selectionPayload(value))}</output></div>;
    }
    mount(<WorkflowHarness />);
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    const row = await screen.findByRole('button', { name: '选择 业务规则' });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.queryByRole('button', { name: '完成' })).toBeNull();
    expect(row.closest('.cli-material-suggestions')).toBeTruthy();
    fireEvent.click(row);
    expect(screen.getByRole('status', { name: '所选资料' }).textContent).toContain('doc');
    expect(screen.queryByRole('textbox', { name: '搜索任务资料' })).toBeNull();
    expect(screen.queryByRole('checkbox')).toBeNull();
    fireEvent.keyDown(screen.getByRole('button', { name: '选择 业务规则' }), { key: 'Escape' });
    expect(screen.queryByRole('checkbox')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    expect((await screen.findByRole('button', { name: '选择 业务规则' })).getAttribute('aria-pressed')).toBe('true');
    expect(screen.queryByText('预览', { exact: true })).toBeNull();
    expect(screen.queryByRole('button', { name: '预览 业务规则' })).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '选择 业务规则' }));
    expect(screen.getByRole('button', { name: '选择 业务规则' }).getAttribute('aria-pressed')).toBe('false');
    fireEvent.pointerDown(document.body);
    expect(screen.queryByRole('checkbox')).toBeNull();
});

test('Workflow shortcut selects a manual Skill without sending pinned resources and allows removal', async () => {
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/package') ? { available: true } : { list: [{ id: 'manual', name: '手选 Skill' }] } }));
    function Harness() {
        const [value, onChange] = useState<RequestContextChoice>({ skills: [], configuredResources: { skills: [{ id: 'fixed', name: '配置 Skill' }] } });
        return <><RequestContextPicker workflowStepID="step" value={value} disabled={false} onChange={onChange} shortcut={{ key: 's', kind: 'skill', query: '手选', onDone: () => {}, onClose: () => {} }} /><RequestContextChips workflowStepID="step" value={value} disabled={false} onChange={onChange} /><output>{JSON.stringify(selectionPayload(value))}</output></>;
    }
    mount(<Harness />);
    fireEvent.click(await screen.findByRole('option', { name: '手选 Skill' }));
    await screen.findByRole('button', { name: '移除 Skill 手选 Skill' });
    expect(screen.getByRole('status').textContent).toBe('{"skill_ids":["manual"]}');
    expect(screen.getByRole('button', { name: '移除 Skill 配置 Skill' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '移除 Skill 手选 Skill' }));
    expect(screen.getByRole('status').textContent).toBe('{}');
    expect(screen.getByRole('button', { name: '查看已选资源 配置 Skill' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '移除 Skill 配置 Skill' }));
    expect(screen.getByRole('status').textContent).toBe('{"excluded_workflow_skill_ids":["fixed"]}');
});

test('removing configured Agents retains direct node Skills and preserves configuration data', () => {
    const configured = { agent: { id: 'a', name: '配置 Agents' }, agentIDs: ['a', 'b'], directSkillIDs: ['direct'], skills: [{ id: 'direct', name: '直接 Skill' }, { id: 'linked', name: '关联 Skill' }] };
    const snapshot = JSON.stringify(configured);
    function Harness() {
        const [value, onChange] = useState<RequestContextChoice>({ skills: [], configuredResources: configured });
        return <><RequestContextChips value={value} disabled={false} onChange={onChange} /><output>{JSON.stringify(selectionPayload(value))}</output></>;
    }
    mount(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: '移除 Agent 配置 Agents' }));
    expect(screen.queryByText('关联 Skill')).toBeNull();
    expect(screen.getByRole('button', { name: '移除 Skill 直接 Skill' })).toBeTruthy();
    expect(screen.getByRole('status').textContent).toBe('{"excluded_workflow_agent_ids":["a","b"]}');
    expect(JSON.stringify(configured)).toBe(snapshot);
});

test('Workflow reference list and selected chips distinguish Lark links and actual file types', async () => {
    api.get.mockResolvedValue({ data: { items: [
        { id: 'link', name: '在线方案', kind: 'LINK', format: 'MARKDOWN', source: '上下文检索' },
        { id: 'file', name: '本地方案', fileName: 'plan.pdf', format: 'MARKDOWN', source: '上下文检索' },
    ] } });
    function Harness() {
        const [value, onChange] = useState<RequestContextChoice>({ skills: [] });
        return <><RequestContextPicker workflowStepID="step" workItemID="task" value={value} disabled={false} onChange={onChange} /><RequestContextChips value={value} disabled={false} onChange={onChange} /></>;
    }
    mount(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    const link = await screen.findByRole('button', { name: '选择 在线方案' });
    const file = screen.getByRole('button', { name: '选择 本地方案' });
    expect(link.querySelector('[data-document-icon="link"]')).toBeTruthy();
    expect(link.textContent).toContain('Lark 链接');
    expect(file.querySelector('[data-file-icon="pdf"]')).toBeTruthy();
    fireEvent.click(link); fireEvent.click(file);
    const linkChip = screen.getByRole('button', { name: '查看已选资源 在线方案' });
    expect(linkChip.querySelector('[data-document-icon="link"]')).toBeTruthy();
    expect(linkChip.textContent).toContain('Lark 链接');
    expect(screen.getByRole('button', { name: '查看已选资源 本地方案' }).querySelector('[data-file-icon="pdf"]')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '移除资料 在线方案' }));
    expect(screen.queryByRole('button', { name: '查看已选资源 在线方案' })).toBeNull();
    expect(link.getAttribute('aria-pressed')).toBe('false');
});
