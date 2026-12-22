import { createPortal } from 'react-dom';
import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
import { ManualCompletionDialog, WorkflowManualCompletion } from './WorkflowManualCompletion';
import { request } from '@/utils/request';
import type { WorkItem } from '@/types/requirementWorkflow';
vi.mock('@gate/gate-ui', async importOriginal => ({ ...await importOriginal<typeof import('@gate/gate-ui')>(), showNotification: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), post: vi.fn() } }));
vi.mock('./WorkflowDocumentPreview', async original => ({ ...await original<typeof import('./WorkflowDocumentPreview')>(), WorkflowDocumentPreviewModal: ({ material, onClose, portalTarget }: { material: { title: string }; onClose: () => void; portalTarget: HTMLElement }) => createPortal(<div role="dialog" aria-label="文档预览">{material.title}<button onClick={onClose}>关闭预览</button></div>, portalTarget) }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));
const mocks = vi.hoisted(() => ({ upload: vi.fn(), link: vi.fn(), remove: vi.fn(), artifacts: [{ id: 'existing', name: '已有终稿' }] }));
vi.mock('@/api/requirementApi', () => ({ useDeleteRequirementArtifactMutation: () => ({ mutateAsync: mocks.remove }), useRequirementQuery: () => ({}), useProjectsQuery: () => ({}), useAllUsersQuery: () => ({}), invalidateRequirementCollectionQueries: vi.fn(), useUploadRequirementArtifactMutation: () => ({ mutateAsync: mocks.upload }), useCreateRequirementArtifactLinkMutation: () => ({ mutateAsync: mocks.link }), useRequirementArtifactsQuery: () => ({ data: { artifacts: mocks.artifacts }, isLoading: false, isError: false }) }));
vi.mock('@/components/RichTextEditor', async () => { const { forwardRef, useImperativeHandle } = await import('react'); return { RichTextEditor: forwardRef(({ value, onChange }: { value: string; onChange: (v: string) => void }, ref) => { useImperativeHandle(ref, () => ({ getHtmlAfterUploads: async () => value })); return <textarea aria-label="富文本编辑器" value={value} onChange={e => onChange(e.target.value)} />; }) }; });
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); mocks.artifacts = [{ id: 'existing', name: '已有终稿' }]; });
function mount(onCompleted = vi.fn(), status = 'pending', view: Record<string, unknown> = {}) {
 vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
 vi.mocked(request.get).mockResolvedValue({ data: { publicationId: 'pinned', baseHash: 'base', requiresDocument: true, groups: [
 { id: 'basic', title: '核对基本信息', fields: [{ fieldKey: 'title', label: '需求名称', formType: 'TEXT', required: true }], values: { title: '原始标题' } },
 { id: 'roles', title: '角色协同', fields: [{ fieldKey: 'tsNotificationForms', label: 'TS通知形式', formType: 'MULTI_SELECT', exclusiveOption: 'none', options: [{ value: 'none', displayName: '不需要' }, { value: 'announcement', displayName: '公告' }] }], values: { tsNotificationForms: ['none'] } }
 ], ...view } });
 const close = vi.fn();
 render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ThemeProvider><ManualCompletionDialog workItem={{ id: 'task', requirementId: 'req', requirementNodeId: 'node', status } as WorkItem} onClose={close} onCompleted={onCompleted} /></ThemeProvider></QueryClientProvider>);
 return close;
}
test('manual completion submits configured fields, collaboration and existing documents without node confirmation', async () => {
 vi.mocked(request.post).mockResolvedValue({ data: { taskStatus: 'completed' } });
 const close = mount();
 fireEvent.change(await screen.findByLabelText('需求名称'), { target: { value: '人工标题' } });
 fireEvent.click(screen.getByLabelText('公告'));
 expect((screen.getByLabelText('不需要') as HTMLInputElement).checked).toBe(false);
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 await waitFor(() => expect(close).toHaveBeenCalled());
 expect(request.post).toHaveBeenCalledTimes(1);
 expect(request.post).toHaveBeenCalledWith('/api/work-items/task/workflow/manual-completion', expect.objectContaining({ publicationId: 'pinned', baseHash: 'base', values: { basic: { title: '人工标题' }, roles: { tsNotificationForms: ['announcement'] } }, artifactIds: ['existing'] }), expect.anything());
});
test('uncertain completion retries the identical request and does not dismiss the dialog', async () => {
 vi.mocked(request.post).mockRejectedValueOnce(new Error('网络断开')).mockResolvedValueOnce({ data: { taskStatus: 'completed' } });
 const close = mount(); await screen.findByLabelText('需求名称');
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 fireEvent.click(await screen.findByRole('button', { name: '重试完成任务' }));
 await waitFor(() => expect(close).toHaveBeenCalled());
 expect(vi.mocked(request.post).mock.calls[0][1]).toEqual(vi.mocked(request.post).mock.calls[1][1]);
});
test('upload and link entries attach artifacts to the current task without a gateway', async () => {
 mocks.upload.mockResolvedValue({ artifact_id: 'file' }); mocks.link.mockResolvedValue({ id: 'link', name: '在线方案' });
 vi.mocked(request.post).mockResolvedValue({ data: {} });
 mount(); await screen.findByLabelText('需求名称');
 const fileInput = screen.getByLabelText('上传文档') as HTMLInputElement;
 expect(fileInput.hidden).toBe(true);
 const chooseFile = vi.spyOn(fileInput, 'click').mockImplementation(() => {});
 expect(screen.queryByLabelText('Lark 文档链接')).toBeNull();
 fireEvent.click(screen.getByRole('button', { name: '添加文档入口' }));
 expect(chooseFile).toHaveBeenCalledTimes(1);
 chooseFile.mockRestore();
 expect(screen.queryByRole('button', { name: '选择文档' })).toBeNull();
 expect(screen.queryByText('支持上传文档，单个文件不超过 100 MiB')).toBeNull();
 fireEvent.change(screen.getByLabelText('上传文档'), { target: { files: [new File(['方案'], 'plan.pdf')] } });
 await screen.findByText('plan.pdf');
 expect(screen.getByText('plan.pdf').closest('article')).toHaveProperty('className', 'workspace-artifact-card wf-manual-attachment-card');
 fireEvent.click(screen.getByRole('button', { name: '添加链接入口' }));
 fireEvent.change(screen.getByLabelText('Lark 文档链接'), { target: { value: 'https://test.feishu.cn/docx/abc' } });
 fireEvent.click(screen.getByRole('button', { name: '添加链接' }));
 await screen.findByText('在线方案');
 expect(screen.queryByLabelText('Lark 文档链接')).toBeNull();
 expect(screen.getByText('在线方案').closest('section')?.getAttribute('aria-label')).toBe('链接');
 expect(screen.getByText('plan.pdf').closest('section')?.getAttribute('aria-label')).toBe('文档');
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 await waitFor(() => expect(request.post).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ artifactIds: expect.arrayContaining(['existing', 'file', 'link']) }), expect.anything()));
 expect(mocks.upload).toHaveBeenCalledWith(expect.objectContaining({ workItemId: 'task', nodeId: 'node', artifactType: 'FINAL', format: 'binary' }));
});

async function openDelete(name: string, kind = '文档') {
 fireEvent.click(screen.getByRole('button', { name: `删除${kind}：${name}` }));
 expect(screen.queryByRole('dialog', { name: '文档预览' })).toBeNull();
 return screen.findByRole('dialog', { name: `删除${kind}` });
}
test('cancel deletion keeps the document and form draft without sending a delete request', async () => {
 const close = mount();
 fireEvent.change(await screen.findByLabelText('需求名称'), { target: { value: '未保存标题' } });
 const dialog = await openDelete('已有终稿');
 fireEvent.click(within(dialog).getByRole('button', { name: '取消' }));
 await waitFor(() => expect(screen.queryByRole('dialog', { name: '删除文档' })).toBeNull());
 expect(mocks.remove).not.toHaveBeenCalled();
 expect(close).not.toHaveBeenCalled();
 expect(screen.getByText('已有终稿')).toBeTruthy();
 expect((screen.getByLabelText('需求名称') as HTMLInputElement).value).toBe('未保存标题');
});
test('deletion failure preserves the card and allows retry; successful retry excludes stale artifacts from submission', async () => {
 mocks.remove.mockRejectedValueOnce(new Error('无删除权限')).mockResolvedValueOnce({});
 vi.mocked(request.post).mockResolvedValue({ data: {} });
 mount(); await screen.findByLabelText('需求名称');
 const dialog = await openDelete('已有终稿');
 fireEvent.click(within(dialog).getByRole('button', { name: '删除' }));
 await within(dialog).findByText('无删除权限');
 expect(screen.getByText('已有终稿')).toBeTruthy();
 fireEvent.click(within(dialog).getByRole('button', { name: '重试删除' }));
 await waitFor(() => expect(screen.queryByText('已有终稿')).toBeNull());
 expect(mocks.remove).toHaveBeenNthCalledWith(1, 'existing');
 expect(mocks.remove).toHaveBeenNthCalledWith(2, 'existing');
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 await waitFor(() => expect(request.post).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ artifactIds: [] }), expect.anything()));
});
test.each(['FILE', 'LINK'])('newly added %s can be deleted, with pending interactions locked', async kind => {
 let resolveDelete!: (value: object) => void;
 mocks.remove.mockImplementationOnce(() => new Promise(resolve => { resolveDelete = resolve; }));
 mocks.upload.mockResolvedValue({ artifact_id: 'new' });
 mocks.link.mockResolvedValue({ id: 'new', name: '新文档' });
 vi.mocked(request.post).mockResolvedValue({ data: {} });
 mount(); await screen.findByLabelText('需求名称');
 if (kind === 'FILE') {
  fireEvent.change(screen.getByLabelText('上传文档'), { target: { files: [new File(['内容'], '新文档')] } });
 } else {
  fireEvent.click(screen.getByRole('button', { name: '添加链接入口' }));
  fireEvent.change(screen.getByLabelText('Lark 文档链接'), { target: { value: 'https://test.feishu.cn/docx/new' } });
  fireEvent.click(screen.getByRole('button', { name: '添加链接' }));
 }
 await screen.findByText('新文档');
 const dialog = await openDelete('新文档', kind === 'FILE' ? '文档' : '链接');
 const confirm = within(dialog).getByRole('button', { name: '删除' });
 fireEvent.click(confirm); fireEvent.click(confirm);
 expect(mocks.remove).toHaveBeenCalledTimes(1);
 expect(within(dialog).getByRole('button', { name: '取消' })).toHaveProperty('disabled', true);
 expect(screen.getByRole('button', { name: '正在处理…' })).toHaveProperty('disabled', true);
 expect(screen.getByText('新文档')).toBeTruthy();
 resolveDelete({});
 await waitFor(() => expect(screen.queryByText('新文档')).toBeNull());
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 await waitFor(() => expect(request.post).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ artifactIds: ['existing'] }), expect.anything()));
});
test('manual completion returns to requirement only after a successful submission', async () => {
 const completed = vi.fn();
 vi.mocked(request.post).mockRejectedValueOnce(Object.assign(new Error('请重试'), { status: 422 })).mockResolvedValueOnce({ data: {} });
 mount(completed); await screen.findByLabelText('需求名称');
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 await screen.findByText('请重试'); expect(completed).not.toHaveBeenCalled();
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 await waitFor(() => expect(completed).toHaveBeenCalledOnce());
});
test('uploaded files preview and added links open their source', async () => {
 const open = vi.spyOn(window, 'open').mockImplementation(() => null);
 mocks.upload.mockResolvedValue({ artifact_id: 'preview-file' });
 mocks.link.mockResolvedValue({ id: 'preview-link', name: '在线文档' });
 mount(); await screen.findByLabelText('需求名称');
 fireEvent.change(screen.getByLabelText('上传文档'), { target: { files: [new File(['hello'], 'preview.md')] } });
 fireEvent.click((await screen.findByText('preview.md')).closest('article')!);
 expect(await screen.findByRole('dialog', { name: '文档预览' })).toBeTruthy();
 fireEvent.click(screen.getByRole('button', { name: '添加链接入口' }));
 fireEvent.change(screen.getByLabelText('Lark 文档链接'), { target: { value: 'https://test.feishu.cn/docx/preview' } });
 fireEvent.click(screen.getByRole('button', { name: '添加链接' }));
 fireEvent.click((await screen.findByText('在线文档')).closest('article')!);
 expect(open).toHaveBeenCalledWith('https://test.feishu.cn/docx/preview', '_blank', 'noopener,noreferrer');
 open.mockRestore();
});
test('manual completion entry shows the human confirmation tooltip', async () => {
 vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
 render(<ThemeProvider><WorkflowManualCompletion workItem={{ id: 'task', requirementId: 'req' } as WorkItem} onCompleted={vi.fn()} /></ThemeProvider>);
 fireEvent.mouseEnter(screen.getByRole('button', { name: '人工完成任务' }));
 expect(await screen.findByText('人工确认')).toBeTruthy();
});

test.each(['pending', 'completed'])('required fields are marked locally before submitting a %s task', async status => {
    const scroll = vi.fn();
    vi.stubGlobal('HTMLElement', HTMLElement);
    const original = HTMLElement.prototype.scrollIntoView;
    HTMLElement.prototype.scrollIntoView = scroll;
    try {
        const close = mount(vi.fn(), status);
        const title = await screen.findByLabelText('需求名称');
        fireEvent.change(title, { target: { value: '   ' } });
        fireEvent.click(screen.getByRole('button', { name: status === 'completed' ? '保存修改' : '完成任务' }));
        const error = await screen.findByText('请输入需求名称');
        expect(error.closest('.wf-manual-completion-field')).toBe(title.closest('.wf-manual-completion-field'));
        expect(title.getAttribute('aria-invalid')).toBe('true');
        await waitFor(() => expect(document.activeElement).toBe(title));
        expect(scroll).toHaveBeenCalled();
        expect(request.post).not.toHaveBeenCalled(); expect(close).not.toHaveBeenCalled();
        fireEvent.change(title, { target: { value: '修正后的需求' } });
        expect(screen.queryByText('请输入需求名称')).toBeNull();
        expect((title as HTMLInputElement).value).toBe('修正后的需求');
    } finally { HTMLElement.prototype.scrollIntoView = original; }
});

test('completed workflow keeps manual correction available with save semantics', async () => {
 mount(vi.fn(), 'completed');
 await screen.findByDisplayValue('原始标题');
 expect(screen.getByRole('button', { name: '保存修改' })).toBeTruthy();
 fireEvent.change(screen.getByLabelText('需求名称'), { target: { value: '完成后修正' } });
 fireEvent.click(screen.getByRole('button', { name: '保存修改' }));
 await waitFor(() => expect(request.post).toHaveBeenCalledWith('/api/work-items/task/workflow/manual-completion', expect.objectContaining({ values: expect.objectContaining({ basic: { title: '完成后修正' } }) }), expect.anything()));
});

const requiredGroups = [{ id: 'basic', title: '基本信息', fields: [
 { fieldKey: 'title', label: '需求名称', formType: 'TEXT', required: true },
 { fieldKey: 'description', label: '需求描述', formType: 'RICH_TEXT', required: true },
 { fieldKey: 'priority', label: '优先级', formType: 'SINGLE_SELECT', required: true, options: [{ value: 'P1', displayName: 'P1' }] },
 { fieldKey: 'channels', label: '通知渠道', formType: 'MULTI_SELECT', required: true, options: [{ value: 'app', displayName: 'App' }] },
 ], values: { title: '', description: '<p><br></p>', priority: '', channels: [] } }];

test('marks all missing fields including blank rich text, and only clears corrected errors', async () => {
 mount(vi.fn(), 'pending', { groups: requiredGroups });
 await screen.findByLabelText('需求名称');
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 for (const text of ['请输入需求名称', '请输入需求描述', '请选择优先级', '请选择通知渠道']) await screen.findByText(text);
 expect(request.post).not.toHaveBeenCalled();
 fireEvent.change(screen.getByLabelText('需求名称'), { target: { value: '新标题' } });
 expect(screen.queryByText('请输入需求名称')).toBeNull();
 expect(screen.getByText('请选择优先级')).toBeTruthy();
 fireEvent.change(screen.getByLabelText('富文本编辑器'), { target: { value: '<p>完整描述</p>' } });
 expect(screen.queryByText('请输入需求描述')).toBeNull();
 fireEvent.click(screen.getByLabelText('App'));
 expect(screen.queryByText('请选择通知渠道')).toBeNull();
});

test.each(['legacy', 'structured'])('server %s field errors map to the input and preserve the editable draft', async kind => {
 vi.mocked(request.post).mockRejectedValueOnce(Object.assign(new Error('请检查需求名称的格式或必填值'), { status: 422, ...(kind === 'structured' ? { fieldErrors: { title: '标题格式不正确' } } : {}) })).mockResolvedValueOnce({ data: {} });
 const close = mount();
 const title = await screen.findByLabelText('需求名称');
 fireEvent.change(title, { target: { value: '我的草稿' } });
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 const error = await screen.findByText(kind === 'structured' ? '标题格式不正确' : '请检查需求名称的格式或必填值');
 expect(error.closest('.wf-manual-completion-field')).toBeTruthy();
 expect((title as HTMLInputElement).value).toBe('我的草稿'); expect(title).toHaveProperty('disabled', false);
 expect(close).not.toHaveBeenCalled();
 fireEvent.change(title, { target: { value: '修正标题' } });
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 await waitFor(() => expect(close).toHaveBeenCalled());
});

test('manual completion allows no attachments even with an older required-document response', async () => {
 mocks.artifacts = [];
 vi.mocked(request.post).mockResolvedValue({ data: {} });
 const close = mount(); await screen.findByLabelText('需求名称');
 expect(screen.queryByText(/文档或链接至少添加一项/)).toBeNull();
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 await waitFor(() => expect(close).toHaveBeenCalled());
 expect(request.post).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ artifactIds: [] }), expect.anything());
});

test.each([
 'lark get wiki node status=400 code=131006 reason=permission_denied',
 'lark get wiki node request: context deadline exceeded',
 'get tenant_access_token: unavailable',
 'lark document recognition is not configured',
])('title lookup failure keeps the draft and allows saving with a manual name: %s', async message => {
 mocks.link.mockRejectedValueOnce(new Error(message)).mockResolvedValueOnce({ id: 'named-link', name: '手动名称' });
 mount();
 const title = await screen.findByLabelText('需求名称');
 fireEvent.change(title, { target: { value: '保留需求草稿' } });
 fireEvent.click(screen.getByRole('button', { name: '添加链接入口' }));
 const url = 'https://test.larksuite.com/wiki/example';
 fireEvent.change(screen.getByLabelText('Lark 文档链接'), { target: { value: url } });
 fireEvent.click(screen.getByRole('button', { name: '添加链接' }));
 await screen.findByText('无法读取飞书文档标题，请手动填写链接名称后保存');
 expect(screen.queryByText(message)).toBeNull();
 expect(screen.getByLabelText('Lark 文档链接')).toHaveProperty('value', url);
 expect(title).toHaveProperty('value', '保留需求草稿');
 fireEvent.change(screen.getByLabelText('链接名称'), { target: { value: '手动名称' } });
 fireEvent.click(screen.getByRole('button', { name: '添加链接' }));
 await screen.findByText('手动名称');
 expect(mocks.link).toHaveBeenLastCalledWith(expect.objectContaining({ title: '手动名称', url, workItemId: 'task' }));
 expect(screen.queryByLabelText('Lark 文档链接')).toBeNull();
});

test('unadded links reopen their editor and failed link requests stay beside the URL', async () => {
 mocks.link.mockRejectedValueOnce(new Error('请使用有效的飞书文档链接')).mockResolvedValueOnce({ id: 'link', name: '有效链接' });
 mount(); await screen.findByLabelText('需求名称');
 fireEvent.click(screen.getByRole('button', { name: '添加链接入口' }));
 fireEvent.change(screen.getByLabelText('Lark 文档链接'), { target: { value: 'invalid' } });
 fireEvent.click(screen.getByRole('button', { name: '添加链接入口' }));
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 const unadded = await screen.findByText('请先添加已填写的链接，或清空链接输入框');
 expect(unadded.closest('.wf-manual-link-editor')).toBeTruthy(); expect(request.post).not.toHaveBeenCalled();
 await waitFor(() => expect(document.activeElement).toBe(screen.getByLabelText('Lark 文档链接')));
 fireEvent.click(screen.getByRole('button', { name: '添加链接' }));
 const error = await screen.findByText('请使用有效的飞书文档链接');
 expect(error.closest('.wf-manual-link-editor')).toBeTruthy();
 expect(screen.getByLabelText('Lark 文档链接')).toHaveProperty('value', 'invalid');
 fireEvent.change(screen.getByLabelText('Lark 文档链接'), { target: { value: 'https://test.feishu.cn/docx/valid' } });
 fireEvent.click(screen.getByRole('button', { name: '添加链接' }));
 await screen.findByText('有效链接');
});

test('failed uploads show in documents and retry the retained file', async () => {
 mocks.upload.mockRejectedValueOnce(new Error('上传失败，请重试')).mockResolvedValueOnce({ artifact_id: 'uploaded' });
 mount(); const title = await screen.findByLabelText('需求名称');
 fireEvent.change(title, { target: { value: '保留的草稿' } });
 const file = new File(['文档'], 'plan.md');
 fireEvent.change(screen.getByLabelText('上传文档'), { target: { files: [file] } });
 const error = await screen.findByText('上传失败，请重试');
 expect(error.closest('section')?.getAttribute('aria-label')).toBe('文档');
 fireEvent.click(screen.getByRole('button', { name: '重试上传' }));
 await screen.findByText('plan.md');
 expect(mocks.upload.mock.calls[0][0].file).toBe(file);expect(mocks.upload.mock.calls[1][0].file).toBe(file);
 expect(title).toHaveProperty('value', '保留的草稿');
});

test('hidden fields from the business schema are neither validated nor submitted', async () => {
 vi.mocked(request.post).mockResolvedValue({ data: {} });
 const close = mount(vi.fn(), 'pending', { groups: [{ id: 'roles', title: '角色协同', fields: [{ fieldKey: 'promotion', label: '是否推广', formType: 'BOOLEAN', required: true }], values: { promotion: false, gatepayContractChange: '' } }] });
 await screen.findByLabelText('是否推广');
 expect(screen.queryByLabelText('GatePay 合约变更')).toBeNull();
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 await waitFor(() => expect(close).toHaveBeenCalled());
 expect(request.post).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ values: { roles: { promotion: false } } }), expect.anything());
});

test('server attachment errors appear by attachments without clearing the form', async () => {
 vi.mocked(request.post).mockRejectedValueOnce(Object.assign(new Error('文档已失效，请重新选择'), { status: 422, executionCode: 'ARTIFACT_NOT_FOUND' }));
 const close = mount(); await screen.findByLabelText('需求名称');
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 const error = await screen.findByText('文档已失效，请重新选择');
 expect(error.closest('.wf-manual-attachments')).toBeTruthy();expect(close).not.toHaveBeenCalled();
 expect(screen.getByLabelText('需求名称')).toHaveProperty('value', '原始标题');
});


test('closing nested preview returns to the same form draft without submitting or closing the task', async () => {
 const close = mount();
 fireEvent.change(await screen.findByLabelText('需求名称'), { target: { value: '尚未保存的草稿' } });
 fireEvent.click(screen.getByText('已有终稿').closest('article')!);
 const preview = screen.getByRole('dialog', { name: '文档预览' });
 const host = preview.parentElement!;
 expect(host.parentElement).toBe(document.body);
 fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
 expect(screen.queryByRole('dialog', { name: '文档预览' })).toBeNull();
 await waitFor(() => expect(document.activeElement).toBe(screen.getByText('已有终稿').closest('article')));
 expect((screen.getByLabelText('需求名称') as HTMLInputElement).value).toBe('尚未保存的草稿');
 expect(screen.getByText('已有终稿').closest('article')!).toBeTruthy();
 expect(close).not.toHaveBeenCalled();
 expect(request.post).not.toHaveBeenCalled();
 cleanup();
 expect(host.isConnected).toBe(false);
});

test('business conflict shows the server reason and keeps the form editable', async () => {
 const reason = '工作项已被其他操作更新，请刷新后重试';
 vi.mocked(request.post).mockRejectedValueOnce(Object.assign(new Error(reason), { status: 409, executionCode: 'WORK_ITEM_CONFLICT' }));
 const close = mount();
 await screen.findByLabelText('需求名称');
 fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
 expect(await screen.findByText(reason)).toBeTruthy();
 expect(close).not.toHaveBeenCalled();
 expect(screen.queryByRole('button', { name: '重试完成任务' })).toBeNull();
 expect((screen.getByLabelText('需求名称') as HTMLInputElement).disabled).toBe(false);
});
