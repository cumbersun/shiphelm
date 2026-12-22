import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { WorkflowFiles } from './WorkflowFiles';
import { request } from '@/utils/request';
import type { WorkItem } from '@/types/requirementWorkflow';
import type { StepDetail } from './runtimeApi';
const mocks = vi.hoisted(() => ({ upload: vi.fn(), read: vi.fn() }));
vi.mock('@/api/requirementApi', () => ({ useUploadRequirementArtifactMutation: () => ({ mutateAsync: mocks.upload }), useCreateRequirementArtifactLinkMutation: () => ({ mutateAsync: vi.fn() }) }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (state: unknown) => unknown) => select({ user: { userId: 'user' } }) }));
vi.mock('./manualDocuments', () => ({ readManualDocumentFile: mocks.read }));
vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), post: vi.fn() } }));
beforeEach(() => { vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} })); });
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
test.each([false, true])('explicit upload, association retry without uploading again: %s', async (retryAssociation) => {
    const file = new File(['original'], '本地方案.md');
    mocks.read.mockResolvedValue(file); mocks.upload.mockResolvedValue({ artifact_id: 'published' }); vi.mocked(request.post).mockResolvedValue({ data: {} });
    if (retryAssociation) vi.mocked(request.post).mockRejectedValueOnce(new Error('关联失败'));
    const refetch = vi.fn(async () => {});
    const detail: StepDetail = { step: { id: 's', nodeKey: 'a', stepOrder: 0, status: 'CONFIRMED', inputRevision: 1, stateVersion: 3 }, instanceVersion: 1, initialized: true, resolvedFormSchema: [], config: { name: '文档', outputs: [{ id: 'prd', name: '产品文档', type: 'FILE' }], outputSchema: { title: '' }, stepGate: {} }, outputs: [{ id: 'o', outputId: 'prd', materialVersion: 2, draftVersion: 1, draftValues: {}, materials: [{ outputRecordId: 'o', materialId: 'm', contentVersion: 'hash', sourceType: 'BROWSER_FILE', browserFile: { id: 'local', name: file.name, size: file.size, sha256: 'hash' }, sourceRunId: '', outputId: 'prd', type: 'FILE', title: file.name, selected: true }] }] };
    render(<ThemeProvider><WorkflowFiles workItem={{ id: 'task', requirementId: 'req', requirementNodeId: 'node', assigneeUserId: 'user' } as WorkItem} detail={detail} url="/step" refetch={refetch} /></ThemeProvider>);
    expect(mocks.upload).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '本地方案.md 更多操作' }));
    fireEvent.click(await screen.findByRole('button', { name: '上传到需求文档' }));
    const confirm = await screen.findByRole('button', { name: '确认上传' });
    expect(mocks.upload).not.toHaveBeenCalled(); expect(request.post).not.toHaveBeenCalled();
    fireEvent.click(confirm);
    if (retryAssociation) {
        expect((await screen.findByRole('alert')).textContent).toContain('再次确认只重试关联，不会重复上传');
        fireEvent.click(await screen.findByRole('button', { name: '确认上传' }));
    }
    await waitFor(() => expect(screen.queryByRole('button', { name: '确认上传' })).toBeNull());
    expect(mocks.upload).toHaveBeenCalledTimes(1);
    expect(mocks.upload).toHaveBeenCalledWith(expect.objectContaining({ file, artifactType: 'FINAL', nodeId: 'node', workItemId: 'task' }));
    expect(request.post).toHaveBeenCalledWith('/step/documents/publication', { outputRecordId: 'o', materialId: 'm', contentVersion: 'hash', artifactId: 'published' });
});
