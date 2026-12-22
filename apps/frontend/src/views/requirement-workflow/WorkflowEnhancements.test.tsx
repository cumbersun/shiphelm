import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
import * as localDocuments from './localDocuments';
import { WorkflowFiles, prepareWorkflowUpload } from './WorkflowFiles';
import { WorkflowTaskMetadata } from './WorkflowTaskMetadata';
import { request } from '@/utils/request';
import type { WorkItem } from '@/types/requirementWorkflow';
import type { StepDetail } from './runtimeApi';
vi.mock('@/utils/request', () => ({ request: { post: vi.fn(), patch: vi.fn(), get: vi.fn() } }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (v: unknown) => unknown) => select({ user: { userId: 'user' } }) }));
vi.mock('../local-conversation/ArtifactUpload', () => ({ ArtifactUpload: ({ renderTrigger }: { renderTrigger: (start: () => void, busy: boolean, enabled: boolean) => React.ReactNode }) => renderTrigger(() => {}, false, true) }));
vi.mock('./WorkflowManualDocuments', () => ({ WorkflowManualDocuments: ({ empty, emptyLabel }: { empty: boolean; emptyLabel?: string }) => empty ? <div>{emptyLabel || '暂无产物'}</div> : null }));
vi.mock('./WorkflowDocumentPreview', async original => ({
    ...await original<typeof import('./WorkflowDocumentPreview')>(),
    WorkflowDocumentPreviewModal: ({ canEdit, startInEditMode }: { canEdit?: boolean; startInEditMode?: boolean }) => <div role="dialog" aria-label="文档预览测试">{canEdit && <button>预览编辑入口</button>}{startInEditMode && <span>直接编辑</span>}</div>,
}));
const task = { id: 'task', assigneeUserId: 'user', requirementId: 'req' } as WorkItem;
const refresh = vi.fn();
function detail(): StepDetail {
    return { initialized: true, instanceVersion: 1, resolvedFormSchema: [], step: { id: 'step', nodeKey: 'node', stepOrder: 1, status: 'READY', inputRevision: 1, stateVersion: 2 }, config: { name: '检索上下文', outputSchema: { title: '' }, stepGate: { classifyDocuments: true }, outputs: [{ id: 'rules', type: 'FILE', name: '业务规则', usage: 'REFERENCE' }, { id: 'history', type: 'JSON', name: '历史需求' }, { id: 'product', type: 'FILE', name: '产品文档' }] }, outputs: [
        { id: 'rule-output', outputId: 'rules', materialVersion: 3, draftVersion: 1, draftValues: {}, materials: [{ materialId: 'rule', outputRecordId: 'rule-output', outputId: 'rules', contentVersion: 'v1', title: '业务规则文档', type: 'MARKDOWN', sourceType: 'RUN_INLINE', sourceRunId: 'run', selected: false }] },
        { id: 'history-output', outputId: 'history', materialVersion: 2, draftVersion: 1, draftValues: {}, structuredData: { display: { mode: 'LIST', listField: 'rows', titleField: 'title', linkField: 'url', showRaw: false }, rows: [{ title: '历史需求链接', url: 'https://example.com' }] } },
    ] };
}
function mount(d: StepDetail) {
    return render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><WorkflowFiles workItem={task} detail={d} url="/step" refetch={refresh} /></ThemeProvider></QueryClientProvider>);
}
beforeEach(() => { vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} })); vi.mocked(request.patch).mockResolvedValue({ data: {} }); });
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
test('all tab interleaves JSON links and documents in configured category order', () => {
    const view = mount(detail());
    const rule = screen.getByRole('button', { name: '预览 业务规则文档 v1' });
    const history = screen.getByRole('link', { name: '历史需求链接' });
    expect(rule.compareDocumentPosition(history) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(view.container.querySelectorAll('.wf-json-output')).toHaveLength(1);
});
test.each(['READY', 'CONFIRMED'] as const)('not relevant persists exclusion and can restore it for %s', async status => {
    const d = detail(); d.step.status = status; d.config.stepGate.classifyDocuments = false; d.config.outputs = [d.config.outputs![0]]; d.outputs = [d.outputs[0]];
    const view = mount(d);
    fireEvent.click(screen.getByRole('button', { name: '不相关' }));
    await waitFor(() => expect(request.patch).toHaveBeenCalledWith('/step/documents/selection', { outputRecordId: 'rule-output', materialId: 'rule', selected: false, expectedInputRevision: 1, expectedMaterialVersion: 3 }));
    await waitFor(() => expect(refresh).toHaveBeenCalled());
    d.outputs[0].materials![0].excludedFromNext = true;
    view.rerender(<ThemeProvider><WorkflowFiles workItem={task} detail={d} url="/step" refetch={refresh} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '相关' }));
    await waitFor(() => expect(request.patch).toHaveBeenLastCalledWith('/step/documents/selection', expect.objectContaining({ selected: true })));
});
test('only active empty generation shows the node estimate', () => {
    const d = detail(); d.outputs = []; d.executionStatus = 'running';
    const view = mount(d);
    expect(screen.getByText('「检索上下文」中，预计耗时5-10分钟')).toBeTruthy();
    d.executionStatus = 'failed';
    view.rerender(<ThemeProvider><WorkflowFiles workItem={task} detail={d} url="/step" refetch={refresh} /></ThemeProvider>);
    expect(screen.queryByText('「检索上下文」中，预计耗时5-10分钟')).toBeNull();
});
test('header shows avatar only and reveals the member name on hover', async () => {
    const view = render(<ThemeProvider><WorkflowTaskMetadata workItem={{ ...task, estimateDays: '2.5', plannedStartAt: '2026-10-27', plannedEndAt: '2026-10-29', assigneeName: 'Snow', assigneeAvatarUrl: 'https://example.com/avatar.png', priority: 'P1' }} /></ThemeProvider>);
    expect(screen.getAllByRole('term').map(item => item.textContent)).toEqual(['估时', '排期', '成员']);
    expect(screen.getByLabelText('任务估时、排期与成员').classList.contains('justify-end')).toBe(true);
    expect(screen.getAllByRole('term').every(item => item.classList.contains('sr-only'))).toBe(true);
    expect(screen.getByText('2.5 人天')).toBeTruthy();
    expect(screen.getByText('10/27–10/29')).toBeTruthy();
    expect(screen.queryByText('Snow')).toBeNull();
    fireEvent.mouseEnter(screen.getByLabelText('Snow'));
    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip.textContent).toBe('Snow');
    expect(tooltip.querySelector('img')?.getAttribute('src')).toBe('https://example.com/avatar.png');
    fireEvent.mouseLeave(screen.getByLabelText('Snow'));
    expect(view.container.querySelector('img')?.getAttribute('src')).toBe('https://example.com/avatar.png');
    expect(screen.queryByText(/优先级/)).toBeNull();
    view.rerender(<ThemeProvider><WorkflowTaskMetadata workItem={task} /></ThemeProvider>);
    expect(screen.getByText('未估时')).toBeTruthy();
    expect(screen.getByText('未排期')).toBeTruthy();
    expect(screen.getByText('未分配')).toBeTruthy();
});
test('header preserves zero estimates and supports a single schedule date and avatar initials', () => {
    render(<ThemeProvider><WorkflowTaskMetadata workItem={{ ...task, estimateDays: 0, plannedEndAt: '2026-10-29', assigneeName: 'Snow' }} /></ThemeProvider>);
    expect(screen.getByText('0 人天')).toBeTruthy();
    expect(screen.getByText('10/29')).toBeTruthy();
    expect(screen.getByText('S')).toBeTruthy();
});


test('confirmed historical requirements still offer individual exclusion', async () => {
    const d = detail(); d.step.status = 'CONFIRMED';
    const history = d.outputs[1]; d.outputs = [history]; d.config.outputs = [d.config.outputs![1]];
    history.structuredMaterials = [{ outputRecordId: 'history-output', materialId: 'history-output:entry:run:0', contentVersion: 'run:run:history', entryIndex: 0, sourceType: 'RUN_INLINE', sourceRunId: 'run', outputId: 'history', type: 'TEXT', title: '历史需求链接', selected: true }];
    mount(d);
    fireEvent.click(screen.getByRole('button', { name: '不相关' }));
    await waitFor(() => expect(request.patch).toHaveBeenCalledWith('/step/documents/selection', expect.objectContaining({ materialId: 'history-output:entry:run:0', selected: false })));
});

test.each(['DELIVERABLE', undefined] as const)('deliverables (%s) have no relevance actions or preview/download menu entries, while title preview remains', async usage => {
    const d = detail(); d.config.outputs = [{ ...d.config.outputs![0], usage }]; d.outputs = [d.outputs[0]];
    d.outputs[0].materials![0].excludedFromNext = true;
    mount(d);
    expect(screen.queryByRole('button', { name: '不相关' })).toBeNull();
    expect(screen.queryByRole('button', { name: '相关' })).toBeNull();
    expect(screen.getByRole('button', { name: '预览 业务规则文档 v1' })).toBeTruthy();
    expect(document.querySelector('[data-excluded="true"]')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '业务规则文档 更多操作' }));
    expect(await screen.findByText('上传到需求文档')).toBeTruthy();
    expect(screen.queryByText('预览文档')).toBeNull();
    expect(screen.queryByText('下载文件')).toBeNull();
    expect(screen.queryByText('不相关')).toBeNull();
});


test('JSON deliverables hide relevance actions and upload a JSON file', async () => {
    const d = detail(); d.config.outputs = [{ ...d.config.outputs![1], usage: 'DELIVERABLE' }]; d.outputs = [d.outputs[1]];
    d.outputs[0].structuredMaterials = [{ outputRecordId: 'history-output', materialId: 'entry', contentVersion: 'v1', entryIndex: 0, sourceType: 'RUN_INLINE', sourceRunId: 'run', outputId: 'history', type: 'TEXT', title: '历史需求链接', selected: true }];
    mount(d);
    expect(screen.getByRole('link', { name: '历史需求链接' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '不相关' })).toBeNull();
    vi.mocked(request.get).mockResolvedValue({ data: { content: '{"value":"ok"}' } });
    const result = await prepareWorkflowUpload('/step', { ...d.outputs[0].structuredMaterials[0], materialId: 'history-output', type: 'JSON', title: '交付结果' });
    expect(result.file.name).toBe('交付结果.json');
});

test.each(['READY', 'CONFIRMED'] as const)('local deliverable edit is available for %s without relevance actions', status => {
    const d = detail(); d.step.status = status; d.config.outputs![0].usage = 'DELIVERABLE';
    Object.assign(d.outputs[0].materials![0], { sourceType: 'LOCAL_FILE', localFileRef: { relativePath: 'plan.md' } });
    mount(d); fireEvent.click(screen.getByRole('button', { name: '业务规则文档 更多操作' }));
    expect(screen.getByRole('button', { name: '在 Finder 中显示' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '不相关' })).toBeNull();
});
test('reference and nonlocal outputs do not offer local file editing', () => {
    mount(detail()); fireEvent.click(screen.getByRole('button', { name: '业务规则文档 更多操作' }));
    expect(screen.queryByRole('button', { name: '编辑文档' })).toBeNull();
});
test('historical deliverables remain read-only', () => {
    const d = detail(); d.readOnly = true; d.config.outputs![0].usage = 'DELIVERABLE';
    Object.assign(d.outputs[0].materials![0], { sourceType: 'LOCAL_FILE', localFileRef: { relativePath: 'plan.md' } });
    mount(d); fireEvent.click(screen.getByRole('button', { name: '业务规则文档 更多操作' }));
    expect(screen.queryByRole('button', { name: '编辑文档' })).toBeNull();
});

test.each([['2 人天', '估时'], ['10/27–10/29', '排期']])('header value %s shows its label on hover', async (value, label) => {
    render(<ThemeProvider><WorkflowTaskMetadata workItem={{ ...task, estimateDays: 2, plannedStartAt: '2026-10-27', plannedEndAt: '2026-10-29' }} /></ThemeProvider>);
    fireEvent.mouseEnter(screen.getByText(value));
    expect(await screen.findByRole('tooltip')).toHaveProperty('textContent', label);
});

test.each([
    { usage: 'DELIVERABLE', readOnly: false, editable: true },
    { usage: 'REFERENCE', readOnly: false, editable: false },
    { usage: 'DELIVERABLE', readOnly: true, editable: false },
] as const)('preview editing shares card permissions: %j', ({ usage, readOnly, editable }) => {
    const d = detail(); d.readOnly = readOnly;
    d.config.outputs![0].usage = usage;
    Object.assign(d.outputs[0].materials![0], { sourceType: 'LOCAL_FILE', localFileRef: { relativePath: 'docs/file.md' } });
    mount(d);
    fireEvent.click(screen.getByRole('button', { name: '预览 业务规则文档 v1' }));
    expect(!!screen.queryByRole('button', { name: '预览编辑入口' })).toBe(editable);
});
test('card menu replaces edit with Finder while preview retains editing', async () => {
    const reveal = vi.spyOn(localDocuments, 'revealWorkflowDocument').mockResolvedValueOnce(undefined);
    const d = detail(); d.config.outputs![0].usage = 'DELIVERABLE';
    Object.assign(d.outputs[0].materials![0], { sourceType: 'LOCAL_FILE', localFileRef: { relativePath: 'docs/file.md' } });
    mount(d); fireEvent.click(screen.getByRole('button', { name: '业务规则文档 更多操作' }));
    expect(screen.queryByRole('button', { name: '编辑文档' })).toBeNull();
    expect(screen.getByRole('button', { name: '在 Finder 中显示' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '在 Finder 中显示' }));
    await waitFor(() => expect(reveal).toHaveBeenCalledWith(expect.objectContaining({ materialId: 'rule' })));
    reveal.mockRestore();
});

test.each([
    ['READY', 'manual.md', true],
    ['CONFIRMED', 'manual.md', false],
    ['READY', 'manual.pdf', false],
] as const)('manual file menu editing: %s %s', (status, name, editable) => {
    const d = detail(); d.step.status = status; d.initialized = true;
    Object.assign(d.outputs[0].materials![0], { sourceType: 'BROWSER_FILE', browserFile: { id: 'browser', name, size: 10, sha256: 'hash' } });
    mount(d); fireEvent.click(screen.getByRole('button', { name: '业务规则文档 更多操作' }));
    expect(screen.queryByRole('button', { name: '在 Finder 中显示' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '预览 业务规则文档 v1' }));
    expect(Boolean(screen.queryByRole('button', { name: '预览编辑入口' }))).toBe(editable);
});

test('Gateway-selected reference files keep rich editing in preview and Finder in the menu', () => {
    const d = detail();
    Object.assign(d.outputs[0].materials![0], { sourceType: 'GATEWAY_FILE', gatewayFile: { id: 'file', name: 'plan.md', path: '/docs/plan.md', workspaceRef: 'file_ref', gatewayId: 'gateway', size: 8, sha256: 'hash' } });
    mount(d);
    fireEvent.click(screen.getByRole('button', { name: '业务规则文档 更多操作' }));
    expect(screen.getByRole('button', { name: '在 Finder 中显示' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '编辑文档' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '预览 业务规则文档 v1' }));
    expect(screen.getByRole('button', { name: '预览编辑入口' })).toBeTruthy();
});

test.each(['one.html', 'one.jpg', 'all.ZIP'])('returned research %s exposes Finder and ZIP has no preview', async name => {
    const reveal = vi.spyOn(localDocuments, 'revealWorkflowDocument').mockResolvedValue(undefined);
    const d = detail();
    Object.assign(d.outputs[0].materials![0], { sourceType: 'EXTERNAL_RESEARCH', type: 'FILE', externalResearch: { relativePath: `reports/${name}` } });
    mount(d);
    if (name.endsWith('ZIP')) {
        expect(screen.queryByRole('button', { name: '预览 业务规则文档 v1' })).toBeNull();
        fireEvent.click(screen.getByRole('article', { name: '业务规则文档 · v1' }));
        expect(screen.queryByRole('dialog', { name: '文档预览测试' })).toBeNull();
    } else {
        fireEvent.click(screen.getByRole('button', { name: '预览 业务规则文档 v1' }));
        expect(screen.getByRole('dialog', { name: '文档预览测试' })).toBeTruthy();
    }
    fireEvent.click(screen.getByRole('button', { name: '业务规则文档 更多操作' }));
    fireEvent.click(screen.getByRole('button', { name: '在 Finder 中显示' }));
    await waitFor(() => expect(reveal).toHaveBeenCalledWith(expect.objectContaining({ sourceType: 'EXTERNAL_RESEARCH' })));
    reveal.mockRestore();
});
