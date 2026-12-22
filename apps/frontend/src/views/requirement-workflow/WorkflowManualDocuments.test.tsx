import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { WorkflowManualDocuments } from './WorkflowManualDocuments';
import { request } from '@/utils/request';
import type { WorkItem } from '@/types/requirementWorkflow';
import type { StepDetail } from './runtimeApi';
const mocks = vi.hoisted(() => ({ upload: vi.fn(), link: vi.fn(), saveLocal: vi.fn() }));
vi.mock('@/api/requirementApi', () => ({ useUploadRequirementArtifactMutation: () => ({ mutateAsync: mocks.upload }), useCreateRequirementArtifactLinkMutation: () => ({ mutateAsync: mocks.link }) }));
vi.mock('./gatewayDocuments', () => ({ pickWorkflowFile: mocks.saveLocal }));
vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), post: vi.fn() } }));
const detail: StepDetail = { step: { id: 's', nodeKey: 'a', stepOrder: 0, status: 'READY', inputRevision: 1, stateVersion: 2 }, instanceVersion: 1, initialized: true, resolvedFormSchema: [], config: { name: '文档', outputs: [{ id: 'prd', name: '产品文档', type: 'FILE', required: true }], outputSchema: { title: '' }, stepGate: {} }, outputs: [{ id: 'o', outputId: 'prd', materialVersion: 1, draftVersion: 1, draftValues: {} }] };
const refetch = vi.fn(async () => {});
beforeEach(() => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    mocks.upload.mockResolvedValue({ artifact_id: 'artifact' }); mocks.saveLocal.mockResolvedValue({ id: 'local', name: 'plan.pdf', size: 8, sha256: 'a'.repeat(64), gatewayId: 'gateway', workspaceRef: 'file_ref', path: '/docs/plan.pdf' }); mocks.link.mockResolvedValue({ id: 'link' });
    vi.mocked(request.get).mockResolvedValue({ data: detail }); vi.mocked(request.post).mockResolvedValue({ data: {} });
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
function mount() { render(<ThemeProvider><WorkflowManualDocuments workItem={{ id: 'task', requirementId: 'req', requirementNodeId: 'node' } as WorkItem} detail={detail} url="/step" refetch={refetch} /></ThemeProvider>); }
test('associates local metadata without upload and reuses the local copy on registration retry', async () => {
    vi.mocked(request.post).mockRejectedValueOnce(new Error('网络中断'));
    mount(); fireEvent.click(screen.getByRole('button', { name: '添加文档' })); fireEvent.click(screen.getByRole('button', { name: '添加本地文件' }));
    fireEvent.click(await screen.findByLabelText('文档名称'));
    await screen.findByDisplayValue('plan.pdf');
    fireEvent.click(screen.getByRole('button', { name: '添加到当前节点' }));
    fireEvent.click(await screen.findByRole('button', { name: '重试登记' }));
    await waitFor(() => expect(refetch).toHaveBeenCalledOnce());
    expect(mocks.upload).not.toHaveBeenCalled(); expect(mocks.saveLocal).toHaveBeenCalledTimes(1);
    expect(request.post).toHaveBeenLastCalledWith('/step/documents/add', { gatewayFile: { id: 'local', name: 'plan.pdf', size: 8, sha256: 'a'.repeat(64), gatewayId: 'gateway', workspaceRef: 'file_ref', path: '/docs/plan.pdf' }, outputId: 'prd', expectedInputRevision: 1, expectedMaterialVersion: 1 });
});
test.each(['FILE', 'MARKDOWN', 'HTML', 'TEXT'] as const)('saves a Lark reference for %s then registers it as output', async (type) => {
    const oldType = detail.config.outputs![0].type;
    detail.config.outputs![0].type = type;
    mount(); fireEvent.click(screen.getByRole('button', { name: '添加文档' })); fireEvent.click(screen.getByRole('button', { name: '添加 Lark 文档链接' }));
    fireEvent.change(await screen.findByLabelText('Lark 文档链接'), { target: { value: 'https://test.feishu.cn/docx/abc' } });
    fireEvent.click(screen.getByRole('button', { name: '添加到当前节点' }));
    await waitFor(() => expect(refetch).toHaveBeenCalledOnce());
    expect(mocks.link).toHaveBeenCalledWith(expect.objectContaining({ url: 'https://test.feishu.cn/docx/abc', workItemId: 'task' }));
    expect(request.post).toHaveBeenCalledWith('/step/documents/add', expect.objectContaining({ artifactId: 'link', outputId: 'prd' }));
    detail.config.outputs![0].type = oldType;
});
test('rejects lookalike domain before storing', async () => {
    mount(); fireEvent.click(screen.getByRole('button', { name: '添加文档' })); fireEvent.click(screen.getByRole('button', { name: '添加 Lark 文档链接' }));
    fireEvent.change(await screen.findByLabelText('Lark 文档链接'), { target: { value: 'https://test.feishu.cn.evil.com/docx/abc' } });
    fireEvent.click(screen.getByRole('button', { name: '添加到当前节点' }));
    await screen.findByRole('alert'); expect(mocks.link).not.toHaveBeenCalled(); expect(request.post).not.toHaveBeenCalled();
});

test('native picker displays filename and path and cancellation keeps selection', async () => {
    mount(); fireEvent.click(screen.getByRole('button', { name: '添加文档' })); fireEvent.click(screen.getByRole('button', { name: '添加本地文件' }));
    const name = await screen.findByRole('textbox', { name: '文档名称' });
    expect(name.hasAttribute('readonly')).toBe(true);
    fireEvent.click(name);
    await screen.findByDisplayValue('plan.pdf');
    expect(screen.getByText('/docs/plan.pdf')).toBeTruthy();
    mocks.saveLocal.mockResolvedValueOnce(undefined);
    fireEvent.keyDown(name, { key: 'Enter' });
    await waitFor(() => expect(mocks.saveLocal).toHaveBeenCalledTimes(2));
    expect(screen.getByDisplayValue('plan.pdf')).toBeTruthy();
});
test('Gateway picker failure is visible and does not register a browser copy', async () => {
    mocks.saveLocal.mockRejectedValueOnce(new Error('请更新 Gateway'));
    mount(); fireEvent.click(screen.getByRole('button', { name: '添加文档' })); fireEvent.click(screen.getByRole('button', { name: '添加本地文件' }));
    fireEvent.click(await screen.findByLabelText('文档名称'));
    expect(await screen.findByRole('alert')).toHaveProperty('textContent', '请更新 Gateway');
    expect(request.post).not.toHaveBeenCalled();
});
