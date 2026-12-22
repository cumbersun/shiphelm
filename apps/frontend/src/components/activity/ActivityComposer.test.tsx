import { act, cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import type { ComponentProps, ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ActivityComposer } from './ActivityComposer';

vi.mock('@gate/gate-ui', () => ({
    Tooltip: ({ children }: { children: ReactNode }) => <>{children}</>,
    Avatar: ({ className, name }: { className?: string; name?: string }) => <span className={className} data-testid="composer-avatar">{name}</span>,
    Button: ({ children, leftSection, loading, ...props }: ComponentProps<'button'> & { leftSection?: ReactNode; loading?: boolean }) => <button {...props}>{leftSection}{loading ? '加载中' : null}{children}</button>,
    InlineLoading: () => <span data-testid="gate-inline-loading" />,
    Loading: () => <span data-testid="gate-loading" />,
    Modal: Object.assign(({ children }: { children?: ReactNode }) => <div>{children}</div>, {
        Header: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
        Footer: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
    }),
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

beforeEach(() => { localStorage.clear(); });

afterEach(() => {
    cleanup();
    vi.clearAllMocks();
});

function createDeferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((resolvePromise, rejectPromise) => {
        resolve = resolvePromise;
        reject = rejectPromise;
    });
    return { promise, resolve, reject };
}

describe('activity send controls', () => {
    it.each([false, true])('supports Enter sending, with IME and repeat protection (compact=%s)', async (compact) => {
        localStorage.setItem('activity-send-mode', 'enter');
        const onSubmit = vi.fn().mockResolvedValue(undefined);
        const view = render(<ActivityComposer compact={compact} objectId="req-1" objectType="requirement" value="测试评论" onSubmit={onSubmit} />);
        await waitFor(() => expect((view.getByRole('button', { name: compact ? '发布回复' : '评论' }) as HTMLButtonElement).disabled).toBe(false));
        const editor = view.container.querySelector('.ProseMirror')!;
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter', isComposing: true });
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter', keyCode: 229 });
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter', repeat: true });
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter', shiftKey: true });
        expect(onSubmit).not.toHaveBeenCalled();
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter' });
        await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
        expect(onSubmit.mock.calls[0][0].content).toContain('测试评论');
    });

    it('shares the selected shortcut with replies and remembers it without losing drafts', async () => {
        const mainSubmit = vi.fn().mockResolvedValue(undefined);
        const replySubmit = vi.fn().mockResolvedValue(undefined);
        const view = render(<>
            <ActivityComposer objectId="req-1" objectType="requirement" value="主评论草稿" onSubmit={mainSubmit} />
            <ActivityComposer compact objectId="req-1" objectType="requirement" value="回复草稿" onSubmit={replySubmit} />
        </>);
        await waitFor(() => expect(view.container.querySelectorAll('.ProseMirror')).toHaveLength(2));
        view.getAllByRole('button', { name: '切换发送方式' }).forEach(button => expect(button.textContent).toContain('Ctrl + Enter'));
        fireEvent.click(view.getAllByRole('button', { name: '切换发送方式' })[0]);
        fireEvent.click(view.getByRole('button', { name: /^Enter 发送/ }));
        await waitFor(() => view.getAllByRole('button', { name: '切换发送方式' }).forEach(button => expect(button.textContent).toBe('Enter 发送')));
        fireEvent.click(view.getAllByRole('button', { name: '切换发送方式' })[1]);
        fireEvent.click(view.getByRole('button', { name: /Ctrl \+ Enter 发送/ }));
        await waitFor(() => view.getAllByRole('button', { name: '切换发送方式' }).forEach(button => expect(button.textContent).toContain('Ctrl + Enter')));
        const [main, reply] = view.container.querySelectorAll('.ProseMirror');
        fireEvent.keyDown(main, { key: 'Enter', code: 'Enter' });
        expect(mainSubmit).not.toHaveBeenCalled();
        expect(reply.textContent).toContain('回复草稿');
        fireEvent.keyDown(reply, { key: 'Enter', code: 'Enter', metaKey: true });
        await waitFor(() => expect(replySubmit).toHaveBeenCalledOnce());
        fireEvent.keyDown(main, { key: 'Enter', code: 'Enter', ctrlKey: true });
        await waitFor(() => expect(mainSubmit).toHaveBeenCalledOnce());
        view.unmount();
        const reopened = render(<ActivityComposer objectId="req-2" objectType="requirement" onSubmit={mainSubmit} />);
        expect(reopened.getByRole('button', { name: '切换发送方式' }).textContent).toContain('Ctrl + Enter');
        fireEvent.click(reopened.getByRole('button', { name: '切换发送方式' }));
        fireEvent.click(reopened.getByRole('button', { name: /^Enter 发送/ }));
        expect(reopened.getByRole('button', { name: '切换发送方式' }).textContent).toBe('Enter 发送');
    });

    it.each([false, true])('opens the existing attachment picker from the footer (compact=%s)', async (compact) => {
        const view = render(<ActivityComposer compact={compact} objectId="req-1" objectType="requirement" onSubmit={async () => undefined} />);
        await waitFor(() => expect(view.container.querySelector('.ProseMirror')).not.toBeNull());
        const click = vi.spyOn(view.getByLabelText('添加附件'), 'click').mockImplementation(() => undefined);
        fireEvent.click(view.getByRole('button', { name: '上传附件' }));
        expect(click).toHaveBeenCalledOnce();
        click.mockRestore();
    });

    it('keeps the draft after a failed send and allows retry with the default shortcut', async () => {
        const onSubmit = vi.fn().mockRejectedValueOnce(new Error('network unavailable')).mockResolvedValueOnce(undefined);
        const view = render(<ActivityComposer objectId="req-1" objectType="requirement" value="保留草稿" onSubmit={onSubmit} />);
        await waitFor(() => expect((view.getByRole('button', { name: '评论' }) as HTMLButtonElement).disabled).toBe(false));
        const editor = view.container.querySelector('.ProseMirror')!;
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter', metaKey: true });
        await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
        expect(editor.textContent).toBe('保留草稿');
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter', metaKey: true });
        await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(2));
    });

    it.each(['disabled', 'submitting'] as const)('does not submit or open attachments while %s', async (state) => {
        const onSubmit = vi.fn();
        const view = render(<ActivityComposer {...{ [state]: true }} objectId="req-1" objectType="requirement" value="草稿" onSubmit={onSubmit} />);
        await waitFor(() => expect(view.container.querySelector('.ProseMirror')).not.toBeNull());
        fireEvent.keyDown(view.container.querySelector('.ProseMirror')!, { key: 'Enter', code: 'Enter', metaKey: true });
        expect(onSubmit).not.toHaveBeenCalled();
        expect((view.getByRole('button', { name: '上传附件' }) as HTMLButtonElement).disabled).toBe(true);
        expect((view.getByRole('button', { name: '切换发送方式' }) as HTMLButtonElement).disabled).toBe(true);
    });

    it('preserves modifier Enter for editing and prevents duplicate in-flight submissions', async () => {
        const pending = createDeferred<void>();
        const onSubmit = vi.fn().mockReturnValue(pending.promise);
        const view = render(<ActivityComposer compact editing objectId="req-1" objectType="requirement" value="修改评论" onSubmit={onSubmit} />);
        await waitFor(() => expect((view.getByRole('button', { name: '保存编辑' }) as HTMLButtonElement).disabled).toBe(false));
        expect(view.queryByRole('button', { name: '切换发送方式' })).toBeNull();
        const editor = view.container.querySelector('.ProseMirror')!;
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter' });
        expect(onSubmit).not.toHaveBeenCalled();
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter', ctrlKey: true });
        fireEvent.keyDown(editor, { key: 'Enter', code: 'Enter', ctrlKey: true });
        expect(onSubmit).toHaveBeenCalledOnce();
        pending.resolve();
        await waitFor(() => expect(view.container.querySelector('.ProseMirror')?.textContent).toBe('修改评论'));
    });
});


describe('ActivityComposer', () => {
    it('reflows wrapped dock text without replacing the editor, and collapses after clearing', async () => {
        let measuredWidth = 500;
        const observers: Array<{ target?: Element; callback: ResizeObserverCallback }> = [];
        const OriginalObserver = globalThis.ResizeObserver;
        const rectSpy = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
            const height = this.matches('.ProseMirror') && this.textContent?.trim() && measuredWidth < 300 ? 54 : 18;
            return { x: 0, y: 0, top: 0, left: 0, right: measuredWidth, bottom: height, width: measuredWidth, height, toJSON: () => ({}) };
        });
        globalThis.ResizeObserver = class {
            record: (typeof observers)[number];
            constructor(callback: ResizeObserverCallback) { this.record = { callback }; observers.push(this.record); }
            observe(target: Element) { this.record.target = target; }
            unobserve() {}
            disconnect() {}
        } as typeof ResizeObserver;
        try {
            const onSubmit = vi.fn();
            const view = render(<div data-activity-composer-dock><ActivityComposer objectId="wrap-test" objectType="requirement" value="保留这段草稿" onSubmit={onSubmit} /></div>);
            const box = view.container.querySelector<HTMLElement>('.activity-composer__box')!;
            await waitFor(() => expect(box.dataset.multiline).toBe('false'));
            const editor = view.container.querySelector<HTMLElement>('.ProseMirror')!;
            const observer = observers.find(item => item.target === box)!;
            editor.focus();
            measuredWidth = 240;
            act(() => observer.callback([{ contentRect: { width: measuredWidth } } as ResizeObserverEntry], {} as ResizeObserver));
            expect(box.dataset.multiline).toBe('true');
            expect(view.container.querySelector('.ProseMirror')).toBe(editor);
            expect(document.activeElement).toBe(editor);
            expect(editor.textContent).toContain('保留这段草稿');

            fireEvent.click(view.getByRole('button', { name: '清空内容' }));
            await waitFor(() => expect(box.dataset.multiline).toBe('false'));
            expect(editor.textContent?.trim()).toBe('');
            expect(onSubmit).not.toHaveBeenCalled();
        } finally {
            cleanup();
            rectSpy.mockRestore();
            globalThis.ResizeObserver = OriginalObserver;
        }
    });

    it.each([
        '.activity-composer__box',
        '.activity-composer__input-row',
        '.activity-composer__footer',
        '.activity-composer__counter output',
    ])('focuses the editor when clicking the composer space at %s', async (selector) => {
        const { container } = render(
            <ActivityComposer objectId="requirement-1" objectType="requirement" onSubmit={async () => undefined} />,
        );
        const editor = await waitFor(() => {
            const element = container.querySelector<HTMLElement>('.ProseMirror');
            expect(element).not.toBeNull();
            return element!;
        });

        fireEvent.click(container.querySelector(selector)!);

        await waitFor(() => expect(document.activeElement).toBe(editor));
    });

    it.each(['disabled', 'submitting'] as const)('does not focus the editor from the container while %s', async (state) => {
        const { container } = render(
            <ActivityComposer {...{ [state]: true }} objectId="requirement-1" objectType="requirement" onSubmit={async () => undefined} />,
        );
        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());

        fireEvent.click(container.querySelector('.activity-composer__box')!);

        expect(document.activeElement).not.toBe(container.querySelector('.ProseMirror'));
    });

    it('keeps toolbar controls focused when their nested content is clicked', async () => {
        const onAction = vi.fn();
        const { container, getByRole, getByText } = render(
            <ActivityComposer
                objectId="requirement-1"
                objectType="requirement"
                toolbarLeading={<button type="button" onClick={onAction}><span>附件操作</span></button>}
                onSubmit={async () => undefined}
            />,
        );
        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());
        const button = getByRole('button', { name: '附件操作' });
        button.focus();

        fireEvent.click(getByText('附件操作'));

        expect(onAction).toHaveBeenCalledOnce();
        expect(document.activeElement).toBe(button);
    });

    it('leaves clicks within existing text to the editor without refocusing it', async () => {
        const { container } = render(
            <ActivityComposer objectId="requirement-1" objectType="requirement" value="已有内容" onSubmit={async () => undefined} />,
        );
        const editor = await waitFor(() => {
            const element = container.querySelector<HTMLElement>('.ProseMirror');
            expect(element?.textContent).toBe('已有内容');
            return element!;
        });
        const focus = vi.spyOn(editor, 'focus');

        fireEvent.click(editor.querySelector('p')!);

        expect(focus).not.toHaveBeenCalled();
        focus.mockRestore();
    });

    it('supports a project-only inline toolbar without changing the default composer', async () => {
        const { container, getByLabelText, queryByTestId } = render(
            <ActivityComposer
                hideAvatar
                iconOnlySubmit
                objectId="project-1"
                objectType="project"
                toolbarLeading={<div aria-label="发布类型">项目进展</div>}
                onSubmit={async () => undefined}
            />,
        );

        expect(queryByTestId('composer-avatar')).toBeNull();
        expect(getByLabelText('发布类型').parentElement?.parentElement?.getAttribute('data-node-id')).toBe('2542:70289');
        expect(getByLabelText('发布动态').textContent).not.toContain('评论');
        expect(getByLabelText('发布动态').className).toContain('activity-composer__send');
        expect(container.querySelector('.activity-composer__box')).not.toBeNull();
        expect(getByLabelText('发布类型').parentElement?.parentElement?.className).toContain('activity-composer__footer');
    });

    it('keeps the master composer as the default presentation', async () => {
        const { container, getByLabelText, queryByTestId } = render(
            <ActivityComposer objectId="requirement-1" objectType="requirement" onSubmit={async () => undefined} />,
        );

        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());
        expect(container.querySelector('.activity-composer__box')).not.toBeNull();
        expect(getByLabelText('评论')).not.toBeNull();
        expect(queryByTestId('composer-avatar')).toBeNull();
    });

    it('can compact the embedded footer to a 32px control row', () => {
        const { getByLabelText } = render(
            <ActivityComposer
                compactFooter
                footerClassName="px-3"
                hideAvatar
                iconOnlySubmit
                objectId="project-1"
                objectType="project"
                onSubmit={async () => undefined}
            />,
        );

        expect(getByLabelText('发布动态').parentElement?.parentElement?.className).toContain('!min-h-8');
        expect(getByLabelText('发布动态').parentElement?.parentElement?.className).toContain('px-3');
    });

    it('uses a theme-aware Tabler send control when the icon-only composer can submit', async () => {
        const { container, getByLabelText } = render(
            <ActivityComposer
                hideAvatar
                iconOnlySubmit
                objectId="project-1"
                objectType="project"
                onSubmit={async () => undefined}
                value="可发布动态"
            />,
        );

        await waitFor(() => expect((getByLabelText('发布动态') as HTMLButtonElement).disabled).toBe(false));
        expect(container.querySelector('[aria-label="发布动态"] svg')?.getAttribute('stroke')).toBe('currentColor');
    });

    it('renders uploaded file attachments as removable cards above the input', async () => {
        activityApiMocks.uploadActivityAttachment.mockResolvedValue({
            url: 'https://files.example/spec.pdf',
            storage_object_id: 'storage-1',
            file_name: 'spec.pdf',
            size_bytes: 1536,
            content_type: 'application/pdf',
        });
        const { container, getByLabelText } = render(
            <ActivityComposer objectId="task-1" objectType="task" onSubmit={async () => undefined} />,
        );
        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());

        fireEvent.change(getByLabelText('添加附件'), {
            target: { files: [new File(['specification'], 'spec.pdf', { type: 'application/pdf' })] },
        });

        const cards = await waitFor(() => {
            const list = getByLabelText('已添加附件');
            expect(list.className).toContain('activity-composer__attachments');
            expect(list.textContent).toContain('spec.pdf');
            return list;
        });
        expect(cards.compareDocumentPosition(container.querySelector('.activity-editor')!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);

        fireEvent.click(getByLabelText('移除附件 spec.pdf'));
        await waitFor(() => expect(container.querySelector('[aria-label="已添加附件"]')).toBeNull());
    });

    it('does not loop when existingAttachments is omitted', async () => {
        const error = vi.spyOn(console, 'error').mockImplementation(() => undefined);
        const { container } = render(
            <ActivityComposer compact objectId="task-1" objectType="task" onSubmit={async () => undefined} />,
        );
        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());
        expect(error.mock.calls.flat().join('\n')).not.toMatch(/Maximum update depth/);
        error.mockRestore();
    });

    it('does not loop when parent onChange is recreated every render', async () => {
        const error = vi.spyOn(console, 'error').mockImplementation(() => undefined);

        function UnstableOnChangeParent() {
            return (
                <ActivityComposer
                    compact
                    objectId="task-1"
                    objectType="task"
                    onChange={() => undefined}
                    onSubmit={async () => undefined}
                />
            );
        }

        const { container } = render(<UnstableOnChangeParent />);
        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());
        expect(error.mock.calls.flat().join('\n')).not.toMatch(/Maximum update depth/);
        error.mockRestore();
    });

    it('hides the composer avatar while editing a comment', async () => {
        const { queryByTestId, rerender } = render(
            <ActivityComposer
                compact
                currentUser={{ name: 'Leavy-RD-AI' }}
                objectId="task-1"
                objectType="task"
                onSubmit={async () => undefined}
            />,
        );

        expect(queryByTestId('composer-avatar')).not.toBeNull();

        rerender(
            <ActivityComposer
                compact
                currentUser={{ name: 'Leavy-RD-AI' }}
                editing
                objectId="task-1"
                objectType="task"
                onCancel={() => undefined}
                onSubmit={async () => undefined}
            />,
        );

        expect(queryByTestId('composer-avatar')).toBeNull();
    });

    it('keeps the task progress reply avatar aligned with the reply editor', () => {
        const { getByTestId } = render(
            <ActivityComposer
                compact
                compactVariant="task-progress"
                currentUser={{ name: 'Leavy-RD-AI' }}
                objectId="task-1"
                objectType="task"
                onSubmit={async () => undefined}
            />,
        );

        expect(getByTestId('composer-avatar').className).not.toMatch(/mt-\[/);
    });

    it('renders editorLeading in compact edit composers', async () => {
        const { getByText } = render(
            <ActivityComposer
                compact
                editing
                editorLeading={<div>健康度：进展正常</div>}
                objectId="project-1"
                objectType="project"
                onCancel={() => undefined}
                onSubmit={async () => undefined}
                value="编辑项目进展"
            />,
        );

        expect(getByText('健康度：进展正常')).not.toBeNull();
    });

    it('styles the compact edit composer with a soft gray field and a compact cancel button', async () => {
        const { container, getByLabelText } = render(
            <ActivityComposer
                compact
                editing
                objectId="task-1"
                objectType="task"
                onCancel={() => undefined}
                onSubmit={async () => undefined}
                value="编辑内容"
            />,
        );

        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());
        const editor = container.querySelector('.activity-editor');
        expect(editor?.className).toContain('activity-editor--editing');
        expect(editor?.className).toMatch(/!bg-\[var\(--color-bg-secondary/);
        expect(editor?.className).toContain('!rounded-[12px]');

        const cancel = getByLabelText('取消编辑');
        expect(cancel.className).toContain('!h-[28px]');
        expect(cancel.className).toContain('!w-[28px]');
        expect(cancel.className).toContain('!rounded-[99px]');
        expect(container.querySelector('.activity-composer--thread')?.className).toContain('items-end');
    });

    it('uses the shared concise placeholder for comments and replies', async () => {
        const { container, rerender } = render(
            <ActivityComposer compact objectId="task-1" objectType="task" onSubmit={async () => undefined} />,
        );

        await waitFor(() => expect(container.querySelector('[data-placeholder="支持 / 打开菜单，@ 提及他人"]')).not.toBeNull());

        rerender(<ActivityComposer objectId="task-1" objectType="task" onSubmit={async () => undefined} />);
        await waitFor(() => expect(container.querySelector('[data-placeholder="支持 / 打开菜单，@ 提及他人"]')).not.toBeNull());
    });

    it('allows removing existing attachments while editing', async () => {
        const { getByLabelText, queryByLabelText } = render(
            <ActivityComposer
                existingAttachments={[{
                    id: 'attachment-1',
                    fileName: 'existing.pdf',
                    fileSize: 1536,
                    contentType: 'application/pdf',
                    createdAt: 0,
                }]}
                objectId="task-1"
                objectType="task"
                onSubmit={async () => undefined}
            />,
        );

        expect(getByLabelText('移除附件 existing.pdf')).not.toBeNull();
        fireEvent.click(getByLabelText('移除附件 existing.pdf'));
        expect(queryByLabelText('已添加附件')).toBeNull();
    });

    it('includes retained existing attachments when submitting an edit', async () => {
        const onSubmit = vi.fn().mockResolvedValue(undefined);
        const existing = {
            id: 'attachment-1',
            fileName: 'bugs.xls',
            fileSize: 9,
            contentType: 'application/vnd.ms-excel',
            createdAt: 0,
        };
        const { container, getByLabelText } = render(
            <ActivityComposer
                compact
                editing
                existingAttachments={[existing]}
                objectId="task-1"
                objectType="task"
                onCancel={() => undefined}
                onSubmit={onSubmit}
                value="@Abee 创建bug"
            />,
        );
        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());
        await waitFor(() => {
            expect((getByLabelText('保存编辑') as HTMLButtonElement).disabled).toBe(false);
        });

        fireEvent.click(getByLabelText('保存编辑'));

        await waitFor(() => expect(onSubmit).toHaveBeenCalled());
        expect(onSubmit.mock.calls[0][0].retainedAttachments).toEqual([existing]);
        expect(onSubmit.mock.calls[0][0].retainedAttachmentIds).toEqual(['attachment-1']);
    });

    it('shows an uploading attachment card until the upload completes', async () => {
        const upload = createDeferred<{
            url: string;
            storage_object_id: string;
            file_name: string;
            size_bytes: number;
            content_type: string;
        }>();
        activityApiMocks.uploadActivityAttachment.mockReturnValue(upload.promise);
        const onSubmit = vi.fn().mockResolvedValue(undefined);
        const { container, getByLabelText, queryByLabelText } = render(
            <ActivityComposer objectId="task-1" objectType="task" value="附带文件" onSubmit={onSubmit} />,
        );
        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());

        fireEvent.change(getByLabelText('添加附件'), {
            target: { files: [new File(['specification'], 'spec.pdf', { type: 'application/pdf' })] },
        });

        const uploadingCard = await waitFor(() => getByLabelText('附件上传中 spec.pdf'));
        expect(uploadingCard.getAttribute('aria-busy')).toBe('true');
        expect(uploadingCard.textContent).toContain('上传中');
        expect((getByLabelText('评论') as HTMLButtonElement).disabled).toBe(true);
        fireEvent.keyDown(container.querySelector('.ProseMirror')!, { key: 'Enter', code: 'Enter', ctrlKey: true });
        expect(onSubmit).not.toHaveBeenCalled();
        upload.resolve({
            url: 'https://files.example/spec.pdf',
            storage_object_id: 'storage-1',
            file_name: 'spec.pdf',
            size_bytes: 1536,
            content_type: 'application/pdf',
        });

        await waitFor(() => expect(queryByLabelText('附件上传中 spec.pdf')).toBeNull());
        await waitFor(() => expect(getByLabelText('已添加附件').textContent).toContain('spec.pdf'));
    });

    it('cancels an uploading attachment through the pending card close button', async () => {
        let uploadSignal: AbortSignal | undefined;
        activityApiMocks.uploadActivityAttachment.mockImplementation((_file: File, options: { signal?: AbortSignal }) => {
            uploadSignal = options.signal;
            return new Promise((_resolve, reject) => {
                options.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
            });
        });
        const { container, getByLabelText, queryByLabelText } = render(
            <ActivityComposer objectId="task-1" objectType="task" onSubmit={async () => undefined} />,
        );
        await waitFor(() => expect(container.querySelector('.ProseMirror')).not.toBeNull());

        fireEvent.change(getByLabelText('添加附件'), {
            target: { files: [new File(['specification'], 'spec.pdf', { type: 'application/pdf' })] },
        });
        await waitFor(() => expect(getByLabelText('附件上传中 spec.pdf')).not.toBeNull());

        fireEvent.click(getByLabelText('取消上传附件 spec.pdf'));

        await waitFor(() => expect(uploadSignal?.aborted).toBe(true));
        await waitFor(() => expect(queryByLabelText('附件上传中 spec.pdf')).toBeNull());
        expect(queryByLabelText('已添加附件')).toBeNull();
    });
});
