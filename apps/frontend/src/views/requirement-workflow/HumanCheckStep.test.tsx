import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { WorkItem } from '@/types/requirementWorkflow';
import type { StepDetail } from './runtimeApi';
import { HumanCheckStep, prepareReviewUpload } from './HumanCheckStep';
import { request } from '@/utils/request';
const { upload, localRead, localFile, workspaceRender } = vi.hoisted(() => ({ upload: vi.fn(), localRead: vi.fn(), localFile: vi.fn(), workspaceRender: vi.fn() }));
vi.mock('../local-conversation/ExecutionWorkspace', () => ({ ExecutionWorkspace: ({ workflow }: { workflow: { config: { checkInstruction: string }; upstreamDocuments?: { title: string }[] } }) => { workspaceRender(workflow); return <div>CLI {workflow.config.checkInstruction}{workflow.upstreamDocuments?.map((m) => <span key={m.title}>引用：{m.title}</span>)}</div>; } }));
vi.mock('@/api/requirementApi', () => ({ useUploadRequirementArtifactMutation: () => ({ mutateAsync: upload }) }));
vi.mock('./localDocuments', () => ({ readWorkflowLocalDocument: localRead, readWorkflowFile: localFile }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (v: unknown) => unknown) => select({ user: { userId: 'user' } }) }));
vi.mock('../local-conversation/api', async original => ({ ...await original<typeof import('../local-conversation/api')>(), get: vi.fn().mockResolvedValue({ pending: { running: 0, queued: 0 } }) }));
vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), patch: vi.fn(), post: vi.fn() } }));
const refetch = vi.fn(async () => {}), completed = vi.fn(async () => {});
let detail: StepDetail;
beforeEach(() => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    detail = { isFinalStep: true, instanceVersion: 3, initialized: true, step: { id: 'h', nodeKey: 'h', stepOrder: 3, status: 'READY', inputRevision: 1, stateVersion: 3 }, config: { type: 'human-check', name: '人工检查', checkInstruction: '检查材料', stepGate: { classifyDocuments: true }, outputSchema: { title: '' } }, outputs: [], resolvedFormSchema: [], reviewDocuments: [
        { materialId: 'm', outputRecordId: 'o', contentVersion: 'v', sourceType: 'RUN_INLINE', sourceRunId: 'r', outputId: 'doc', type: 'MARKDOWN', title: '最早方案', selected: false, sourceStepId: 'a', sourceStepName: '第一步', version: 1, confirmed: true },
        { materialId: 'late', outputRecordId: 'o2', contentVersion: 'v2', sourceType: 'RUN_INLINE', sourceRunId: 'r2', outputId: 'doc', type: 'TEXT', title: '晚到文本', selected: false, sourceStepId: 'b', sourceStepName: '第二步', version: 2, confirmed: false },
    ] };
    vi.mocked(request.get).mockImplementation(async (url) => ({ data: String(url).endsWith('/content') ? { content: '# 正文' } : detail }) as never);
    vi.mocked(request.patch).mockResolvedValue({ data: {} });
    vi.mocked(request.post).mockResolvedValue({ data: {} });
    upload.mockResolvedValue({ artifact_id: 'uploaded', file_name: '最早方案.md' });
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
function mount(editable = true) {
    return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ThemeProvider><HumanCheckStep workItem={{ id: 'task', requirementId: 'req', requirementNodeId: 'node', title: '设计', assigneeUserId: editable ? 'user' : 'other' } as WorkItem} detail={detail} url="/step" editable={editable} refetch={refetch} onConfirmed={completed} initializing={false} initializationError="" retryInitialize={refetch} /></ThemeProvider></QueryClientProvider>);
}
test('summarizes earlier documents without automatic reference controls', async () => {
    mount(); expect(screen.queryByRole('heading', {name: '流程文档汇总'})).toBeNull();
    expect(screen.queryByRole('checkbox')).toBeNull();

    expect(screen.getAllByRole('button', {name:'设为终稿'})[0]).toBeTruthy();
    expect(screen.queryByRole('button', {name:'引用到对话'})).toBeNull();
    expect(request.patch).not.toHaveBeenCalled(); expect(upload).not.toHaveBeenCalled();
});
test('completes without upload, document reading or AI', async () => {
    mount();
    fireEvent.click(screen.getByRole('button', { name: '确认并完成任务' }));
    await waitFor(() => expect(completed).toHaveBeenCalled());
    expect(request.post).toHaveBeenCalledWith('/step/documents/confirm', expect.objectContaining({ expectedStepVersion: 3, materialVersions: {} }));
    expect(request.get).not.toHaveBeenCalled();
    expect(upload).not.toHaveBeenCalled();
});
test('upload is explicit and uses existing task upload with supported format', async () => {
    mount();

    expect(upload).not.toHaveBeenCalled();
    fireEvent.click(screen.getAllByRole('button', { name: '设为终稿' })[0]);
    await screen.findByText('确认上传到需求文档');
    expect(screen.getByText('保存位置：需求详情 → 文档')).toBeTruthy();
    expect(screen.getByText(/创建新需求文档/)).toBeTruthy();
    fireEvent.click(await screen.findByRole('button', { name: '确认上传' }));
    await waitFor(() => expect(upload).toHaveBeenCalledWith(expect.objectContaining({ file: expect.any(File), nodeId: 'node', workItemId: 'task', artifactType: 'FINAL', title: '最早方案.md', format: 'binary' })));
    expect(completed).not.toHaveBeenCalled();
    expect(request.post).toHaveBeenCalledWith('/step/documents/publication', expect.objectContaining({ materialId: 'm', artifactId: 'uploaded' }));
});
test('failed upload is retryable and never becomes completion gate', async () => {
    upload.mockRejectedValueOnce(new Error('存储不可用'));
    mount();

    fireEvent.click(screen.getAllByRole('button', { name: '设为终稿' })[0]);
    fireEvent.click(await screen.findByRole('button', { name: '确认上传' }));
    await screen.findAllByText(/剩余文件未完成/);
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByRole('button', { name: '确认并完成任务' }));
    await waitFor(() => expect(completed).toHaveBeenCalled());
});
test('unknown confirmation response retries with same idempotency key', async () => {
    vi.mocked(request.post).mockRejectedValueOnce(new Error('网络中断'));
    mount();
    fireEvent.click(screen.getByRole('button', { name: '确认并完成任务' }));
    fireEvent.click(await screen.findByRole('button', { name: '重试确认' }));
    await waitFor(() => expect(completed).toHaveBeenCalled());
    expect(vi.mocked(request.post).mock.calls[0][1]).toEqual(vi.mocked(request.post).mock.calls[1][1]);
});
test('non-owner review has no completion or upload permission', async () => {
    mount(false); expect(screen.queryByRole('button', {name:'确认并完成任务'})).toBeNull();

    expect(screen.getByRole('button', {name:'预览 最早方案 v1'})).toBeTruthy();
    expect(screen.queryByRole('button', {name:'上传到需求文档'})).toBeNull();
});
test('local file upload reuses gateway content and original filename/artifact association', async () => {
    localFile.mockResolvedValue({ blob: new Blob(['# 本地正文']), root: '/workspace' });
    const material = { ...detail.reviewDocuments![0], sourceType: 'LOCAL_FILE' as const, artifactId: 'artifact', filePath: '/workspace/docs/plan.md', localFileRef: { relativePath: 'docs/plan.md', evidence: { kind: 'reply_link' as const } } };
    const prepared = await prepareReviewUpload('/step', material);
    expect(localFile).toHaveBeenCalledWith(material);
    expect(prepared.file.name).toBe('plan.md');
    expect(prepared.localArtifactID).toBe('artifact');
    expect(request.get).not.toHaveBeenCalled();
});


test('same-path reply links fall through to CLI while stable material links preview the exact earlier document', async () => {
    detail.reviewDocuments![0].filePath = '/first/docs/plan.md';
    detail.reviewDocuments![1].filePath = '/second/docs/plan.md';
    for (const item of detail.reviewDocuments!) item.localFileRef = { relativePath: 'docs/plan.md', evidence: { kind: 'reply_link' } };
    mount();
    const scope = workspaceRender.mock.calls[workspaceRender.mock.calls.length - 1][0] as { onOpenDocument: (href: string, runID: string) => boolean };
    expect(scope.onOpenDocument('docs/plan.md', 'final-run')).toBe(false);
    expect(scope.onOpenDocument('/first/docs/plan.md', 'final-run')).toBe(false);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(request.get).not.toHaveBeenCalled();
    await act(async () => { expect(scope.onOpenDocument('workflow-document:late', 'final-run')).toBe(true); });
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/step/documents/content', { params: { outputRecordId: 'o2', materialId: 'late', contentVersion: 'v2' } }));
});

test('plain text supports upload and preview without reference menu', async () => {
    mount();
    expect(screen.getAllByRole('button', {name:'设为终稿'})[0]).toBeTruthy();
    expect(screen.getByRole('button', {name:'预览 最早方案 v1'})).toBeTruthy();
    expect(screen.queryByRole('button', {name:'引用到对话'})).toBeNull();
});


test('uninitialized read-only review waits for materials instead of perpetual loading', () => {
    detail.initialized = false; detail.reviewDocuments = [];
    mount(false);
    expect(screen.getByText('等待经办人准备审核材料')).toBeTruthy();
    expect(screen.queryByRole('status')).toBeNull();
    expect(request.post).not.toHaveBeenCalled();
});
test('initialized empty review uses specific compact copy', () => {
    detail.reviewDocuments = [];
    mount(false);
    expect(screen.getByText('暂无待审核文档')).toBeTruthy();
    expect(document.querySelector('.wf-result-scroll img')).toBeNull();
});


test('batch upload keeps successful files and retries only failed remainder', async () => {
    upload.mockResolvedValueOnce({artifact_id:'uploaded'}).mockRejectedValueOnce(new Error('存储不可用')).mockResolvedValue({artifact_id:'retry'});
    mount(); fireEvent.click(screen.getByRole('button', {name:'批量操作'}));
    fireEvent.click(screen.getByRole('button', {name:'选择当前分类'}));
    fireEvent.click(screen.getByRole('button', {name:'上传所选（2）'}));
    fireEvent.click(await screen.findByRole('button', {name:'确认上传'}));
    await screen.findByText(/已上传 1 个，剩余文件未完成/);
    fireEvent.click(screen.getByRole('button', {name:'确认上传'}));
    await waitFor(() => expect(upload).toHaveBeenCalledTimes(3));
    expect(upload.mock.calls[2][0].title).toBe('晚到文本.md');
    expect(completed).not.toHaveBeenCalled();
});

test('read-only review allows document preview without reference mutation', async () => {
    mount(false);
    fireEvent.click(screen.getByRole('button', {name:'预览 最早方案 v1'}));
    await screen.findByRole('heading', {name:'正文'}); expect(request.patch).not.toHaveBeenCalled();
});

test('already uploaded document is adopted without a second upload', () => {
    Object.assign(detail.reviewDocuments![0], { publishedArtifactId: 'existing-document' });
    mount();
    const card = screen.getByRole('article', { name: '最早方案 · v1' });
    expect(within(card).getByRole('button', { name: '取消采纳' })).toBeTruthy();
    expect(within(card).queryByRole('button', { name: '设为终稿' })).toBeNull();
    expect(upload).not.toHaveBeenCalled();
    expect(completed).not.toHaveBeenCalled();
});

test('intermediate human check confirms and continues without final-delivery controls', async () => {
    detail.isFinalStep = false;
    mount();
    expect(screen.queryByRole('button', { name: '确认并完成任务' })).toBeNull();
    expect(screen.queryByRole('button', { name: '设为终稿' })).toBeNull();
    expect(screen.getByText('最早方案.md')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(completed).toHaveBeenCalled());
    expect(request.post).toHaveBeenCalledWith('/step/documents/confirm', expect.objectContaining({ expectedStepVersion: 3 }));
    expect(upload).not.toHaveBeenCalled();
});
test('first human check can confirm without documents or AI execution', async () => {
    detail.isFinalStep = false;
    detail.reviewDocuments = [];
    mount();
    expect(screen.getByText('暂无待审核文档')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(completed).toHaveBeenCalled());
});

 test('revokes the exact adopted document and refreshes only after success', async () => {
    Object.assign(detail.reviewDocuments![0], { publishedArtifactId: 'published' });
    mount();
    fireEvent.click(screen.getByRole('button', { name: '取消采纳' }));
    await waitFor(() => expect(request.post).toHaveBeenCalledWith('/step/documents/revoke', expect.objectContaining({ artifactId: 'published', materialId: detail.reviewDocuments![0].materialId, contentVersion: detail.reviewDocuments![0].contentVersion })));
    await waitFor(() => expect(refetch).toHaveBeenCalled());
 });
