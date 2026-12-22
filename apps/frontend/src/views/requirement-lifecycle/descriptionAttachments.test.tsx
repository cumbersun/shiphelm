import { fireEvent, render, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { useState, type ReactNode } from 'react';
import { FileUpload, type FileUploadItem } from '@/ui/FileUpload';
import { RequirementAttachmentUploadButton } from './RequirementAttachmentUploadButton';
import { isAllowedRequirementAttachmentFile, REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES } from './requirementAttachmentModel';
import { RequirementDescriptionAttachments } from './RequirementDescriptionAttachments';

const m = vi.hoisted(() => ({ rows: [] as Array<{id: string; entityType: string; entityId: string; fileUrl: string; fileName?: string; createdAt: string}>, upload: vi.fn(), create: vi.fn(), remove: vi.fn(), preview: vi.fn(), refresh: vi.fn() }));
vi.mock('@/ui', () => ({
    InlineLoading: () => <span>loading</span>,
    InlineDeleteConfirmTooltip: ({ children, opened, onConfirm }: { children: ReactNode; opened: boolean; onConfirm: () => void }) => <>{children}{opened ? <button type="button" onClick={onConfirm}>确认删除</button> : null}</>,
}));
vi.mock('@gate/gate-ui', () => ({
    showNotification: vi.fn(),
    Tooltip: ({ children, label }: { children: ReactNode; label: ReactNode }) => <>{children}<div role="tooltip">{label}</div></>,
}));
vi.mock('@/api/projectMaterialsApi', () => ({ uploadProjectMaterial: m.upload }));
vi.mock('@/api/attachmentApi', () => ({
    REQUIREMENT_ATTACHMENT_ENTITY_TYPE: 'requirement', REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY: 'requirement-attachment', REQUIREMENT_ATTACHMENT_MAX_COUNT: 10,
    useAttachmentsQuery: () => ({data: {list: m.rows}, refetch: m.refresh}),
    useDeleteAttachmentsMutation: () => ({mutateAsync: m.remove}),
    createAttachment: m.create, deleteAttachment: vi.fn(), getAttachmentContentUrl: (id: string) => `/api/attachments/${id}/content`,
}));
vi.mock('@tanstack/react-query', () => ({useQueryClient: () => ({invalidateQueries: m.refresh})}));
vi.mock('@/components/GlobalPreviewModal/store', () => ({openPreviewModal: m.preview}));
vi.mock('antd', () => ({
    message: {error: vi.fn()},
    App: {useApp: () => ({message: {success: vi.fn(), error: vi.fn()}})},
    Tooltip: ({children}: {children: ReactNode}) => children,
    Upload: Object.assign(({beforeUpload, children}: {beforeUpload: (file: File) => void; children: ReactNode}) => <div><input type="file" onChange={(e) => { for (const file of Array.from(e.target.files ?? [])) beforeUpload(file); }}/>{children}</div>, {LIST_IGNORE: 'ignore'}),
}));

const url = 'https://cdn.example.com/artifact/test/shared/material_20260915_080000_123456.md';
beforeEach(() => {
    vi.clearAllMocks(); m.rows = [];
    m.upload.mockResolvedValue({url});
    m.create.mockResolvedValue({id: 'new'});
    m.remove.mockResolvedValue({});
});
for (const entity of ['requirement'] as const) {
    const page = () => <RequirementDescriptionAttachments requirementId="item-1"/>;
    it(`${entity}: submits original filename with uploaded URL`, async () => {
        const view = render(page());
        const file = new File(['# hello'], '需求说明（最终版）.md', {type: 'text/markdown'});
        fireEvent.change(view.container.querySelector('input[type="file"]')!, {target: {files: [file]}});
        await waitFor(() => expect(m.create).toHaveBeenCalledWith({entityType: entity, entityId: 'item-1', fileUrl: url, fileName: file.name}));
    });
    it(`${entity}: reload displays original name and passes it to preview`, () => {
        m.rows = [{id: 'a', entityType: entity, entityId: 'item-1', fileUrl: url, fileName: '需求?说明%20（最终版）.md', createdAt: ''}];
        const first = render(page()); first.unmount();
        const view = render(page());
        const name = m.rows[0].fileName!;
        fireEvent.click(view.getByText(name));
        expect(m.preview).toHaveBeenCalledWith(expect.objectContaining({fileName: name, url: '/api/attachments/a/content'}));
        expect(view.getByTitle(name)).toBeTruthy();
    });
    it(`${entity}: legacy attachments use filename from URL`, () => {
        m.rows = [{id: 'old', entityType: entity, entityId: 'item-1', fileUrl: url, createdAt: ''}];
        const view = render(page());
        fireEvent.click(view.getByText('material_20260915_080000_123456.md'));
        expect(m.preview).toHaveBeenCalledWith(expect.objectContaining({fileName: 'material_20260915_080000_123456.md'}));
    });
}

it('requirement: labels the upload button and opens the existing file picker', () => {
    const view = render(<RequirementDescriptionAttachments requirementId="item-1" />);
    const upload = view.getByRole('button', { name: '上传附件' });
    expect(upload.textContent).toBe('上传附件');
    const input = view.container.querySelector<HTMLInputElement>('input[type="file"]')!;
    const click = vi.spyOn(input, 'click').mockImplementation(() => {});
    fireEvent.click(upload);
    expect(click).toHaveBeenCalledOnce();
    click.mockRestore();
});

it('requirement: read-only attachments retain preview without remove or upload actions', () => {
    m.rows = [{id: 'a', entityType: 'requirement', entityId: 'item-1', fileUrl: url, fileName: '说明.md', createdAt: ''}];
    const view = render(<RequirementDescriptionAttachments requirementId="item-1" readOnly />);
    expect(view.queryByRole('button', { name: '上传附件' })).toBeNull();
    expect(view.queryByRole('button', { name: '移除 说明.md' })).toBeNull();
    fireEvent.click(view.getByText('说明.md'));
    expect(m.preview).toHaveBeenCalledOnce();
});

it('requirement: deletes only after confirmation', async () => {
    m.rows = [{id: 'a', entityType: 'requirement', entityId: 'item-1', fileUrl: url, fileName: '说明.md', createdAt: ''}];
    const view = render(<RequirementDescriptionAttachments requirementId="item-1" />);
    fireEvent.click(view.getByRole('button', { name: '移除 说明.md' }));
    expect(m.remove).not.toHaveBeenCalled();
    fireEvent.click(view.getByRole('button', { name: '确认删除' }));
    await waitFor(() => expect(m.remove).toHaveBeenCalledWith('a'));
});


it('shares the detailed upload guidance with creation and keeps local selection, drag/drop and removal', () => {
    const rejected = vi.fn();
    function CreationAttachments() {
        const [files, setFiles] = useState<FileUploadItem[]>([]);
        return <FileUpload compact value={files} onChange={setFiles} maxCount={10}
            validateFile={(file) => !isAllowedRequirementAttachmentFile(file) ? '格式不支持'
                : file.size > REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES ? '文件过大' : null}
            onValidationError={rejected}
            renderTrigger={(props) => <RequirementAttachmentUploadButton {...props} atLimit={files.length >= 10} deferred />} />;
    }
    const view = render(<CreationAttachments />);
    const button = view.getByRole('button', { name: '上传附件' });
    expect(button.className).toBe('requirement-description-upload');
    const tooltip = view.getByRole('tooltip');
    for (const text of ['图片', '视频', 'PDF', 'DOC/DOCX', 'XLS/XLSX', 'PPT/PPTX', 'TXT', 'MD', 'CSV', 'HTML', '压缩包', '50 MiB', '10 个', '创建需求后上传']) {
        expect(tooltip.textContent).toContain(text);
    }
    const input = view.container.querySelector<HTMLInputElement>('input[type="file"]')!;
    const click = vi.spyOn(input, 'click').mockImplementation(() => {});
    fireEvent.click(button); expect(click).toHaveBeenCalledOnce(); click.mockRestore();
    const file = new File(['hello'], '说明.pdf', { type: 'application/pdf' });
    fireEvent.change(input, { target: { files: [file] } });
    expect(view.getByText('说明.pdf')).toBeTruthy();
    expect(m.upload).not.toHaveBeenCalled(); expect(m.create).not.toHaveBeenCalled();
    const huge = new File(['x'], '大文件.pdf');
    Object.defineProperty(huge, 'size', { value: REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES + 1 });
    fireEvent.drop(button, { dataTransfer: { files: [new File(['x'], '程序.exe'), huge] } });
    expect(rejected).toHaveBeenCalledTimes(2);
    fireEvent.drop(button, { dataTransfer: { files: Array.from({ length: 10 }, (_, i) => new File(['x'], `${i}.txt`)) } });
    expect(rejected).toHaveBeenCalledTimes(3);
    expect((button as HTMLButtonElement).disabled).toBe(true);
    expect(view.getByRole('tooltip').textContent).toContain('已达 10 个附件上限');
    fireEvent.click(view.getByRole('button', { name: '移除 说明.pdf' }));
    expect((button as HTMLButtonElement).disabled).toBe(false);
    expect(view.queryByText('说明.pdf')).toBeNull();
});

it('detail uses the same file type, size and count guidance without deferred-upload messaging', () => {
    const view = render(<RequirementDescriptionAttachments requirementId="item-1" />);
    expect(view.getByRole('button', { name: '上传附件' }).className).toBe('requirement-description-upload');
    expect(view.getByRole('tooltip').textContent).toContain('50 MiB');
    expect(view.getByRole('tooltip').textContent).toContain('PDF');
    expect(view.getByRole('tooltip').textContent).not.toContain('创建需求后上传');
});
