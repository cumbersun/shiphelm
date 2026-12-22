import { ReplyFooter } from '../local-conversation/ReplyFooter';
const historyDisplay = { mode: 'LIST' as const, listField: 'requirements', titleField: 'title', linkField: 'url', onlyLinked: true, showRaw: false, emptyText: '未找到匹配的历史需求', filteredEmptyText: '暂无可打开的历史需求链接' };
import * as browserDocuments from './browserDocumentStore';
import { StrictMode, Fragment } from 'react';
import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ThemeProvider, showNotification } from '@gate/gate-ui';
import { markErrorToastShown } from '@/utils/errorToast';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { WorkItem } from '@/types/requirementWorkflow';
import type { StepDetail } from './runtimeApi';
import { DocumentStep } from './DocumentStep';
import { request } from '@/utils/request';
vi.mock('@gate/gate-ui', async original => ({ ...await original<typeof import('@gate/gate-ui')>(), showNotification: vi.fn() }));
vi.mock('../local-conversation/ExecutionWorkspace', () => ({ ExecutionWorkspace: ({ workflow }: { workflow: import('../local-conversation/ExecutionWorkspace').WorkflowConversationScope }) => <div>{workflow.externalStart}CLI 会话<section aria-label="回复 r"><ReplyFooter runId="r" /></section><section aria-label="回复 r2"><ReplyFooter runId="r2" /></section><button onClick={() => workflow.onOpenDocument?.('workflow-document:m', 'r')}>打开回复文档</button><button onClick={() => workflow.onOpenDocument?.('workflow-document:missing', 'r')}>打开未知文档</button><button onClick={(event) => { if (workflow.onOpenDocument?.('docs/button.html', 'r') === false) event.currentTarget.textContent = '交给 Gateway 打开'; }}>打开未登记 HTML</button></div> }));
vi.mock('../local-conversation/api', async original => ({ ...await original<typeof import('../local-conversation/api')>(), get: vi.fn().mockResolvedValue({ pending: { running: 0, queued: 0 } }) }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (value: unknown) => unknown) => select({ user: { userId: 'user' } }) }));
vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), post: vi.fn(), patch: vi.fn() } }));
const refetch = vi.fn(async () => {}), onConfirmed = vi.fn(async () => {});
let detail: StepDetail;
beforeEach(() => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    detail = { instanceVersion: 1, initialized: true, step: { id: 'step', nodeKey: 'n', stepOrder: 1, status: 'READY', inputRevision: 1, stateVersion: 2 }, config: { name: '编写方案', outputSchema: { title: '' }, stepGate: { classifyDocuments: true }, outputs: [{ id: 'prd', type: 'MARKDOWN', name: '方案', required: true }, { id: 'notes', type: 'TEXT', name: '参考' }] }, resolvedFormSchema: [], outputs: [{ id: 'out', outputId: 'prd', draftVersion: 1, draftValues: {}, materialVersion: 2, materials: [{ outputRecordId: 'out', materialId: 'm', contentVersion: 'run:r:prd', sourceType: 'RUN_INLINE', sourceRunId: 'r', outputId: 'prd', type: 'MARKDOWN', title: '方案', selected: false }] }, { id: 'out2', outputId: 'notes', draftVersion: 1, draftValues: {}, materialVersion: 1, materials: [] }] };
    vi.mocked(request.patch).mockResolvedValue({ data: {} }); vi.mocked(request.post).mockResolvedValue({ data: {} }); vi.mocked(request.get).mockResolvedValue({ data: { content: '# 真实文档正文' } });
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
function mount(editable = true, strict = false) {
    const Wrapper = strict ? StrictMode : Fragment;
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = () => <Wrapper><QueryClientProvider client={client}><ThemeProvider><DocumentStep workItem={{ id: 'task', requirementId: 'req', title: '任务', assigneeUserId: 'user' } as WorkItem} detail={detail} url="/step" editable={editable} initializing={false} initializationError="" retryInitialize={vi.fn()} refetch={refetch} onConfirmed={onConfirmed} /></ThemeProvider></QueryClientProvider></Wrapper>;
    const result = render(view());
    return { ...result, refreshView: () => result.rerender(view()) };
}
test('uses configured tabs, previews persisted document and adopts only through selection API', async () => {
    mount();
    fireEvent.click(screen.getByRole('tab', { name: '参考' }));
    expect(screen.getByText('暂无产物')).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: '方案' }));
    fireEvent.click(screen.getByRole('button', { name: '预览 方案 v1' }));
    await screen.findByRole('heading', { name: '真实文档正文' });
    expect(request.get).toHaveBeenCalledWith('/step/documents/content', { params: { outputRecordId: 'out', materialId: 'm', contentVersion: 'run:r:prd' } });
});
test('output menu removes adoption and does not change selection', async () => {
    mount(); fireEvent.click(screen.getByRole('button', { name: '方案 更多操作' }));
    expect(screen.queryByRole('button', { name: '预览文档' })).toBeNull();
    expect(screen.getByRole('button', { name: '预览 方案 v1' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /采纳到下一步/ })).toBeNull();
    expect(request.patch).not.toHaveBeenCalled(); expect(request.post).not.toHaveBeenCalled();
});
test('confirmation retry reuses exact selection versions even after uncertain response', async () => {
    vi.mocked(request.post).mockRejectedValueOnce(new Error('网络中断')).mockResolvedValue({ data: {} });
    mount(); fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    fireEvent.click(await screen.findByRole('button', { name: '重试确认' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
    const calls = vi.mocked(request.post).mock.calls;
    expect(calls[1]).toEqual(calls[0]);
    expect(calls[0][1]).toMatchObject({ expectedStepVersion: 2, materialVersions: { out: 2, out2: 1 } });
});
test('read-only output permits preview without adoption or confirmation', async () => {
    mount(false); fireEvent.click(screen.getByRole('button', { name: '方案 更多操作' }));
    expect(screen.queryByRole('button', { name: '预览文档' })).toBeNull();
    expect(screen.getByRole('button', { name: '预览 方案 v1' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /采纳/ })).toBeNull();
    expect(screen.queryByRole('button', { name: '确认并继续' })).toBeNull();
});
test('HTML preview uses the shared isolated sandbox without same-origin or network access', async () => {
    detail.outputs[0].materials![0].type = 'HTML';
    vi.mocked(request.get).mockResolvedValue({ data: { content: '<h1>HTML正文</h1><script>alert(1)</script>' } });
    mount(); fireEvent.click(within(screen.getByRole('article', { name: '方案 · v1' })).getByRole('button', { name: '预览 方案 v1' }));
    await waitFor(() => expect(document.querySelector('iframe')?.getAttribute('srcdoc')).toContain('HTML正文'));
    const iframe = document.querySelector('iframe')!;
    expect(iframe.getAttribute('sandbox')).toBe('allow-scripts');
    expect(iframe.getAttribute('srcdoc')).toContain("connect-src 'none'");
    expect(iframe.getAttribute('srcdoc')).toContain("frame-src 'none'");
});

vi.mock('./localDocuments', async original => ({ ...await original<typeof import('./localDocuments')>(), readWorkflowLocalDocument: vi.fn(), checkWorkflowDocuments: vi.fn(async () => {}) }));
import { checkWorkflowDocuments, readWorkflowLocalDocument } from './localDocuments';
function localMaterial(registered = false) {
    Object.assign(detail.outputs[0].materials![0], { sourceType: 'LOCAL_FILE', gatewayId: 'gateway', workspaceRef: 'workspace', conversationId: 'conversation', localFileRef: { relativePath: 'docs/plan.md', evidence: { kind: 'reply_link' } }, ...(registered ? { artifactId: 'artifact' } : {}) });
}
test('MATERIALS registers readable files using metadata only, then previews through Gateway', async () => {
    localMaterial();
    vi.mocked(readWorkflowLocalDocument).mockResolvedValue({ root: '/project', content: '# 本地文件正文', sha256: 'original-hash' });
    mount();
    await waitFor(() => expect(request.post).toHaveBeenCalledWith('/step/documents/register', { outputRecordId: 'out', materialId: 'm', contentVersion: 'run:r:prd', expectedInputRevision: 1, root: '/project' }, { skipErrorToast: true }));
    expect(JSON.stringify(vi.mocked(request.post).mock.calls)).not.toContain('本地文件正文');
    fireEvent.click(screen.getByRole('button', { name: '预览 方案 v1' }));
    await screen.findByRole('heading', { name: '本地文件正文' });
    expect(request.get).not.toHaveBeenCalled();
});
test('MATERIALS read failure remains retryable and cannot register', async () => {
    localMaterial();
    vi.mocked(readWorkflowLocalDocument).mockRejectedValueOnce(new Error('读取失败')).mockResolvedValue({ root: '/project', content: '# 本地文档' });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: /^重试$/ }));
    await waitFor(() => expect(request.post).toHaveBeenCalledWith('/step/documents/register', expect.anything(), { skipErrorToast: true }));
    expect(request.patch).not.toHaveBeenCalled();
});
test('registered files remain usable without a selection endpoint', async () => {
    localMaterial(true); vi.mocked(readWorkflowLocalDocument).mockResolvedValue({ root: '/project', content: '# 文档' });
    mount(); fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalled());
    expect(readWorkflowLocalDocument).toHaveBeenCalledWith(detail.outputs[0].materials![0], true);
    expect(request.patch).not.toHaveBeenCalled();
});

test('deleted unselected old version does not block confirmation of the adopted replacement', async () => {
    localMaterial(true);
    const old = detail.outputs[0].materials![0];
    const replacement = { ...old, materialId: 'new', title: '新方案', selected: true };
    detail.outputs[0].materials!.push(replacement);
    vi.mocked(readWorkflowLocalDocument).mockImplementation(async m => { if (m.materialId === 'm') throw new Error('旧文件已删除'); return {root: '/project', content: '替代文件'}; });
    mount();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
    expect(checkWorkflowDocuments).not.toHaveBeenCalled();
    expect(readWorkflowLocalDocument).toHaveBeenCalledWith(replacement, true);
});
test('required output accepts one readable replacement even without adopting it', async () => {
    localMaterial(true);
    detail.outputs[0].materials!.push({ ...detail.outputs[0].materials![0], materialId: 'new', title: '新方案' });
    vi.mocked(readWorkflowLocalDocument).mockImplementation(async (m) => { if (m.materialId === 'm') throw new Error('旧文件已删除'); return { root: '/project', content: '新方案' }; });
    mount();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
    expect(readWorkflowLocalDocument).toHaveBeenCalledTimes(2);
});
test('required output with no readable version still blocks confirmation', async () => {
    localMaterial(true);
    vi.mocked(readWorkflowLocalDocument).mockRejectedValue(new Error('已删除'));
    mount(); fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    expect((await screen.findByText('已删除')).closest('main')).toBeTruthy();
    expect(request.post).not.toHaveBeenCalled();
});
test('legacy selected flag does not override current file availability', async () => {
    localMaterial(true); detail.outputs[0].materials![0].selected = true;
    detail.outputs[0].materials!.push({ ...detail.outputs[0].materials![0], materialId: 'new', title: '替代文件', selected: false });
    vi.mocked(readWorkflowLocalDocument).mockImplementation(async m => { if (m.materialId === 'm') throw new Error('已删除'); return {root:'/project',content:'替代'}; });
    mount(); fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalled()); expect(checkWorkflowDocuments).not.toHaveBeenCalled();
});
for (const strict of [false, true]) {
    test(`registration failure remains retryable after output polling (StrictMode=${strict})`, async () => {
        localMaterial();
        let reject!: (error: Error) => void;
        vi.mocked(readWorkflowLocalDocument).mockImplementationOnce(() => new Promise((_, no) => { reject = no; })).mockResolvedValue({ root: '/project', content: '# 方案' });
        const view = mount(true, strict);
        await waitFor(() => expect(readWorkflowLocalDocument).toHaveBeenCalledOnce());
        detail = { ...detail, outputs: detail.outputs.map((o) => ({ ...o, materialVersion: (o.materialVersion || 0) + 1 })) };
        view.refreshView();
        await act(async () => { reject(new Error('读取失败，请重试')); });
        const retry = await screen.findByRole('button', { name: /^重试$/ });
        expect(request.post).not.toHaveBeenCalled();
        fireEvent.click(retry);
        await waitFor(() => expect(request.post).toHaveBeenCalledWith('/step/documents/register', expect.anything(), { skipErrorToast: true }));
        await waitFor(() => expect(screen.queryByRole('button', { name: /^重试$/ })).toBeNull());
    });
}
test('registration endpoint failure keeps its retry button through multiple retries', async () => {
    localMaterial();
    vi.mocked(readWorkflowLocalDocument).mockResolvedValue({ root: '/project', content: '# 方案' });
    vi.mocked(request.post).mockRejectedValueOnce(new Error('登记失败')).mockRejectedValueOnce(new Error('再次失败')).mockResolvedValue({ data: {} });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: /^重试$/ }));
    await waitFor(() => expect(request.post).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.getByRole('button', { name: /^重试$/ }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: /^重试$/ }));
    await waitFor(() => expect(request.post).toHaveBeenCalledTimes(3));
    await waitFor(() => expect(screen.queryByRole('button', { name: /^重试$/ })).toBeNull());
});

test.each([false, true])('chat document links use the same preview as the compact original card (local=%s)', async (local) => {
    if (local) { localMaterial(true); vi.mocked(readWorkflowLocalDocument).mockResolvedValue({ root: '/project', content: '# 真实文档正文' }); }
    mount();
    expect(document.querySelector('.wf-material-actions')).toBeTruthy();
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: '采纳到下一步' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '打开回复文档' }));
    await screen.findByRole('heading', { name: '真实文档正文' });
});
test('missing internal material links show a refresh error', async () => {
    mount();
    fireEvent.click(screen.getByRole('button', { name: '打开未知文档' }));
    await screen.findByText('当前列表中未找到这份文档，请刷新文档列表后再打开。');
    expect(request.get).not.toHaveBeenCalled();
});

test('upstream references do not occupy the current output panel or its category tabs', () => {
    detail.upstreamDocuments = [{ ...detail.outputs[0].materials![0], materialId: 'upstream', title: '上游方案', selected: true }];
    detail.outputs[0].materials = [];
    mount();
    expect(screen.queryByRole('region', { name: '已引用文档' })).toBeNull();
    expect(document.querySelector('.wf-document-add-empty')).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: '参考' }));
    expect(screen.queryByRole('button', { name: '预览 上游方案 v1' })).toBeNull();
    expect(request.patch).not.toHaveBeenCalled();
    expect(request.post).not.toHaveBeenCalled();
});


test('uninitialized read-only document step waits without a loading indicator', () => {
    detail.initialized = false; detail.outputs = [];
    mount(false);
    expect(screen.getByText('等待经办人准备文档产物')).toBeTruthy();
    expect(screen.queryByRole('status')).toBeNull();
    expect(request.post).not.toHaveBeenCalled();
});
test('empty document list keeps category tabs and add guidance', () => {
    detail.outputs = [];
    mount();
    expect(document.querySelector('.wf-document-add-empty')).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: '参考' }));
    expect(document.querySelector('.wf-document-add-empty')).toBeTruthy();
    expect(document.querySelector('.wf-result-scroll img')).toBeNull();
});


test('adoption recovers failed registration and uses refreshed material version before confirmation', async () => {
    localMaterial();
    vi.mocked(readWorkflowLocalDocument).mockResolvedValue({ root: '/project', content: '# 已有文档' });
    vi.mocked(request.post).mockRejectedValueOnce(new Error('文档缺少有效文件链接证据，请让 AI 补充 Markdown 链接')).mockResolvedValue({ data: {} });
    const latest = { ...detail, outputs: detail.outputs.map((o) => ({ ...o, materialVersion: 7, materials: o.materials?.map((m) => ({ ...m, artifactId: 'registered' })) })) };
    vi.mocked(request.get).mockResolvedValue({ data: latest });
    const view = mount();
    const notice = await screen.findByText(/文件已读取，但暂时无法关联/);
    expect(notice.closest("main")).toBeTruthy();
    expect(document.querySelector(".wf-result-scroll [role=alert]")).toBeNull();
    expect(screen.queryByText(/Markdown 链接/)).toBeNull();
    fireEvent.click(await screen.findByRole('button', { name: /^重试$/ }));
    await waitFor(() => expect(request.post).toHaveBeenCalledTimes(2));
    expect(request.patch).not.toHaveBeenCalled();
    detail = latest; detail.outputs[0].materialVersion = 8; detail.outputs[0].materials![0].selected = true;
    view.refreshView();
    await waitFor(() => expect(screen.getByRole('button', { name: '确认并继续' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
    expect(request.post).toHaveBeenCalledWith('/step/documents/confirm', expect.objectContaining({ materialVersions: { out: 8, out2: 7 } }));
});

test('registration in progress is visible and repeated retry is disabled', async () => {
    localMaterial();
    let resolve!: (value: { root: string; content: string }) => void;
    vi.mocked(readWorkflowLocalDocument).mockRejectedValueOnce(new Error('暂时无法读取')).mockImplementationOnce(() => new Promise((yes) => { resolve = yes; }));
    mount();
    fireEvent.click(await screen.findByRole('button', { name: /^重试$/ }));
    await screen.findByText(/正在准备文档/);
    expect(screen.getByRole('button', { name: /^重试$/ }).hasAttribute('disabled')).toBe(true);
    await act(async () => { resolve({ root: '/project', content: '# 恢复' }); });
    await waitFor(() => expect(screen.queryByRole('button', { name: /^重试$/ })).toBeNull());
});

test('confirm shows button loading through submission and refresh, prevents duplicates and recovers on failure', async () => {
    let reject!: (reason: Error) => void;
    vi.mocked(request.post).mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail; }));
    mount();
    const button = screen.getByRole('button', { name: '确认并继续' });
    fireEvent.click(button);
    expect(within(button).getByRole('status', { name: '正在确认' })).toBeTruthy();
    expect(button.getAttribute('aria-busy')).toBe('true');
    expect(button.hasAttribute('disabled')).toBe(true);
    fireEvent.click(button);
    await waitFor(() => expect(request.post).toHaveBeenCalledOnce());
    await act(async () => reject(new Error('网络中断')));
    await waitFor(() => expect(button.getAttribute('aria-busy')).toBe('false'));
    expect(button.hasAttribute('disabled')).toBe(false);
    expect(screen.queryByRole('status', { name: '正在确认' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重试确认' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
});

test('empty documents require explicit skip confirmation and cancellation does not submit', async () => {
    detail.config.stepGate.allowEmptyDocuments = true;
    detail.outputs.forEach(output => { output.materials = []; });
    mount();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    expect(await screen.findByText('当前节点没有文档产物，是否直接跳过并进入下一步？')).toBeTruthy();
    expect(request.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '跳过当前节点' })).toBeNull());
    expect(request.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    vi.mocked(request.post).mockRejectedValueOnce(new Error('网络中断'));
    fireEvent.click(await screen.findByRole('button', { name: '跳过并继续' }));
    fireEvent.click(await screen.findByRole('button', { name: '重试确认' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
    const calls = vi.mocked(request.post).mock.calls;
    expect(calls[0][1]).toMatchObject({ skipEmptyDocuments: true, materialVersions: { out: 2, out2: 1 } });
    expect(calls[1]).toEqual(calls[0]);
});
test.each([false, true])('one document confirms despite empty required categories (skip=%s)', async (allowSkip) => {
    detail.config.stepGate.allowEmptyDocuments = allowSkip;
    detail.config.outputs![1].required = true;
    mount(); fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
    expect(screen.queryByRole('button', { name: '跳过并继续' })).toBeNull();
});
test.each([false, true])('empty documents block without skip regardless of required flags (%s)', async (required) => {
    detail.config.outputs!.forEach(output => { output.required = required; });
    detail.outputs.forEach(output => { output.materials = []; });
    mount(); fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(showNotification).toHaveBeenCalledWith({ type: 'error', message: '请添加至少一份可读取的文档' }));
    expect(screen.queryByText('请添加至少一份可读取的文档')).toBeNull();
    expect(request.post).not.toHaveBeenCalled();
    expect(onConfirmed).not.toHaveBeenCalled();
});

test.each([false, true])('server missing-document rejection stays toast-only without advancing (already shown=%s)', async (shown) => {
    const error = Object.assign(new Error('请添加至少一份可读取的文档'), { apiCode: 'REQUIRED_DOCUMENT_MISSING', status: 422 });
    vi.mocked(request.post).mockRejectedValue(shown ? markErrorToastShown(error) : error);
    mount(); fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(refetch).toHaveBeenCalled());
    if (shown) expect(showNotification).not.toHaveBeenCalled();
    else expect(showNotification).toHaveBeenCalledExactlyOnceWith({ type: 'error', message: error.message });
    expect(screen.queryByText(error.message)).toBeNull();
    expect(onConfirmed).not.toHaveBeenCalled();
});

test('manual Lark material satisfies required output and confirms without any AI run', async () => {
    detail.outputs[0].materials = [{ outputRecordId: 'out', materialId: 'manual', contentVersion: 'v1', sourceType: 'REQUIREMENT_ARTIFACT', sourceRunId: '', outputId: 'prd', type: 'FILE', title: '在线方案', selected: true, manualArtifact: { id: 'artifact', requirementId: 'req', kind: 'LINK', title: '在线方案', fileName: '', url: 'https://test.feishu.cn/docx/abc', version: 'v1' } }];
    detail.config.outputs![0].type = 'FILE';
    mount();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
    expect(request.post).toHaveBeenCalledTimes(1);
    expect(request.post).toHaveBeenCalledWith('/step/documents/confirm', expect.objectContaining({ materialVersions: { out: 2, out2: 1 } }));
});

test('manual Lark click opens externally without a preview or content request', async () => {
    detail.config.stepGate.classifyDocuments = false;
    detail.outputs[0].materials = [{ outputRecordId: 'out', materialId: 'manual', contentVersion: 'v1', sourceType: 'REQUIREMENT_ARTIFACT', sourceRunId: '', outputId: 'prd', type: 'FILE', title: '在线方案', selected: true, manualArtifact: { id: 'artifact', requirementId: 'req', kind: 'LINK', title: '在线方案', fileName: '', url: 'https://test.feishu.cn/docx/abc', version: 'v1' } }];
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    mount();
    const card = screen.getByRole('article', { name: '在线方案 · v1' });
    expect(card.textContent).toContain('在线方案');
    expect(card.querySelector('[data-document-icon="link"]')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '预览 在线方案 v1' }));
    expect(open).toHaveBeenCalledWith('https://test.feishu.cn/docx/abc', '_blank', 'noopener,noreferrer');
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '在线方案 更多操作' }));
    expect(screen.queryByRole('button', { name: '预览文档' })).toBeNull();
    expect(screen.queryByRole('button', { name: '下载文件' })).toBeNull();
    expect(open).toHaveBeenCalledTimes(1);
    expect(screen.getAllByRole('dialog')).toEqual([screen.getByRole('dialog', { name: '在线方案 操作' })]);
    open.mockRestore();
    expect(request.get).not.toHaveBeenCalled();
});

test('local browser file must be readable before confirming, and confirmation never uploads it', async () => {
    detail.outputs[0].materials = [{ outputRecordId: 'out', materialId: 'local', contentVersion: 'hash', sourceType: 'BROWSER_FILE', sourceRunId: '', outputId: 'prd', type: 'FILE', title: 'local.md', selected: true, browserFile: { id: 'local', name: 'local.md', size: 3, sha256: 'hash' } }];
    detail.config.outputs![0].type = 'FILE';
    const read = vi.spyOn(browserDocuments, 'readBrowserDocument').mockRejectedValueOnce(new Error('missing')).mockResolvedValue(new File(['abc'], 'local.md'));
    mount();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await screen.findByRole('alert');
    expect(request.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
    expect(request.post).toHaveBeenCalledTimes(1);
    expect(vi.mocked(request.post).mock.calls[0][0]).toBe('/step/documents/confirm');
    read.mockRestore();
});


test('document add menu sits in the node heading and permits links for Markdown', async () => {
    mount();
    const header = screen.getByRole('heading', { name: '编写方案' }).closest('header')!;
    fireEvent.click(within(header).getByRole('button', { name: '添加文档' }));
    expect(await screen.findByRole('button', { name: '添加本地文件' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '添加 Lark 文档链接' }).hasAttribute('disabled')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '添加本地文件' }));
    expect(await screen.findByRole('textbox', { name: '文档名称' })).toBeTruthy();
    expect(request.post).not.toHaveBeenCalled();
});

test('empty node offers non-interactive guidance and only the header add action', async () => {
    const material = detail.outputs[0].materials![0];
    detail.outputs[0].materials = [];
    detail.config.outputs![0].type = 'FILE';
    const view = mount();
    const empty = document.querySelector('.wf-document-add-empty')!;
    expect(within(empty as HTMLElement).queryByText('支持右上角手动添加')).toBeNull();
    expect(within(empty as HTMLElement).queryByRole('button')).toBeNull();
    expect(screen.getAllByRole('button', { name: '添加文档' })).toHaveLength(1);
    fireEvent.click(screen.getByRole('button', { name: '添加文档' }));
    fireEvent.click(await screen.findByRole('button', { name: '添加 Lark 文档链接' }));
    expect(await screen.findByRole('textbox', { name: 'Lark 文档链接' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    detail.outputs[0].materials = [material];
    view.refreshView();
    expect(document.querySelector('.wf-document-add-empty')).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: '参考' }));
    expect(screen.getByText('暂无产物')).toBeTruthy();
    expect(document.querySelector('.wf-document-add-empty')).toBeNull();
    expect(screen.getAllByRole('button', { name: '添加文档' })).toHaveLength(1);
});

test('completed or uninitialized nodes do not offer document add entries', () => {
    detail.step.status = 'CONFIRMED';
    detail.outputs[0].materials = [];
    const view = mount(false);
    expect(screen.queryByRole('button', { name: '添加文档' })).toBeNull();
    detail.step.status = 'READY'; detail.initialized = false;
    view.refreshView();
    expect(screen.queryByRole('button', { name: '添加文档' })).toBeNull();
});

test('manual file icon follows actual filename instead of configured Markdown type', () => {
    detail.config.stepGate.classifyDocuments = false;
    detail.outputs[0].materials = [{ outputRecordId: 'out', materialId: 'local', contentVersion: 'hash', sourceType: 'BROWSER_FILE', sourceRunId: '', outputId: 'prd', type: 'MARKDOWN', title: '本地方案', selected: false, browserFile: { id: 'local', name: 'plan.html', size: 3, sha256: 'hash' } }];
    mount();
    const card = screen.getByRole('article', { name: '本地方案 · v1' });
    expect(card.querySelector('[data-document-icon="html"]')).toBeTruthy();
    expect(card.querySelector('[data-document-icon="file"]')).toBeNull();
    expect(card.textContent).not.toContain('Lark 链接');
});

test('shows one current card and keeps protected revisions accessible through version history', async () => {
    const original = detail.outputs[0].materials![0];
    original.supersededBy = 'm2'; original.revision = 1; original.title = '历史方案';
    detail.outputs[0].materials!.push({ ...original, materialId: 'm2', contentVersion: 'v2', supersededBy: undefined, revision: 2, title: '当前方案' });
    mount(false);
    expect(screen.queryByRole('button', { name: '历史方案 更多操作' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '当前方案 更多操作' }));
    fireEvent.click(await screen.findByRole('button', { name: '版本记录' }));
    fireEvent.click(await screen.findByRole('button', { name: 'v1 · 历史方案 · 历史版本' }));
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/step/documents/content', expect.objectContaining({ params: { outputRecordId: 'out', materialId: 'm', contentVersion: 'run:r:prd' } })));
});

test('same-name independent documents start at v1 instead of using their array index as version', () => {
    detail.config.stepGate.classifyDocuments = false;
    detail.outputs[0].materials!.push({ ...detail.outputs[0].materials![0], materialId: 'another', title: '独立方案' });
    mount(false);
    expect(screen.getAllByText(/方案 · V1/)).toHaveLength(2);
    expect(screen.queryByText(/方案 · V2/)).toBeNull();
});

test('registers a new content version even when the material ID stays unchanged', async () => {
    localMaterial();
    vi.mocked(readWorkflowLocalDocument).mockResolvedValue({ root: '/project', content: '# 内容' });
    const { refreshView } = mount();
    await waitFor(() => expect(refetch).toHaveBeenCalledOnce());
    detail = { ...detail, outputs: detail.outputs.map(o => ({ ...o, materials: o.materials?.map(m => ({ ...m, contentVersion: 'run:r2:prd', sourceRunId: 'r2', revision: 2 })) })) };
    refreshView();
    await waitFor(() => expect(request.post).toHaveBeenCalledWith('/step/documents/register', expect.objectContaining({ materialId: 'm', contentVersion: 'run:r2:prd' }), { skipErrorToast: true }));
    await waitFor(() => expect(refetch).toHaveBeenCalledTimes(2));
});

const gatewayDisconnected = '请连接生成文档时使用的本地工具（Gateway），然后重试';
test.each([true, false])('Gateway disconnection explains how to reconnect without asking to add files (registered=%s)', async registered => {
    localMaterial(registered);
    vi.mocked(readWorkflowLocalDocument).mockRejectedValue(new Error(gatewayDisconnected));
    mount();
    if (!registered) await screen.findByText(new RegExp('请连接生成文档时使用的本地工具'));
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(screen.getAllByText(gatewayDisconnected).some(el => el.closest('main'))).toBe(true));
    expect(screen.queryByText('请添加至少一份可读取的文档')).toBeNull();
    expect(screen.getByRole('button', { name: '方案 更多操作' })).toBeTruthy();
    expect(request.post).not.toHaveBeenCalled();
});
test('an online Lark link still permits confirmation when another local document Gateway is offline', async () => {
    localMaterial(true);
    vi.mocked(readWorkflowLocalDocument).mockRejectedValue(new Error(gatewayDisconnected));
    detail.outputs[0].materials!.push({ ...detail.outputs[0].materials![0], materialId: 'link', sourceType: 'REQUIREMENT_ARTIFACT', title: '在线文档', manualArtifact: { id: 'link', requirementId: 'req', kind: 'LINK', fileName: '', title: '在线文档', url: 'https://test.feishu.cn/docx/abc', version: '1' } });
    mount();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onConfirmed).toHaveBeenCalledOnce());
    expect(screen.queryByText(gatewayDisconnected)).toBeNull();
});

test('mixed node shows JSON requirement links beside documents without adding file references', () => {
    detail.config.outputs!.push({ id: 'history', type: 'JSON', name: '历史需求' });
    detail.outputs.push({ id: 'json-out', outputId: 'history', draftVersion: 1, draftValues: {}, materialVersion: 2, structuredData: { display: historyDisplay, requirements: [{ title: '历史方案需求', url: 'https://codriver.example/requirements/1' }] } });
    mount();
    expect(screen.getByRole('link', { name: '历史方案需求' }).getAttribute('href')).toBe('https://codriver.example/requirements/1');
    expect(screen.getByRole('button', { name: '预览 方案 v1' })).toBeTruthy();
    const tabs = screen.getByRole('tablist');
    const list = screen.getByRole('region', { name: '历史需求' });
    expect(tabs.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: '历史需求' }));
    expect(screen.getByRole('link', { name: '历史方案需求' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '预览 方案 v1' })).toBeNull();
    expect(screen.queryByText('当前分类暂无文档')).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: '方案' }));
    expect(screen.queryByRole('link', { name: '历史方案需求' })).toBeNull();
    expect(screen.getByRole('button', { name: '预览 方案 v1' })).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: '全部' }));
    expect(screen.getByRole('link', { name: '历史方案需求' })).toBeTruthy();
    expect(request.get).not.toHaveBeenCalled();
});

test('JSON-only nodes retain category tabs and show an empty state when all links are missing', () => {
    detail.config.outputs = [{ id: 'history', type: 'JSON', name: '历史需求' }];
    detail.outputs = [{ id: 'j', outputId: 'history', draftVersion: 1, draftValues: {}, structuredData: { display: historyDisplay, requirements: [{ title: '链接待补充', url: '', reference: '缺少真实需求 UUID' }] } }];
    mount();
    fireEvent.click(screen.getByRole('tab', { name: '历史需求' }));
    expect(screen.queryByText('链接待补充')).toBeNull();
    expect(screen.queryByText('参考内容：缺少真实需求 UUID')).toBeNull();
    expect(screen.queryByText('暂无可打开的历史需求链接')).toBeNull();
    expect(screen.getAllByText('暂无产物')).toHaveLength(1);
    expect(screen.queryByText('查看完整 JSON')).toBeNull();
    expect(screen.queryByText('暂无文档产物')).toBeNull();
    expect(screen.queryByRole('region', { name: '历史需求' })).toBeNull();
});

test('all omits ungenerated JSON when a file exists, while its category shows pending state', () => {
    detail.config.outputs!.push({ id: 'history', type: 'JSON', name: '历史需求' });
    detail.outputs.push({ outputId: 'history', draftVersion: 1, draftValues: {} });
    mount();
    expect(screen.getByRole('button', { name: '预览 方案 v1' })).toBeTruthy();
    expect(screen.queryByRole('region', { name: '历史需求' })).toBeNull();
    expect(screen.queryByText('暂无产物')).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: '历史需求' }));
    expect(screen.getAllByText('暂无产物')).toHaveLength(1);
    expect(screen.queryByRole('heading', { name: '历史需求' })).toBeNull();
    expect(screen.queryByText('当前分类暂无文档')).toBeNull();
});
test('pending and empty JSON share one unified empty state', () => {
    detail.outputs.forEach(output => { output.materials = []; });
    detail.config.outputs!.push({ id: 'history', type: 'JSON', name: '历史需求' });
    detail.outputs.push({ outputId: 'history', draftVersion: 1, draftValues: {} });
    const view = mount();
    expect(screen.getAllByText('暂无产物')).toHaveLength(1);
    expect(screen.queryByText('暂无历史需求')).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: '历史需求' }));
    expect(screen.getAllByText('暂无产物')).toHaveLength(1);
    detail.outputs[2].structuredData = { display: historyDisplay, requirements: [], limitations: ['检索完成'] };
    view.refreshView();
    expect(screen.queryByText('未找到匹配的历史需求')).toBeNull();
    expect(screen.getAllByText('暂无产物')).toHaveLength(1);
    expect(screen.queryByText('暂无历史需求')).toBeNull();
    expect(screen.queryByRole('heading', { name: '历史需求' })).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: '全部' }));
    expect(screen.queryByText('未找到匹配的历史需求')).toBeNull();
    expect(screen.getAllByText('暂无产物')).toHaveLength(1);
});
test('JSON-only pending node uses the same single all-empty state', () => {
    detail.config.outputs = [{ id: 'history', type: 'JSON', name: '历史需求' }];
    detail.outputs = [{ outputId: 'history', draftVersion: 1, draftValues: {} }];
    mount();
    expect(screen.getAllByText('暂无产物')).toHaveLength(1);
    expect(screen.queryByText('暂无历史需求')).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: '历史需求' }));
    expect(screen.getAllByText('暂无产物')).toHaveLength(1);
});

test('flat document nodes hide category tabs and show a fixed document icon and extension', () => {
    detail.config.stepGate.classifyDocuments = false;
    mount();
    expect(screen.queryByRole('tablist', { name: '文档分类' })).toBeNull();
    expect(screen.getByText('方案.md')).toBeTruthy();
    expect(document.querySelector('[data-document-icon="file"]')).toBeTruthy();
    expect(screen.getByText('方案 · V1')).toBeTruthy();
});

test('classified nodes show category badges without file icons or version metadata', () => {
    detail.config.stepGate.classifyDocuments = true;
    mount();
    const card = screen.getByRole('article', { name: '方案 · v1' });
    expect(within(card).getByText('方案.md')).toBeTruthy();
    expect(within(card).getByText('方案')).toBeTruthy();
    expect(card.querySelector('[data-document-icon]')).toBeNull();
    expect(card.querySelector('.wf-material-meta')).toBeNull();
});

 test('unregistered local HTML falls through to the Gateway file opener', () => {
    mount();
    fireEvent.click(screen.getByRole('button', { name: '打开未登记 HTML' }));
    expect(screen.getByRole('button', { name: '交给 Gateway 打开' })).toBeTruthy();
    expect(screen.queryByText('当前列表中未找到这份文档，请刷新文档列表后再打开。')).toBeNull();
 });


test('right panel only shows current outputs, without upstream references', () => {
    detail.upstreamDocuments = [{ outputRecordId: 'prior', materialId: 'prior-doc', contentVersion: 'v1', sourceType: 'RUN_INLINE', sourceRunId: 'prior-run', outputId: 'prior', type: 'TEXT', title: '不在右侧显示的引用', selected: true }];
    mount();
    expect(screen.queryByRole('region', { name: '已引用文档' })).toBeNull();
    expect(screen.queryByText('不在右侧显示的引用')).toBeNull();
    expect(screen.getByRole('button', { name: '预览 方案 v1' })).toBeTruthy();
});

test.each(['FILE', 'LINK'])('document cards show configurable metadata for %s without changing open behavior', async kind => {
    const material = detail.outputs[0].materials![0];
    material.metadata = { arbitrary: '本次需求的业务依据', internal: '不要显示' };
    material.display = { detailFields: [{ field: 'arbitrary', label: '关联说明' }] };
    if (kind === 'LINK') material.manualArtifact = { id: 'a', requirementId: 'req', kind: 'LINK', title: '方案', fileName: '', url: 'https://example.larksuite.com/docx/a', version: 'v1' };
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    try {
        mount();
        expect(screen.getByText('关联说明：本次需求的业务依据')).toBeTruthy();
        expect(screen.queryByText('不要显示')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '预览 方案 v1' }));
        if (kind === 'LINK') expect(open).toHaveBeenCalledWith('https://example.larksuite.com/docx/a', '_blank', 'noopener,noreferrer');
        else await screen.findByRole('heading', { name: '真实文档正文' });
    } finally { open.mockRestore(); }
});

test('projection feedback is attached to the matching reply, not the result panel, and clears after repair', () => {
    detail.aiProjection = { runId: 'r', status: 'FAILED', error: '产品文档未返回文件引用', repairState: 'QUEUED' };
    const view = mount();
    const panel = screen.getByRole('region', { name: 'Workflow 文档产物' });
    expect(within(panel).queryByRole('alert')).toBeNull();
    expect(screen.getByRole('alert').textContent).toContain('产品文档未返回文件引用');
    expect(screen.getByText('正在自动修复产物格式（仅一次），已保存的产物会保留。')).toBeTruthy();
    expect(screen.getByRole('button', { name: '预览 方案 v1' })).toBeTruthy();
    detail.aiProjection = { runId: 'another-run', status: 'FAILED', error: '其他会话错误' };
    view.refreshView();
    expect(screen.queryByRole('alert')).toBeNull();
    detail.aiProjection = { runId: 'r', status: 'SUCCEEDED' };
    view.refreshView();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByText('正在自动修复产物格式（仅一次），已保存的产物会保留。')).toBeNull();
});

test('empty JSON contributes no placeholder or notes alongside a saved file', () => {
    detail.config.outputs!.push({ id: 'history', type: 'JSON', name: '历史需求' });
    detail.outputs.push({ outputId: 'history', draftVersion: 1, draftValues: {}, structuredData: { display: historyDisplay, requirements: [], limitations: ['检索限制'] } });
    mount();
    expect(screen.getByRole('button', { name: '预览 方案 v1' })).toBeTruthy();
    expect(screen.queryByText('暂无产物')).toBeNull();
    expect(screen.queryByText('未找到匹配的历史需求')).toBeNull();
    expect(screen.queryByText('检索限制')).toBeNull();
});

test('generated external link uses the material card with metadata and does not read or upload a file', () => {
    detail.outputs[0].materials = [{ ...detail.outputs[0].materials![0], sourceType: 'EXTERNAL_LINK', type: 'FILE', title: '相关事项', url: 'https://example.com/item', metadata: { why: '流程相关' }, display: { detailFields: [{ field: 'why', label: '关联说明' }] } }];
    mount();
    const link = screen.getByRole('link', { name: /相关事项/ });
    expect(link.getAttribute('href')).toBe('https://example.com/item');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(screen.getByText('关联说明：流程相关')).toBeTruthy();
    expect(request.get).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '上传到需求文档' })).toBeNull();
});

vi.mock('../requirement-lifecycle/RequirementDetailPreviewDrawer', () => ({ RequirementDetailPreviewDrawer: ({ requirementId, onOpenChange }: { requirementId: string; onOpenChange: (open: boolean) => void }) => <div role="dialog" aria-label={requirementId}><button onClick={() => onOpenChange(false)}>关闭需求预览</button></div> }));

test('link materials open requirements regardless of category and preserve the workflow on close', async () => {
    const id = '358e9d98-d4e1-4d2e-a179-aa2989668fc9';
    detail.config.outputs![0].name = '任意参考资料';
    detail.outputs[0].materials = [{ ...detail.outputs[0].materials![0], sourceType: 'EXTERNAL_LINK', type: 'FILE', title: '相关事项', url: 'https://gate-codriver-test.gatexsecurity.com/project-space/requirements-v2?viewId=system_all&requirementId=' + id, metadata: { why: '流程相关' }, display: { detailFields: [{ field: 'why', label: '关联说明' }] } }];
    const location = window.location.href;
    mount();
    const link = screen.getByRole('link', { name: /相关事项/ });
    expect(link.contains(screen.getByText('关联说明：流程相关'))).toBe(true);
    fireEvent.click(screen.getByText('关联说明：流程相关'));
    expect(await screen.findByRole('dialog', { name: id })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭需求预览' }));
    expect(screen.queryByRole('dialog', { name: id })).toBeNull();
    expect(screen.getByRole('link', { name: /相关事项/ })).toBeTruthy();
    expect(window.location.href).toBe(location);
    expect(request.get).not.toHaveBeenCalled();
    expect(request.post).not.toHaveBeenCalled();
});

test.each([{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }])('modified material link click retains native navigation: %o', modifiers => {
    detail.outputs[0].materials = [{ ...detail.outputs[0].materials![0], sourceType: 'EXTERNAL_LINK', type: 'FILE', title: '相关事项', url: 'https://gate-codriver-test.gatexsecurity.com/project-space/requirements-v2?requirementId=358e9d98-d4e1-4d2e-a179-aa2989668fc9' }];
    mount();
    expect(fireEvent.click(screen.getByRole('link', { name: /相关事项/ }), modifiers)).toBe(true);
    expect(screen.queryByRole('dialog')).toBeNull();
});

test('ordinary external material links retain native new-tab navigation', () => {
    detail.outputs[0].materials = [{ ...detail.outputs[0].materials![0], sourceType: 'EXTERNAL_LINK', type: 'FILE', title: '外部资料', url: 'https://example.com/document' }];
    mount();
    const link = screen.getByRole('link', { name: /外部资料/ });
    expect(fireEvent.click(link)).toBe(true);
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
    expect(screen.queryByRole('dialog')).toBeNull();
});


test('file association errors belong to their producing replies, never the artifact panel', async () => {
    localMaterial();
    const first = detail.outputs[0].materials![0];
    detail.outputs[0].materials!.push({ ...first, materialId: 'm2', sourceRunId: 'r2', title: '第二份文件' });
    vi.mocked(readWorkflowLocalDocument).mockResolvedValue({ root: '/project', content: '# 文件' });
    vi.mocked(request.post).mockRejectedValue(new Error('关联失败'));
    mount();
    await waitFor(() => expect(screen.getAllByText(/文件已读取，但暂时无法关联/)).toHaveLength(2));
    expect(within(screen.getByRole('region', { name: '回复 r' })).getByText(/方案：文件已读取/)).toBeTruthy();
    expect(within(screen.getByRole('region', { name: '回复 r2' })).getByText(/第二份文件：文件已读取/)).toBeTruthy();
    expect(document.querySelector('.wf-result-scroll [role="alert"]')).toBeNull();
    expect(document.querySelector('.wf-result-foot [role="alert"]')).toBeNull();
});


test('research uses the shared workspace entry and opens Cosignal with the current revision', async () => {
    const appConfig = { name: 'Cosignal', scheme: 'cosignal' };
    vi.mocked(request.get).mockResolvedValue({ data: appConfig });
    detail.config.type = 'competitive-research';
    detail.config.name = '竞品调研';
    const openExternal = vi.fn(async () => ({ ok: true }));
    vi.stubGlobal('aicpDesktop', { openExternal });
    vi.mocked(request.post).mockResolvedValue({ data: { appConfig, launchId: 'launch', launchUrl: 'cosignal://workflow/open?ticket=short', expiresAt: '2099-01-01' } });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '打开 Cosignal' }));
    await waitFor(() => expect(openExternal).toHaveBeenCalledWith('cosignal://workflow/open?ticket=short'));
    expect(request.post).toHaveBeenCalledWith('/step/research-launches', { expectedInputRevision: 1 }, { skipErrorToast: true });
    expect(screen.getByText('等待 Cosignal 确认')).toBeTruthy();
    expect(onConfirmed).not.toHaveBeenCalled();
});
