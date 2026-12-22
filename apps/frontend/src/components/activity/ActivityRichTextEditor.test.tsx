import { readFileSync } from 'node:fs';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import type { ComponentProps } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { showNotification } from '@gate/gate-ui';
import { ActivityRichTextEditor } from './ActivityRichTextEditor';
import { localizeActivityEditorControls, localizeActivityTableControls } from './activityTableView';

const activityEditorCss = readFileSync('src/components/activity/activityEditor.css', 'utf8');


vi.mock('@gate/gate-ui', () => ({
    Avatar: () => null,
    Button: ({ children, ...props }: ComponentProps<'button'>) => <button {...props}>{children}</button>,
    showNotification: vi.fn(),
}));

vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: { user: { userId: string } | null }) => unknown) => selector({ user: { userId: 'user-me' } }),
}));

vi.mock('@/api/requirementApi', () => ({
    useAllUsersQuery: () => ({ data: [] }),
}));

const activityApiMocks = vi.hoisted(() => ({
    PROJECT_MATERIAL_MAX_UPLOAD_BYTES: 20 * 1024 * 1024,
    PROJECT_MATERIAL_MAX_UPLOAD_SIZE_LABEL: '20MB',
    uploadActivityAttachment: vi.fn(),
}));

vi.mock('@/api/projectMaterialsApi', () => activityApiMocks);

Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: () => ({
        matches: false,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
        addListener: () => undefined,
        removeListener: () => undefined,
        dispatchEvent: () => false,
    }),
});

async function findEditorSurface(container: HTMLElement) {
    return waitFor(() => {
        const editor = container.querySelector('.ProseMirror') as HTMLElement | null;
        expect(editor).not.toBeNull();
        return editor!;
    });
}

function createDeferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((resolvePromise, rejectPromise) => {
        resolve = resolvePromise;
        reject = rejectPromise;
    });
    return { promise, resolve, reject };
}

function createSizedFile(name: string, type: string, size: number) {
    const file = new File(['x'], name, { type });
    Object.defineProperty(file, 'size', {
        value: size,
    });
    return file;
}

afterEach(() => {
    cleanup();
    vi.clearAllMocks();
});

describe('ActivityRichTextEditor', () => {
    it('mounts the Notion-style Domternal editor with its supplied placeholder and counter', async () => {
        const { container, getByText, getByLabelText } = render(
            <ActivityRichTextEditor placeholder="写下讨论内容" />,
        );

        const surface = await findEditorSurface(container);
        expect(container.querySelector('.dm-editor.dm-notion-mode')).not.toBeNull();
        expect(getByLabelText('写下讨论内容')).not.toBeNull();
        expect(surface.getAttribute('contenteditable')).toBe('true');
        const counter = getByText('0/5000');
        expect(counter).not.toBeNull();
        expect(counter.parentElement?.getAttribute('data-activity-character-count')).not.toBeNull();
        expect(counter.parentElement?.className).toContain('absolute right-0');
        expect(counter.parentElement?.className).toContain('bottom-0 leading-[28px]');
        const editorRoot = container.querySelector('.activity-editor');
        expect(editorRoot?.className).toContain('relative');
        expect(editorRoot?.className).toContain('border-[var(--color-cmpt-input,var(--app-surface-alt))]');
        expect(editorRoot?.className).toContain('bg-[var(--color-cmpt-input,var(--app-surface-alt))]');
    });

    it('opens @ mention suggestions when the trigger immediately follows text', async () => {
        const fetchMentions = vi.fn(async () => [{ id: 'user-1', username: 'Alice' }]);
        const { container } = render(
            <ActivityRichTextEditor fetchMentions={fetchMentions} />,
        );
        const surface = await findEditorSurface(container);

        fireEvent.paste(surface, {
            clipboardData: {
                getData: (type: string) => (type === 'text/plain' ? '请@' : ''),
                types: ['text/plain'],
                items: [],
            },
        });

        await waitFor(() => expect(fetchMentions).toHaveBeenCalledWith(''));
        await waitFor(() => expect(document.querySelector('.activity-mention-suggestion')).not.toBeNull());
    });

    it('marks only the empty document placeholder as editor-empty', async () => {
        const { container, rerender } = render(
            <ActivityRichTextEditor placeholder="写下讨论内容" />,
        );
        const surface = await findEditorSurface(container);

        await waitFor(() => expect(surface.querySelector('p.is-empty.is-editor-empty[data-placeholder="写下讨论内容"]')).not.toBeNull());
        const emptyParagraph = surface.querySelector('p.is-empty.is-editor-empty[data-placeholder="写下讨论内容"]');
        const emptyParagraphStyle = window.getComputedStyle(emptyParagraph as Element);
        expect(emptyParagraphStyle.paddingTop).toMatch(/^0(?:px)?$/);
        expect(emptyParagraphStyle.paddingRight).toMatch(/^0(?:px)?$/);
        expect(emptyParagraphStyle.paddingBottom).toMatch(/^0(?:px)?$/);
        expect(emptyParagraphStyle.paddingLeft).toMatch(/^0(?:px)?$/);

        rerender(<ActivityRichTextEditor placeholder="写下讨论内容" value="已有内容" />);

        await waitFor(() => expect(surface.textContent).toContain('已有内容'));
        expect(surface.querySelector('.is-editor-empty')).toBeNull();
    });

    it('allows pasting JSON that exceeds the soft character limit', async () => {
        const onChange = vi.fn();
        const largeJson = JSON.stringify({ payload: 'x'.repeat(1100) });
        const { container, getByText } = render(
            <ActivityRichTextEditor maxCharacters={1000} onChange={onChange} />,
        );
        const surface = await findEditorSurface(container);

        fireEvent.paste(surface, {
            clipboardData: {
                getData: (type: string) => (type === 'text/plain' ? largeJson : ''),
                types: ['text/plain'],
                items: [],
            },
        });

        await waitFor(() => expect(surface.textContent).toContain('"payload"'));
        expect(surface.textContent).toContain('x'.repeat(32));
        expect(getByText(`${largeJson.length}/1000`).parentElement?.className).toContain('text-[var(--function-error,var(--app-danger))]');
        await waitFor(() => expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({
            content: largeJson,
            isOverLimit: true,
            canSubmit: false,
        })));
    });

    it('uploads pasted images as inline media', async () => {
        activityApiMocks.uploadActivityAttachment.mockResolvedValue({
            url: 'https://files.example/pasted.png',
            storage_object_id: 'storage-paste',
            file_name: 'pasted.png',
            size_bytes: 2048,
            content_type: 'image/png',
        });
        const onChange = vi.fn();
        const { container } = render(
            <ActivityRichTextEditor objectId="task-1" objectType="task" onChange={onChange} />,
        );
        const surface = await findEditorSurface(container);
        const file = new File(['png'], 'pasted.png', { type: 'image/png' });

        fireEvent.paste(surface, {
            clipboardData: {
                getData: () => '',
                items: [{ kind: 'file', type: 'image/png', getAsFile: () => file }],
                files: [file],
                types: ['Files'],
            },
        });

        await waitFor(() => expect(activityApiMocks.uploadActivityAttachment).toHaveBeenCalled());
        await waitFor(() => expect(onChange).toHaveBeenCalledWith(expect.objectContaining({
            canSubmit: true,
        })));
    });

    it('blocks paste events when clipboard data has no text and uploads are unavailable', async () => {
        const onChange = vi.fn();
        const { container } = render(
            <ActivityRichTextEditor onChange={onChange} />,
        );
        const surface = await findEditorSurface(container);
        const file = new File(['svg'], 'diagram.svg', { type: 'image/svg+xml' });

        fireEvent.paste(surface, {
            clipboardData: {
                getData: () => '',
                items: [{ kind: 'file', type: 'image/svg+xml', getAsFile: () => file }],
                files: [file],
                types: ['Files'],
            },
        });
        expect(activityApiMocks.uploadActivityAttachment).not.toHaveBeenCalled();
        expect(onChange).not.toHaveBeenCalledWith(expect.objectContaining({
            content: expect.stringContaining('diagram.svg'),
        }));
    });



    it('renders a compact comment bar with the character counter', async () => {
        const { container } = render(<ActivityRichTextEditor compact />);
        await findEditorSurface(container);

        expect(container.querySelector('.activity-editor--compact')).not.toBeNull();
        expect(container.querySelector('output')?.textContent).toBe('0/5000');
    });

    it('hides only the empty counter for the rule result reply appearance', async () => {
        const { container } = render(<ActivityRichTextEditor compact hideEmptyCounter />);
        const surface = await findEditorSurface(container);
        expect(container.querySelector('output')).toBeNull();
        fireEvent.paste(surface, {
            clipboardData: { getData: (type: string) => type === 'text/plain' ? '收到' : '', types: ['text/plain'], items: [] },
        });
        await vi.waitFor(() => expect(container.querySelector('output')?.textContent).toBe('2/5000'));
    });

    it('adds right padding to the compact activity editor prose mirror', () => {
        expect(activityEditorCss).toMatch(/\.activity-editor--compact \.dm-editor\.dm-notion-mode \.ProseMirror \{[\s\S]*padding-right: 100px;/);
    });

    it('keeps the master compact editing inset around the prose mirror', () => {
        expect(activityEditorCss).toMatch(/\.activity-composer \.activity-editor\.activity-editor--editing \.dm-editor\.dm-notion-mode \.ProseMirror \{[\s\S]*padding: 12px;/);
    });

    it('executes every advertised formatting shortcut with the matching block type', async () => {
        const { container } = render(<ActivityRichTextEditor />);
        const surface = await findEditorSurface(container);
        const root = container.querySelector('.activity-editor')!;

        fireEvent.keyDown(root, { code: 'Digit1', metaKey: true, altKey: true });
        expect(surface.querySelector('h1')).not.toBeNull();

        fireEvent.keyDown(root, { code: 'Digit2', metaKey: true, altKey: true });
        expect(surface.querySelector('h2')).not.toBeNull();

        fireEvent.keyDown(root, { code: 'Digit3', metaKey: true, altKey: true });
        expect(surface.querySelector('h3')).not.toBeNull();

        fireEvent.keyDown(root, { code: 'Digit8', metaKey: true, shiftKey: true });
        expect(surface.querySelector('ul')).not.toBeNull();

        fireEvent.keyDown(root, { code: 'Digit9', metaKey: true, shiftKey: true });
        expect(surface.querySelector('ol')).not.toBeNull();

        fireEvent.keyDown(root, { code: 'Digit7', metaKey: true, shiftKey: true });
        expect(surface.querySelector('ul[data-type="taskList"], ul li[data-checked], [data-type="taskItem"]')).not.toBeNull();

        fireEvent.keyDown(root, { code: 'Backslash', metaKey: true, shiftKey: true });
        expect(surface.querySelector('pre')).not.toBeNull();

        fireEvent.keyDown(root, { code: 'Period', altKey: true, shiftKey: true });
        expect(surface.querySelector('blockquote')).not.toBeNull();
    });

    it('does not render a leftover file panel', async () => {
        const { container } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="requirement" />,
        );
        await findEditorSurface(container);

        expect(container.querySelector('.bn-panel')).toBeNull();
        expect(container.querySelector('[data-testid="activity-file-panel"]')).toBeNull();
    });

    it('localizes table controls and removes the cell background action', () => {
        const controls = document.createElement('div');
        controls.innerHTML = [
            '<button aria-label="Column options"></button>',
            '<button aria-label="Cell color"></button>',
            '<button aria-label="Cell color"></button>',
            '<button aria-label="Merge cells"></button>',
            '<button aria-label="Cell alignment"><span>Alignment</span></button>',
            '<button aria-label="Align center"><span>Align center</span></button>',
            '<div class="dm-table-controls-dropdown" aria-label="Row options"><button aria-label="Insert Row Above"><span>Insert Row Above</span></button></div>',
        ].join('');

        localizeActivityTableControls(controls);

        expect(controls.querySelector('[aria-label="列操作"]')).not.toBeNull();
        expect(controls.querySelector('[aria-label="合并单元格"]')).not.toBeNull();
        expect(controls.querySelector('[aria-label="单元格对齐"] span')?.textContent).toBe('单元格对齐');
        expect(controls.querySelector('[aria-label="居中对齐"] span')?.textContent).toBe('居中对齐');
        expect(controls.querySelector('[aria-label="行操作"] [aria-label="在上方插入行"] span')?.textContent).toBe('在上方插入行');
        expect(controls.querySelectorAll('[aria-label="Cell color"]')).toHaveLength(0);
    });

    it('localizes table dropdowns through the editor observer path', () => {
        const controls = document.createElement('div');
        controls.innerHTML = '<div class="dm-table-controls-dropdown" aria-label="Column options"><button aria-label="Insert Column Left"><span>Insert Column Left</span></button><button aria-label="Delete Column"><span>Delete Column</span></button></div><button aria-label="Cell color"></button><button aria-label="Cell color"></button>';

        localizeActivityEditorControls(controls);

        expect(controls.querySelector('[aria-label="列操作"] [aria-label="在左侧插入列"] span')?.textContent).toBe('在左侧插入列');
        expect(controls.querySelector('[aria-label="删除列"] span')?.textContent).toBe('删除列');
        const directCellColor = document.createElement('button');
        directCellColor.setAttribute('aria-label', 'Cell color');
        controls.appendChild(directCellColor);
        localizeActivityEditorControls(directCellColor);
        expect(controls.querySelectorAll('[aria-label="Cell color"]')).toHaveLength(0);
    });

    it('deletes the whole table from the table-level control', async () => {
        const onChange = vi.fn();
        const tableMarkdown = '| 名称 | 状态 |\n| --- | --- |\n| 动态区 | 已完成 |';
        const { container, getByLabelText } = render(
            <ActivityRichTextEditor value={tableMarkdown} onChange={onChange} />,
        );
        await findEditorSurface(container);

        await waitFor(() => expect(container.querySelector('.dm-table-container table')).not.toBeNull());
        const deleteTableButton = getByLabelText('删除表格');
        expect(deleteTableButton.className).toContain('activity-table-delete-button');

        fireEvent.click(deleteTableButton);

        await waitFor(() => expect(container.querySelector('.dm-table-container table')).toBeNull());
        await waitFor(() => expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({
            content: '',
            plainTextLength: 0,
            canSubmit: false,
        })));
    });

    it('localizes text control panel labels', async () => {
        const controls = document.createElement('div');
        controls.className = 'dm-block-context-menu';
        controls.setAttribute('aria-label', 'Block options');
        controls.innerHTML = [
            '<button aria-label="Delete" title="Delete"><span>Delete</span></button>',
            '<button aria-label="Duplicate" title="Duplicate"><span>Duplicate</span></button>',
            '<div class="dm-block-context-menu-group-label">Turn into</div>',
            '<button aria-label="Heading 1"><span>Heading 1</span></button>',
            '<button aria-label="More options" title="More options"></button>',
        ].join('');

        localizeActivityEditorControls(controls);

        expect(controls.getAttribute('aria-label')).toBe('块操作');
        expect(controls.querySelector('[aria-label="删除"] span')?.textContent).toBe('删除');
        expect(controls.querySelector('[aria-label="复制"]')?.getAttribute('title')).toBe('复制');
        expect(controls.querySelector('.dm-block-context-menu-group-label')?.textContent).toBe('转换为');
        expect(controls.querySelector('[aria-label="一级标题"] span')?.textContent).toBe('一级标题');
        expect(controls.querySelector('[aria-label="更多选项"]')?.getAttribute('title')).toBe('更多选项');
    });

    it('localizes mounted text toolbar labels', async () => {
        const { container, getByLabelText, queryByLabelText } = render(<ActivityRichTextEditor />);
        await findEditorSurface(container);

        await waitFor(() => {
            expect(getByLabelText('文本格式')).not.toBeNull();
        });
        expect(getByLabelText('文字和背景颜色')).not.toBeNull();
        expect(getByLabelText('更多选项')).not.toBeNull();
        expect(queryByLabelText('Bold')).toBeNull();
    });



    it('opens the attachment picker for its advertised shortcut', async () => {
        const { container } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="requirement" />,
        );
        await findEditorSurface(container);
        const root = container.querySelector('.activity-editor')!;
        const attachmentInput = container.querySelector('input[type="file"]') as HTMLInputElement;
        const click = vi.spyOn(attachmentInput, 'click');

        fireEvent.keyDown(root, { code: 'KeyU', metaKey: true, shiftKey: true });

        expect(click).toHaveBeenCalledOnce();
    });

    it('limits the attachment picker to backend-supported file types', () => {
        const { getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="requirement" />,
        );
        const input = getByLabelText('添加附件') as HTMLInputElement;

        expect(input.accept).toContain('.svg');
        expect(input.accept).toContain('.pdf');
        expect(input.accept).toContain('.docx');
        expect(input.accept).toContain('.xlsx');
        expect(input.accept).toContain('.pptx');
        expect(input.accept).toContain('.md');
        expect(input.accept).toContain('.mp4');
        expect(input.accept).toContain('image/svg+xml');
        expect(input.accept).not.toBe('*/*');
    });

    it('reports uploaded file attachments through the composer callback', async () => {
        activityApiMocks.uploadActivityAttachment.mockResolvedValue({
            url: 'https://files.example/spec.pdf',
            storage_object_id: 'storage-1',
            file_name: 'spec.pdf',
            size_bytes: 1536,
            content_type: 'application/pdf',
        });
        const onChange = vi.fn();
        const onFileAttachmentsChange = vi.fn();
        const { container, getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" onChange={onChange} onFileAttachmentsChange={onFileAttachmentsChange} />,
        );
        const input = getByLabelText('添加附件');

        fireEvent.change(input, { target: { files: [new File(['specification'], 'spec.pdf', { type: 'application/pdf' })] } });

        await waitFor(() => expect(onFileAttachmentsChange).toHaveBeenLastCalledWith([expect.objectContaining({
            storageObjectId: 'storage-1',
            fileName: 'spec.pdf',
            fileSize: 1536,
            contentType: 'application/pdf',
            sourceUrl: 'https://files.example/spec.pdf',
            downloadUrl: 'https://files.example/spec.pdf',
            localFile: expect.any(File),
        })]));
        await waitFor(() => expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({
            attachments: [expect.objectContaining({
                storageObjectId: 'storage-1',
                fileName: 'spec.pdf',
                fileSize: 1536,
                contentType: 'application/pdf',
                sourceUrl: 'https://files.example/spec.pdf',
                downloadUrl: 'https://files.example/spec.pdf',
                localFile: expect.any(File),
            })],
            content: '',
            canSubmit: true,
        })));
        expect(container.querySelector('[aria-label="已添加附件"]')).toBeNull();
    });

    it('does not show a local notification when pre-upload fails', async () => {
        activityApiMocks.uploadActivityAttachment.mockRejectedValue(new Error('pre-upload failed'));
        const onAttachmentUploadsChange = vi.fn();
        const { getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" onAttachmentUploadsChange={onAttachmentUploadsChange} />,
        );
        const input = getByLabelText('添加附件');

        fireEvent.change(input, { target: { files: [new File(['specification'], 'spec.pdf', { type: 'application/pdf' })] } });

        await waitFor(() => expect(onAttachmentUploadsChange).toHaveBeenLastCalledWith([]));
        expect(activityApiMocks.uploadActivityAttachment).toHaveBeenCalledOnce();
        expect(showNotification).not.toHaveBeenCalled();
    });

    it('rejects oversized attachments before pre-upload', () => {
        const { getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" />,
        );
        const input = getByLabelText('添加附件');

        fireEvent.change(input, {
            target: {
                files: [createSizedFile('huge.pdf', 'application/pdf', 20 * 1024 * 1024 + 1)],
            },
        });

        expect(activityApiMocks.uploadActivityAttachment).not.toHaveBeenCalled();
        expect(showNotification).toHaveBeenCalledWith({
            type: 'error',
            message: '「huge.pdf」超过 20MB，请重新上传',
        });
    });

    it('rejects unsupported attachment types with a Chinese message before pre-upload', () => {
        const { getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" />,
        );
        const input = getByLabelText('添加附件');

        fireEvent.change(input, {
            target: {
                files: [new File(['audio'], 'flower-street.mp3', { type: 'audio/mpeg' })],
            },
        });

        expect(activityApiMocks.uploadActivityAttachment).not.toHaveBeenCalled();
        expect(showNotification).toHaveBeenCalledWith({
            type: 'error',
            message: expect.stringMatching(/附件仅支持.*flower-street\.mp3 暂不支持/),
        });
    });

    it('rejects oversized inline media before pre-upload', async () => {
        const { container, getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" />,
        );
        const surface = await findEditorSurface(container);
        const input = getByLabelText('插入媒体');

        fireEvent.change(input, {
            target: {
                files: [createSizedFile('huge.png', 'image/png', 20 * 1024 * 1024 + 1)],
            },
        });

        expect(activityApiMocks.uploadActivityAttachment).not.toHaveBeenCalled();
        expect(showNotification).toHaveBeenCalledWith({
            type: 'error',
        message: '「huge.png」超过 20MB，请重新上传',
        });
        expect(surface.querySelector('.domternal-image-uploading')).toBeNull();
    });

    it('rejects file selection beyond the five attachment limit before uploading', async () => {
        const onChange = vi.fn();
        const { getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" onChange={onChange} />,
        );
        const input = getByLabelText('添加附件');
        const files = Array.from({ length: 6 }, (_, index) => new File([`file-${index}`], `file-${index}.pdf`, { type: 'application/pdf' }));

        fireEvent.change(input, { target: { files } });

        expect(activityApiMocks.uploadActivityAttachment).not.toHaveBeenCalled();
    });

    it('rejects extra attachments once five files are already added', async () => {
        activityApiMocks.uploadActivityAttachment.mockImplementation(async (file: File) => ({
            url: `https://files.example/${file.name}`,
            storage_object_id: `storage-${file.name}`,
            file_name: file.name,
            size_bytes: 1536,
            content_type: file.type,
        }));
        const onFileAttachmentsChange = vi.fn();
        const { getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" onFileAttachmentsChange={onFileAttachmentsChange} />,
        );
        const input = getByLabelText('添加附件');
        const firstFive = Array.from({ length: 5 }, (_, index) => new File([`file-${index}`], `file-${index}.pdf`, { type: 'application/pdf' }));

        fireEvent.change(input, { target: { files: firstFive } });
        await waitFor(() => expect(onFileAttachmentsChange).toHaveBeenLastCalledWith(expect.arrayContaining([
            expect.objectContaining({ storageObjectId: 'storage-file-0.pdf' }),
            expect.objectContaining({ storageObjectId: 'storage-file-4.pdf' }),
        ])));
        expect(onFileAttachmentsChange.mock.calls[onFileAttachmentsChange.mock.calls.length - 1]?.[0]).toHaveLength(5);

        activityApiMocks.uploadActivityAttachment.mockClear();
        fireEvent.change(input, { target: { files: [new File(['overflow'], 'overflow.pdf', { type: 'application/pdf' })] } });

        expect(activityApiMocks.uploadActivityAttachment).not.toHaveBeenCalled();
    });

    it('keeps image files from the attachment picker as file attachments instead of editor media', async () => {
        activityApiMocks.uploadActivityAttachment.mockResolvedValue({
            url: 'https://files.example/photo.png',
            storage_object_id: 'storage-img',
            file_name: 'photo.png',
            size_bytes: 2048,
            content_type: 'image/png',
        });
        const onChange = vi.fn();
        const onFileAttachmentsChange = vi.fn();
        const { container, getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" onChange={onChange} onFileAttachmentsChange={onFileAttachmentsChange} />,
        );
        const surface = await findEditorSurface(container);
        const input = getByLabelText('添加附件');

        fireEvent.change(input, { target: { files: [new File(['png'], 'photo.png', { type: 'image/png' })] } });

        await waitFor(() => expect(onFileAttachmentsChange).toHaveBeenLastCalledWith([expect.objectContaining({
            storageObjectId: 'storage-img',
            fileName: 'photo.png',
            fileSize: 2048,
            contentType: 'image/png',
            sourceUrl: 'https://files.example/photo.png',
            downloadUrl: 'https://files.example/photo.png',
            localFile: expect.any(File),
        })]));
        expect(surface.querySelector('img')).toBeNull();
        await waitFor(() => expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({
            attachments: [expect.objectContaining({ storageObjectId: 'storage-img' })],
            canSubmit: true,
        })));
    });

    it('inserts uploaded media into the editor instead of the file list', async () => {
        const upload = createDeferred<{
            url: string;
            storage_object_id: string;
            file_name: string;
            size_bytes: number;
            content_type: string;
        }>();
        activityApiMocks.uploadActivityAttachment.mockReturnValue(upload.promise);
        const onChange = vi.fn();
        const onFileAttachmentsChange = vi.fn();
        const { container, getByLabelText, queryByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" onChange={onChange} onFileAttachmentsChange={onFileAttachmentsChange} />,
        );
        const surface = await findEditorSurface(container);
        const input = getByLabelText('插入媒体');

        fireEvent.change(input, { target: { files: [new File(['png'], 'photo.png', { type: 'image/png' })] } });

        const placeholder = await waitFor(() => {
            const loading = surface.querySelector('.domternal-image-uploading') as HTMLElement | null;
            expect(loading).not.toBeNull();
            return loading!;
        });
        expect(getComputedStyle(placeholder).width).toBe('150px');
        expect(getComputedStyle(placeholder).height).toBe('150px');
        expect(placeholder.classList.contains('dm-image-resizable')).toBe(true);
        expect(getComputedStyle(placeholder).display).toBe('inline-block');
        expect(getComputedStyle(placeholder).lineHeight).toMatch(/^0(px)?$/);
        expect(getComputedStyle(placeholder).verticalAlign).toBe('baseline');
        expect(getComputedStyle(placeholder).borderStyle).toBe('dashed');
        expect(getComputedStyle(placeholder).marginLeft).toMatch(/^0(px)?$/);
        expect(getComputedStyle(placeholder).marginRight).toMatch(/^0(px)?$/);
        expect(surface.querySelector('.dm-image-resizable img')).toBeNull();
        upload.resolve({
            url: 'https://files.example/photo.png',
            storage_object_id: 'storage-img',
            file_name: 'photo.png',
            size_bytes: 2048,
            content_type: 'image/png',
        });
        await waitFor(() => {
            expect(surface.querySelector('.domternal-image-uploading')).toBeNull();
            const image = surface.querySelector('.dm-image-resizable img');
            expect(image?.getAttribute('src')).toBe('https://files.example/photo.png');
            expect(image?.getAttribute('alt')).toBe('photo.png');
        });
        expect(activityApiMocks.uploadActivityAttachment).toHaveBeenCalledWith(
            expect.any(File),
            expect.objectContaining({
                category: 'activity-inline-media',
                entityType: 'task',
                entityId: 'item-1',
            }),
        );
        const firstContentNode = Array.from(surface.children).find((element) => !element.classList.contains('ProseMirror-separator'));
        expect(firstContentNode?.classList.contains('dm-image-resizable')).toBe(true);
        expect(queryByLabelText('已添加附件')).toBeNull();
        await waitFor(() => expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({
            attachments: [],
            limenMediaAttachments: [expect.objectContaining({
                storageObjectId: 'storage-img',
                fileName: 'photo.png',
                localFile: expect.any(File),
                downloadUrl: 'https://files.example/photo.png',
            })],
            canSubmit: true,
        })));
        expect(onFileAttachmentsChange).not.toHaveBeenCalledWith(expect.arrayContaining([
            expect.objectContaining({ storageObjectId: 'storage-img' }),
        ]));
    });

    it('keeps consecutively uploaded images adjacent for editor spacing', async () => {
        const firstUpload = createDeferred<{
            url: string;
            storage_object_id: string;
            file_name: string;
            size_bytes: number;
            content_type: string;
        }>();
        const secondUpload = createDeferred<{
            url: string;
            storage_object_id: string;
            file_name: string;
            size_bytes: number;
            content_type: string;
        }>();
        activityApiMocks.uploadActivityAttachment
            .mockReturnValueOnce(firstUpload.promise)
            .mockReturnValueOnce(secondUpload.promise);
        const { container, getByLabelText } = render(
            <ActivityRichTextEditor objectId="item-1" objectType="task" />,
        );
        const surface = await findEditorSurface(container);
        const input = getByLabelText('插入媒体');

        fireEvent.change(input, {
            target: {
                files: [
                    new File(['one'], 'one.png', { type: 'image/png' }),
                    new File(['two'], 'two.png', { type: 'image/png' }),
                ],
            },
        });

        const placeholders = await waitFor(() => {
            const loading = surface.querySelectorAll<HTMLElement>('.domternal-image-uploading');
            expect(loading).toHaveLength(2);
            return Array.from(loading);
        });
        expect(placeholders[0].classList.contains('dm-image-resizable')).toBe(true);
        expect(placeholders[1].classList.contains('dm-image-resizable')).toBe(true);
        expect(getComputedStyle(placeholders[0]).display).toBe('inline-block');
        expect(getComputedStyle(placeholders[1]).display).toBe('inline-block');
        expect(getComputedStyle(placeholders[0]).verticalAlign).toBe('baseline');
        expect(getComputedStyle(placeholders[1]).verticalAlign).toBe('baseline');
        expect(getComputedStyle(placeholders[0]).borderStyle).toBe('dashed');
        expect(getComputedStyle(placeholders[1]).borderStyle).toBe('dashed');
        expect(getComputedStyle(placeholders[0]).marginLeft).toMatch(/^0(px)?$/);
        expect(getComputedStyle(placeholders[0]).marginRight).toMatch(/^0(px)?$/);
        expect(getComputedStyle(placeholders[1]).marginLeft).toBe('4px');
        expect(getComputedStyle(placeholders[1]).marginRight).toMatch(/^0(px)?$/);
        firstUpload.resolve({
            url: 'https://files.example/one.png',
            storage_object_id: 'storage-img-1',
            file_name: 'one.png',
            size_bytes: 1024,
            content_type: 'image/png',
        });
        secondUpload.resolve({
            url: 'https://files.example/two.png',
            storage_object_id: 'storage-img-2',
            file_name: 'two.png',
            size_bytes: 1024,
            content_type: 'image/png',
        });

        await waitFor(() => {
            expect(surface.querySelectorAll('.domternal-image-uploading')).toHaveLength(0);
            expect(surface.querySelectorAll('.dm-image-resizable img')).toHaveLength(2);
        });
        expect(surface.querySelector('.dm-image-resizable + .dm-image-resizable img')?.getAttribute('src')).toBe('https://files.example/two.png');
    });


    it('prevents dragging an inserted image', async () => {
        const { container } = render(<ActivityRichTextEditor />);
        await findEditorSurface(container);
        const imageNode = document.createElement('div');
        imageNode.className = 'dm-image-resizable ProseMirror-selectednode';
        const resizeHandle = document.createElement('div');
        resizeHandle.className = 'dm-image-handle';
        const image = document.createElement('img');
        imageNode.append(resizeHandle, image);
        container.querySelector('.activity-editor')!.appendChild(imageNode);

        expect(fireEvent.dragStart(image)).toBe(false);
        expect(fireEvent.mouseDown(image)).toBe(false);
        expect(imageNode.className).toContain('ProseMirror-selectednode');
        expect(resizeHandle.className).toContain('dm-image-handle');
    });

    it('blocks file drag-and-drop events before Domternal handles them', async () => {
        const { container } = render(<ActivityRichTextEditor objectId="task-1" objectType="task" />);
        await findEditorSurface(container);
        const editorRoot = container.querySelector('.activity-editor') as HTMLElement;
        const file = new File(['svg'], 'diagram.svg', { type: 'image/svg+xml' });
        const dataTransfer = {
            files: [file],
            types: ['Files'],
        };

        expect(fireEvent.dragEnter(editorRoot, { dataTransfer })).toBe(false);
        expect(fireEvent.dragOver(editorRoot, { dataTransfer })).toBe(false);
        expect(fireEvent.drop(editorRoot, { dataTransfer })).toBe(false);
        expect(activityApiMocks.uploadActivityAttachment).not.toHaveBeenCalled();
    });


    it('keeps editor code blocks and table chrome on the secondary background', () => {
        expect(activityEditorCss).toMatch(/\.activity-editor \.dm-editor\.dm-notion-mode \.ProseMirror pre \{[\s\S]*background: var\(--color-bg-secondary, var\(--app-surface-alt, #f6f6f6\)\);/);
        expect(activityEditorCss).toMatch(/\.activity-editor \.dm-editor\.dm-notion-mode \.ProseMirror th \{[\s\S]*background: var\(--color-bg-secondary, var\(--app-surface-alt, #f6f6f6\)\);/);
        expect(activityEditorCss).toMatch(/\.activity-editor \.dm-editor\.dm-notion-mode \.dm-table-container \.tableWrapper \{[\s\S]*border: 1px solid var\(--color-line-border-subtle, var\(--app-border, #e5e7eb\)\);[\s\S]*padding: 6px;/);
        expect(activityEditorCss).toMatch(/\.activity-editor \.dm-editor\.dm-notion-mode \.dm-table-container \.tableWrapper > table \{[\s\S]*margin: 0;/);
        expect(activityEditorCss).toMatch(/\.activity-editor \.dm-editor\.dm-notion-mode \.activity-table-delete-button \{[\s\S]*position: absolute;[\s\S]*color: var\(--function-error, var\(--app-danger, #f04438\)\);/);
    });

});

it.each(['', '已有动态'])('keeps Enter and slash commands working with Tiptap loaded (initial content: %s)', async (value) => {
    // 同一页面加载新内核后，动态区仍必须使用可互操作的 ProseMirror 节点和命令。
    const { Editor } = await import('@tiptap/core');
    const { createExtensions } = await import('../rich-text-editor/extensions');
    const requirementEditor = new Editor({ extensions: createExtensions('需求描述'), content: '<p>需求</p>' });
    try {
        const { container } = render(<ActivityRichTextEditor value={value} />);
        const surface = await findEditorSurface(container);
        const paste = (text: string) => fireEvent.paste(surface, { clipboardData: { getData: (type: string) => type === 'text/plain' ? text : '', types: ['text/plain'], items: [] } });
        paste('动态第一行');
        fireEvent.keyDown(surface, { key: 'Enter', code: 'Enter', keyCode: 13 });
        paste('/');
        await waitFor(() => expect(surface.querySelectorAll('p').length).toBeGreaterThan(1));
        await waitFor(() => expect(document.querySelector('.activity-slash-menu')).not.toBeNull());
        fireEvent.keyDown(surface, { key: 'Enter', code: 'Enter', keyCode: 13 });
        paste('动态标题');
        await waitFor(() => expect(surface.querySelector('h1')?.textContent).toContain('动态标题'));
        if (value) expect(surface.textContent).toContain(value);
        expect(requirementEditor.getText()).toBe('需求');
    } finally { requirementEditor.destroy(); }
});
