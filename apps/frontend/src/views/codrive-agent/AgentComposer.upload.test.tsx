import { act, createEvent, fireEvent, render, renderHook, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { useState } from 'react';
import type { UploadsConfig } from '@/api/limen/uploads';
import { LIMEN_UPLOAD_ACCEPT, useLimenFileUpload } from '@/hooks/useLimenFileUpload';
import { AgentComposer } from './AgentComposer';
import { LimenFileChip } from './LimenFileChip';

const mocks = vi.hoisted(() => ({
    config: vi.fn(),
    upload: vi.fn(),
    material: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
}));
vi.mock('@/api/limen/uploads', () => ({
    fetchLimenUploadsConfig: mocks.config,
    uploadLimenFiles: mocks.upload,
}));
vi.mock('@/api/projectMaterialsApi', () => ({ uploadProjectMaterial: mocks.material }));
vi.mock('@/utils/antdStatic', () => ({ staticMessage: { warning: mocks.warning, error: mocks.error } }));

const limits: UploadsConfig = {
    allowed_extensions: LIMEN_UPLOAD_ACCEPT.split(','),
    max_file_size_mb: 1,
    max_total_size_mb: 2,
    max_files_per_message: 5,
    max_text_chars_per_file: 100,
};

function file(name: string, type = '', content = 'file content') {
    const value = new File([content], name, { type });
    // jsdom File 没有 text()，补齐浏览器的文件读取边界。
    Object.defineProperty(value, 'text', { value: vi.fn(async () => content) });
    return value;
}

function transfer(files: File[] = [], types = ['Files']) {
    return { files, types, dropEffect: 'none' };
}

function composerProps() {
    return {
        draft: '读取附件',
        mentions: [],
        onDraftChange: vi.fn(),
        onSend: vi.fn(),
        uiState: 'idle' as const,
        lastSentText: null,
        onDropFiles: vi.fn(),
    };
}

beforeEach(() => {
    vi.clearAllMocks();
    Object.assign(limits, {
        max_file_size_mb: 1,
        max_total_size_mb: 2,
        max_files_per_message: 5,
        max_text_chars_per_file: 100,
    });
    mocks.config.mockResolvedValue(limits);
    mocks.upload.mockImplementation(async ([value]: File[]) => ({
        file_ids: [{
            file_id: `id-${value.name}`,
            filename: value.name,
            size: value.size,
            virtual_path: `/mnt/user-data/uploads/${value.name}`,
        }],
    }));
    mocks.material.mockResolvedValue({ url: 'https://example.com/evidence.png' });
    URL.createObjectURL = vi.fn(() => 'blob:preview');
    URL.revokeObjectURL = vi.fn();
});

it('shows a drop hint over the input, keeps it across child elements, and clears it on leave', () => {
    const props = composerProps();
    const view = render(<AgentComposer {...props} />);
    const input = view.getByRole('textbox', { name: '消息输入' });
    const surface = input.closest('[data-agent-composer-surface]')!;
    const dataTransfer = transfer();

    fireEvent.dragEnter(surface, { dataTransfer });
    expect(view.getByRole('status').textContent).toBe('松开以上传文件');
    fireEvent.dragEnter(input, { dataTransfer });
    fireEvent.dragLeave(surface, { dataTransfer });
    expect(view.getByRole('status')).toBeTruthy();
    fireEvent.dragLeave(input, { dataTransfer });
    expect(view.queryByRole('status')).toBeNull();
    expect(props.onDropFiles).not.toHaveBeenCalled();
});

it('drops all files from the textarea once and prevents the browser from opening them', () => {
    const props = composerProps();
    const view = render(<AgentComposer {...props} />);
    const input = view.getByRole('textbox', { name: '消息输入' });
    const files = [file('report.pdf'), file('table.xlsx')];
    const dataTransfer = transfer(files);
    fireEvent.dragEnter(input, { dataTransfer });
    const over = createEvent.dragOver(input, { dataTransfer });
    fireEvent(input, over);
    expect(over.defaultPrevented).toBe(true);
    expect(dataTransfer.dropEffect).toBe('copy');
    const drop = createEvent.drop(input, { dataTransfer });
    fireEvent(input, drop);

    expect(drop.defaultPrevented).toBe(true);
    expect(props.onDropFiles).toHaveBeenCalledExactlyOnceWith(files);
    expect(view.queryByRole('status')).toBeNull();
    expect((input as HTMLTextAreaElement).value).toBe('读取附件');
});

it('preserves native text dragging and does not treat links as files', () => {
    const props = composerProps();
    const view = render(<AgentComposer {...props} />);
    const input = view.getByRole('textbox', { name: '消息输入' });
    const dataTransfer = transfer([], ['text/plain', 'text/uri-list']);
    const enter = createEvent.dragEnter(input, { dataTransfer });
    fireEvent(input, enter);
    const drop = createEvent.drop(input, { dataTransfer });
    fireEvent(input, drop);

    expect(enter.defaultPrevented).toBe(false);
    expect(drop.defaultPrevented).toBe(false);
    expect(view.queryByRole('status')).toBeNull();
    expect(props.onDropFiles).not.toHaveBeenCalled();
});

it('blocks file drops while a reply is running, matching the upload button state', () => {
    const props = composerProps();
    const view = render(<AgentComposer {...props} uiState="running" />);
    const input = view.getByRole('textbox', { name: '消息输入' });
    const dataTransfer = transfer([file('report.pdf')]);
    fireEvent.dragEnter(input, { dataTransfer });
    fireEvent.dragOver(input, { dataTransfer });
    const drop = createEvent.drop(input, { dataTransfer });
    fireEvent(input, drop);

    expect(dataTransfer.dropEffect).toBe('none');
    expect(drop.defaultPrevented).toBe(true);
    expect(props.onDropFiles).not.toHaveBeenCalled();
    expect(view.queryByRole('status')).toBeNull();
});

it('clears a pending drag hint when execution starts and ignores empty drops', () => {
    const props = composerProps();
    const view = render(<AgentComposer {...props} />);
    const input = view.getByRole('textbox', { name: '消息输入' });
    fireEvent.dragEnter(input, { dataTransfer: transfer() });
    view.rerender(<AgentComposer {...props} uiState="running" />);
    expect(view.queryByRole('status')).toBeNull();
    view.rerender(<AgentComposer {...props} />);
    fireEvent.dragEnter(input, { dataTransfer: transfer() });
    fireEvent.drop(input, { dataTransfer: transfer() });
    expect(view.queryByRole('status')).toBeNull();
    expect(props.onDropFiles).not.toHaveBeenCalled();
});

it('leaves composers without an upload callback unchanged', () => {
    const view = render(<AgentComposer {...composerProps()} onDropFiles={undefined} />);
    const input = view.getByRole('textbox', { name: '消息输入' });
    const event = createEvent.drop(input, { dataTransfer: transfer([file('report.pdf')]) });
    fireEvent(input, event);
    expect(event.defaultPrevented).toBe(false);
    expect(view.queryByRole('status')).toBeNull();
});

it('reports configuration failures and allows retrying the same file', async () => {
    mocks.config.mockRejectedValueOnce(new Error('offline'));
    const { result } = renderHook(useLimenFileUpload);
    const pdf = file('report.pdf');
    await act(async () => { await result.current.addFiles([pdf]); });
    expect(mocks.error).toHaveBeenCalledWith('获取附件上传配置失败，请稍后重试');
    expect(mocks.upload).not.toHaveBeenCalled();
    await act(async () => { await result.current.addFiles([pdf]); });
    await waitFor(() => expect(result.current.getUploadedFiles()).toHaveLength(1));
});

it.each([
    ['png', 'image/png'],
    ['jpg', 'image/jpeg'],
    ['jpeg', 'image/jpeg'],
    ['gif', 'image/gif'],
    ['webp', 'image/webp'],
    ['xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'],
    ['xls', 'application/vnd.ms-excel'],
    ['csv', 'text/csv'],
    ['html', 'text/html'],
    ['txt', 'text/plain'],
    ['md', 'text/markdown'],
    ['pdf', 'application/pdf'],
])('uploads .%s and supplies the existing message attachment contract', async (extension, mime) => {
    const { result } = renderHook(useLimenFileUpload);
    const value = file(`attachment.${extension}`, mime);
    await act(async () => { await result.current.addFiles([value]); });
    await waitFor(() => expect(result.current.pendingFiles[0]?.status).toBe('uploaded'));

    expect(mocks.upload).toHaveBeenCalledExactlyOnceWith([value]);
    expect(result.current.getUploadedFiles()[0]).toMatchObject({
        file_id: `id-${value.name}`,
        filename: value.name,
        extension: `.${extension}`,
        virtual_path: `/mnt/user-data/uploads/${value.name}`,
        is_current_turn_upload: true,
        is_file_id_consumed: false,
    });
    expect(LIMEN_UPLOAD_ACCEPT.split(',')).toContain(`.${extension}`);
    if (mime.startsWith('image/')) {
        expect(mocks.material).toHaveBeenCalledWith(value, { category: 'abee-bug-evidence' });
        expect(result.current.getUploadedFiles()[0].platform_url).toBe('https://example.com/evidence.png');
    } else {
        expect(mocks.material).not.toHaveBeenCalled();
    }
});

it('rejects unsupported extensions before requesting upload configuration', async () => {
    const { result } = renderHook(useLimenFileUpload);
    await act(async () => {
        await result.current.addFiles([file('archive.zip'), file('script.exe', 'image/png')]);
    });
    expect(mocks.warning).toHaveBeenCalledExactlyOnceWith('暂不支持该文件格式，请上传图片、表格、HTML 或文档类文件。');
    expect(mocks.upload).not.toHaveBeenCalled();
    expect(mocks.config).not.toHaveBeenCalled();
    expect(result.current.pendingFiles).toEqual([]);
});

it('accepts supported files from a mixed drop without counting rejected files against the limit', async () => {
    limits.max_files_per_message = 1;
    const { result } = renderHook(useLimenFileUpload);
    const pdf = file('REPORT.PDF');
    await act(async () => { await result.current.addFiles([pdf, file('archive.zip'), file('script.exe')]); });
    expect(mocks.upload).toHaveBeenCalledExactlyOnceWith([pdf]);
    expect(mocks.warning).toHaveBeenCalledTimes(1);
    expect(mocks.error).not.toHaveBeenCalled();
});

it('enforces text length while treating PDF and Excel as binary files', async () => {
    limits.max_text_chars_per_file = 4;
    const { result } = renderHook(useLimenFileUpload);
    await act(async () => { await result.current.addFiles([file('large.html'), file('report.pdf'), file('table.xlsx')]); });
    expect(mocks.error).toHaveBeenCalledWith('文本过长：large.html（单文件不超过 4 字符）');
    expect(mocks.upload.mock.calls.map(([files]) => files[0].name)).toEqual(['report.pdf', 'table.xlsx']);
});

it('enforces individual file size and count limits on drops', async () => {
    const { result } = renderHook(useLimenFileUpload);
    await act(async () => { await result.current.addFiles([file('large.pdf', '', 'x'.repeat(1024 * 1024 + 1))]); });
    expect(mocks.error).toHaveBeenCalledWith('文件过大：large.pdf（上限 1MB）');
    await act(async () => { await result.current.addFiles(Array.from({ length: 6 }, (_, i) => file(`${i}.pdf`))); });
    expect(mocks.error).toHaveBeenCalledWith('最多添加 5 个附件');
    expect(mocks.upload).not.toHaveBeenCalled();
});

it('keeps concurrent batches within the file count even when reading text is asynchronous', async () => {
    limits.max_files_per_message = 1;
    const { result } = renderHook(useLimenFileUpload);
    await act(async () => {
        await Promise.all([
            result.current.addFiles([file('first.txt')]),
            result.current.addFiles([file('second.txt')]),
        ]);
    });
    expect(mocks.upload).toHaveBeenCalledTimes(1);
    expect(result.current.pendingFiles).toHaveLength(1);
    expect(mocks.error).toHaveBeenCalledWith('最多添加 1 个附件');
});

it('keeps concurrent batches within the total size and releases capacity on removal', async () => {
    limits.max_total_size_mb = 8 / (1024 * 1024);
    const { result } = renderHook(useLimenFileUpload);
    await act(async () => {
        await Promise.all([
            result.current.addFiles([file('first.txt', '', '12345')]),
            result.current.addFiles([file('second.txt', '', '12345')]),
        ]);
    });
    expect(mocks.upload).toHaveBeenCalledTimes(1);
    expect(result.current.pendingFiles).toHaveLength(1);
    act(() => { result.current.removeFile(result.current.pendingFiles[0].id); });
    await act(async () => { await result.current.addFiles([file('third.txt', '', '12345')]); });
    expect(mocks.upload).toHaveBeenCalledTimes(2);
    expect(result.current.getUploadedFiles()[0]?.filename).toBe('third.txt');
});

it('keeps failed uploads out of message attachments and allows removing them', async () => {
    mocks.upload.mockRejectedValueOnce(new Error('offline'));
    const { result } = renderHook(useLimenFileUpload);
    await act(async () => { await result.current.addFiles([file('report.pdf')]); });
    await waitFor(() => expect(result.current.pendingFiles[0]?.status).toBe('error'));
    expect(result.current.getUploadedFiles()).toEqual([]);
    expect(mocks.error).toHaveBeenCalledWith('附件上传失败：report.pdf');
    act(() => { result.current.removeFile(result.current.pendingFiles[0].id); });
    expect(result.current.pendingFiles).toEqual([]);
});

it('shows a dropped attachment chip, sends its uploaded metadata, and clears the chip', async () => {
    const send = vi.fn();
    function Harness() {
        const upload = useLimenFileUpload();
        const [draft, setDraft] = useState('读取附件');
        return (
            <AgentComposer
                {...composerProps()}
                draft={draft}
                onDraftChange={setDraft}
                onDropFiles={(files) => void upload.addFiles(files)}
                attachmentPreview={upload.pendingFiles.map((value) => (
                    <LimenFileChip key={value.id} file={value} onRemove={() => upload.removeFile(value.id)} />
                ))}
                onSend={(text) => {
                    send(text, upload.getUploadedFiles());
                    upload.clearFiles();
                }}
            />
        );
    }
    const view = render(<Harness />);
    fireEvent.drop(view.getByRole('textbox', { name: '消息输入' }), { dataTransfer: transfer([file('report.pdf')]) });
    await waitFor(() => expect(view.getByText('report.pdf')).toBeTruthy());
    fireEvent.click(view.getByRole('button', { name: '发送' }));
    expect(send).toHaveBeenCalledWith('读取附件', [expect.objectContaining({ file_id: 'id-report.pdf', extension: '.pdf' })]);
    expect(view.queryByText('report.pdf')).toBeNull();
});
