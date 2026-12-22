import { act, cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import { createRef, useEffect, useRef, useState } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useProjectDetailFieldEdit } from '@/views/project-space/project-manage/detail/useProjectDetailFieldEdit';
import { ProjectDetailOverviewPanel } from '@/views/project-space/project-manage/detail/components/ProjectDetailOverviewPanel';
import { WorkItemExecutionDescriptionPanel } from '@/views/requirement-lifecycle/work-item-execution-v5/WorkItemExecutionDescriptionPanel';
import { BugDescriptionEditor } from '@/views/project-space/bugs/BugDescriptionEditor';
import { RichTextEditor } from './RichTextEditor';
import { sanitizeRichTextHtml } from './richTextHtml';
import { RequirementDescriptionPanelV5 } from '@/views/requirement-lifecycle/RequirementDescriptionPanelV5';
import type { Requirement } from '@/types/requirementWorkflow';

const mocks = vi.hoisted(() => ({ upload: vi.fn(), patchTask: vi.fn(), patchProject: vi.fn(), fetchProject: vi.fn(), renderError: false, editors: [] as any[] }));
vi.mock('antd', () => ({ message: { error: vi.fn() }, App: { useApp: () => ({ message: { success: vi.fn() } }) } }));
vi.mock('@/ui/RightDrawer', () => ({ RightDrawer: () => null }));
vi.mock('@/api/projectMaterialsApi', () => ({ uploadProjectMaterial: mocks.upload }));
vi.mock('@wangeditor/plugin-md', () => ({ default: {} }));
vi.mock('./wangEditorOrderedListMarkdown', () => ({ orderedListMarkdownModule: {} }));
vi.mock('./CompactRichTextToolbar', () => ({ CompactRichTextToolbar: () => null }));
vi.mock('@wangeditor/editor', () => ({
    Boot: { registerModule() {} },
    DomEditor: { getTextarea: () => ({}) },
    SlateElement: { isElement: (node: any) => node.type === 'image' || node.type === 'video' },
    SlateNode: { descendants: (editor: any) => [...editor.images, ...editor.videos].map((node: any, index: number) => [node, [index]]) },
    SlateTransforms: {
        setNodes(editor: any, attrs: any, options: any) { Object.assign([...editor.images, ...editor.videos][options.at[0]], attrs); editor.change(); },
        removeNodes(editor: any, options: any) {
            const node = [...editor.images, ...editor.videos][options.at[0]];
            const collection = node?.type === 'video' ? editor.videos : editor.images;
            collection.splice(collection.indexOf(node), 1); editor.change();
        },
        select() {},
    },
    SlateEditor: { end: () => [0] },
}));
vi.mock('@wangeditor/editor-for-react', () => ({
    Toolbar: () => null,
    Editor: ({ defaultConfig, onCreated, value }: any) => {
        if (mocks.renderError) throw new Error('测试编辑器初始化异常');
        const ref = useRef<any>(null);
        const root = useRef<HTMLDivElement>(null);
        if (!ref.current) {
            const doc = new DOMParser().parseFromString(value, 'text/html');
            ref.current = {
                images: Array.from(doc.images).map((img) => ({ type: 'image', src: img.src, alt: img.alt })),
                videos: Array.from(doc.querySelectorAll('video')).map((video) => ({ type: 'video', src: video.src })),
                text: doc.body.textContent ?? '',
                getHtml() { return `<p>${this.text}</p>` + this.images.map((img: any) => `<p><img src="${img.src}" alt="${img.alt}"></p>`).join('') + this.videos.map((video: any) => `<p><video src="${video.src}" controls="controls"></video></p>`).join(''); },
                isEmpty() { return !this.text && !this.images.length && !this.videos.length; },
                change() { defaultConfig.onChange(this); },
                dangerouslyInsertHtml(html: string) {
                    const doc = new DOMParser().parseFromString(html, 'text/html');
                    const img = doc.images[0];
                    const video = doc.querySelector('video');
                    if (img) this.images.push({ type: 'image', src: img.src, alt: img.alt });
                    if (video) this.videos.push({ type: 'video', src: video.src });
                    this.change();
                },
                getEditableContainer: () => root.current,
                focus() {}, disable() {}, enable() {},
                destroy: vi.fn(), config: defaultConfig,
            };
        }
        useEffect(() => { mocks.editors.push(ref.current); onCreated(ref.current); }, []);
        return <div ref={root} data-testid="editor" onPaste={(event) => defaultConfig.customPaste(ref.current, event)} />;
    },
}));
// 本组保留旧编辑器的上传适配器桩，验证各页面保存生命周期契约。
// 需求页与新引擎的真实集成另见 rich-text-editor/editor.test.tsx。
vi.mock('@/components/rich-text-editor', async () => ({
    ...(await vi.importActual<typeof import('@/components/rich-text-editor')>('@/components/rich-text-editor')),
    RichTextEditor: (await import('./RichTextEditor')).RichTextEditor,
}));
vi.mock('@/views/requirement-lifecycle/RequirementDescriptionAttachments', () => ({ RequirementDescriptionAttachments: () => null }));
vi.mock('@/views/requirement-lifecycle/RequirementDetailV5Layout', () => ({
    RequirementDetailV5Section: ({ children, collapsed, onToggleCollapse, actions }: any) => <section><button onClick={onToggleCollapse}>折叠描述</button>{actions}{!collapsed && children}</section>,
}));
vi.mock('@/api/requirementApi', () => ({
    useAllUsersQuery: () => ({ data: [] }),
    usePatchProjectMutation: () => ({ mutateAsync: mocks.patchProject }),
    fetchProjectDetail: mocks.fetchProject,
    useRequirementArtifactsQuery: () => ({ data: { artifacts: [] } }),
    useUploadRequirementArtifactMutation: () => ({}),
    useDeleteRequirementArtifactMutation: () => ({}),
}));
vi.mock('@/api/workItemsApi', () => ({ usePatchWorkItemMutation: () => ({ mutateAsync: mocks.patchTask, mutate: mocks.patchTask }) }));
vi.mock('@/hooks/useRequirementArtifactContent', () => ({ useRequirementArtifactContent: () => ({}) }));
vi.mock('@/api/activityApi', () => ({ useUpdateActivityTopicMutation: () => ({}), useDeleteActivityTopicMutation: () => ({}) }));
vi.mock('@/components/activity/ActivityComposer', () => ({ ActivityComposer: () => null }));
vi.mock('@/components/activity/activityTimelineShared', () => ({ ActivityContent: () => null }));
vi.mock('@/components/activity/ProjectProgressHealthSelector', () => ({ ProjectProgressHealthSelector: () => null }));
vi.mock('@/components/activity/ProjectProgressHealthStatus', () => ({ ProjectProgressHealthStatus: () => null }));
vi.mock('@/views/project-space/project-manage/detail/components/ProjectDescriptionAttachments', () => ({ ProjectDescriptionAttachments: () => null }));
vi.mock('@/views/project-space/project-manage/detail/components/ProjectDocumentsPanel', () => ({ ProjectDocumentsPanel: () => null }));
vi.mock('@/components/ArtifactPreviewModal', () => ({ ArtifactPreviewModal: () => null }));
function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (error: Error) => void;
    const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
    return { promise, resolve, reject };
}
const result = (url: string) => ({ url, object_key: 'image.png', bucket: 'test', file_name: 'image.png', content_type: 'image/png', size_bytes: 1, checksum: '', storage_object_id: 'image', project_id: '' });
async function paste(view: ReturnType<typeof render>, count = 1) {
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 5)); });
    fireEvent.paste(view.getByTestId('editor'), { clipboardData: { files: Array.from({ length: count }, (_, i) => new File(['x'], `image${i}.png`, { type: 'image/png' })) } });
}
async function pasteVideo(view: ReturnType<typeof render>) {
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 5)); });
    fireEvent.paste(view.getByTestId('editor'), {
        clipboardData: { files: [new File(['video'], 'recording.mp4', { type: 'video/mp4' })] },
    });
}
beforeEach(() => {
    mocks.upload.mockReset(); mocks.editors.length = 0;
    let sequence = 0;
    URL.createObjectURL = vi.fn(() => `blob:https://example.com/${++sequence}`);
    URL.revokeObjectURL = vi.fn();
});
afterEach(cleanup);

it('requirement: outside click returns to preview at once and persists in the background (optimistic)', async () => {
    const saved = deferred<void>();
    const onPatch = vi.fn(() => saved.promise);
    const view = render(<RequirementDescriptionPanelV5 req={{ id: 'req', description: '<p>原描述</p>' } as Requirement} onPatch={onPatch} />);
    fireEvent.click(view.getByRole('button', { name: '编辑需求描述' }));
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 5)); });
    await act(async () => { mocks.editors[0].text = '更新的描述'; mocks.editors[0].change(); });
    fireEvent.mouseDown(document.body);
    await waitFor(() => expect(onPatch).toHaveBeenCalledWith({ description: '<p>更新的描述</p>' }));
    // 乐观更新：不等持久化完成就回到预览，展示新内容并在右上角提示保存中
    await waitFor(() => expect(view.queryByTestId('editor')).toBeNull());
    expect(view.getByText('更新的描述')).toBeTruthy();
    expect(view.getByText('保存中…')).toBeTruthy();
    await act(async () => saved.resolve());
    await waitFor(() => expect(view.getByText('已保存')).toBeTruthy());
});

it('exits unchanged description on outside click without a redundant save', async () => {
    const onPatch = vi.fn(async () => undefined);
    const view = render(<RequirementDescriptionPanelV5 req={{ id: 'req', description: '<p>原描述</p>' } as Requirement} onPatch={onPatch} />);
    fireEvent.click(view.getByRole('button', { name: '编辑需求描述' }));
    fireEvent.mouseDown(document.body);
    await waitFor(() => expect(view.queryByTestId('editor')).toBeNull());
    expect(onPatch).not.toHaveBeenCalled();
});

it('keeps requirement editing until uploads finish, then saves only the final URL once', async () => {
    const upload = deferred<ReturnType<typeof result>>();
    const saved = deferred<void>();
    mocks.upload.mockReturnValue(upload.promise);
    const onPatch = vi.fn((_patch: unknown) => saved.promise);
    const view = render(<RequirementDescriptionPanelV5 req={{ id: 'req', description: '<p>原描述</p>' } as Requirement} onPatch={onPatch} />);
    fireEvent.click(view.getByText('原描述'));
    await paste(view);
    fireEvent.mouseDown(document.body); fireEvent.mouseDown(document.body);
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 10)); });
    expect(onPatch).not.toHaveBeenCalled();
    expect(view.queryByTestId('editor')).not.toBeNull();
    await act(async () => upload.resolve(result('https://example.com/final.png')));
    await waitFor(() => expect(onPatch).toHaveBeenCalledTimes(1));
    expect(onPatch.mock.calls[0][0]).toEqual({ description: expect.stringContaining('https://example.com/final.png') });
    expect(JSON.stringify(onPatch.mock.calls)).not.toContain('blob:');
    // 上传完成后才提交草稿；持久化在后台进行，已回到预览
    await waitFor(() => expect(view.queryByTestId('editor')).toBeNull());
    await act(async () => saved.resolve());
});

it('waits for every image and keeps failed uploads for retry', async () => {
    const first = deferred<ReturnType<typeof result>>(); const second = deferred<ReturnType<typeof result>>();
    mocks.upload.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const ref = createRef<any>();
    const view = render(<RichTextEditor {...{ ref }} value="<p>原描述</p>" />);
    await paste(view, 2);
    const outcome = ref.current.getHtmlAfterUploads().catch((err: Error) => err);
    await act(async () => first.resolve(result('https://example.com/first.png')));
    await act(async () => second.reject(new Error('网络错误')));
    expect(await outcome).toBeInstanceOf(Error);
    mocks.upload.mockResolvedValueOnce(result('https://example.com/second.png'));
    fireEvent.click(view.getByRole('button', { name: /重试/ }));
    let html = '';
    await act(async () => { html = await ref.current.getHtmlAfterUploads(); });
    expect(html).toContain('first.png'); expect(html).toContain('second.png'); expect(html).not.toContain('blob:');
});

it('aborts and revokes blob URLs on unmount without updating a destroyed editor', async () => {
    const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValue(upload.promise);
    const changed = vi.fn(); const view = render(<RichTextEditor onChange={changed} />);
    await paste(view);
    const options = mocks.upload.mock.calls[0][1];
    view.unmount(); changed.mockClear();
    expect(options.signal.aborted).toBe(true);
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:https://example.com/1');
    await act(async () => upload.resolve(result('https://example.com/late.png')));
    expect(changed).not.toHaveBeenCalled();
});

for (const entity of ['requirement', 'bug', 'project', 'task'] as const) {
    const renderDescription = (onPatch: (patch: any) => Promise<unknown>) => entity === 'requirement'
        ? render(<RequirementDescriptionPanelV5 req={{ id: 'req', description: '<p>原描述</p>' } as Requirement} onPatch={onPatch} />)
        : entity === 'bug' ? render(<BugDescriptionEditor html="<p>原描述</p>" onPatch={onPatch} />)
        : entity === 'project' ? render(<ProjectDetailOverviewPanel projectForDisplay={{ id: 'project', description: '<p>原描述</p>' } as any} canEditProjectFields onSaveDescription={html => onPatch({ description: html })} />)
        : (() => {
            mocks.patchTask.mockImplementation(({ patch }: any) => onPatch(patch));
            return render(<WorkItemExecutionDescriptionPanel requirement={{ id: 'req' } as Requirement} workItem={{ id: 'task', description: '<p>原描述</p>' } as any} requirementNodeId="node" />);
        })();

    it(`${entity}: outside click waits for upload, then returns to preview and persists in the background`, async () => {
        const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValue(upload.promise);
        const saved = deferred<void>(); const onPatch = vi.fn((_patch: any) => saved.promise);
        const view = renderDescription(onPatch);
        fireEvent.click(view.getByText('原描述')); await paste(view);
        fireEvent.mouseDown(document.body); fireEvent.focusIn(document.body);
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)); });
        expect(onPatch).not.toHaveBeenCalled();
        expect(view.queryByTestId('editor')).not.toBeNull();
        await act(async () => upload.resolve(result('https://example.com/final.png')));
        await waitFor(() => expect(onPatch).toHaveBeenCalledTimes(1));
        expect(onPatch.mock.calls[0][0].description).toContain('https://example.com/final.png');
        expect(onPatch.mock.calls[0][0].description).not.toContain('blob:');
        // 所有详情描述统一乐观保存：上传完成即回到预览，后台持久化
        await waitFor(() => expect(view.queryByTestId('editor')).toBeNull());
        expect(view.getByText('保存中…')).toBeTruthy();
        await act(async () => saved.resolve());
        await waitFor(() => expect(view.getByText('已保存')).toBeTruthy());
    });

    if (entity !== 'bug') it(`${entity}: collapse waits for upload, then persists in the background`, async () => {
        const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValue(upload.promise);
        const saved = deferred<void>(); const onPatch = vi.fn((_patch: any) => saved.promise);
        const view = renderDescription(onPatch);
        fireEvent.click(view.getByText('原描述')); await paste(view);
        fireEvent.click(view.getByRole('button', { name: '折叠描述' }));
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 300)); });
        expect(view.queryByTestId('editor')).not.toBeNull(); expect(onPatch).not.toHaveBeenCalled();
        await act(async () => upload.resolve(result('https://example.com/final.png')));
        await waitFor(() => expect(onPatch).toHaveBeenCalledTimes(1));
        await waitFor(() => expect(view.queryByTestId('editor')).toBeNull());
        await act(async () => saved.resolve());
    });

    it(`${entity}: upload failure never saves a blob; retry then exit saves a persistent image`, async () => {
        const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValueOnce(upload.promise);
        const onPatch = vi.fn(async (_patch: any) => undefined);
        const view = renderDescription(onPatch);
        fireEvent.click(view.getByText('原描述')); await paste(view);
        fireEvent.mouseDown(document.body);
        await act(async () => { await new Promise((resolve) => setTimeout(resolve, 10)); });
        expect(onPatch).not.toHaveBeenCalled();
        await act(async () => upload.reject(new Error('网络错误')));
        await waitFor(() => expect(view.getByText(/image0.png 上传失败/)).toBeTruthy());
        expect(onPatch).not.toHaveBeenCalled(); expect(view.queryByTestId('editor')).not.toBeNull();
        mocks.upload.mockResolvedValueOnce(result('https://example.com/retried.png'));
        fireEvent.click(view.getByRole('button', { name: '重试' }));
        await waitFor(() => expect(mocks.upload).toHaveBeenCalledTimes(2));
        fireEvent.mouseDown(document.body);
        await waitFor(() => expect(view.queryByTestId('editor')).toBeNull());
        expect(onPatch).toHaveBeenCalledTimes(1);
        expect(onPatch.mock.calls[0][0].description).toContain('https://example.com/retried.png');
        expect(onPatch.mock.calls[0][0].description).not.toContain('blob:');
    });

    it(`${entity}: failed description save preserves editor and supports retry`, async () => {
        mocks.upload.mockResolvedValue(result('https://example.com/final.png'));
        const onPatch = vi.fn().mockRejectedValueOnce(new Error('保存服务不可用')).mockResolvedValueOnce(undefined);
        const view = renderDescription(onPatch);
        fireEvent.click(view.getByText('原描述')); await paste(view);
        fireEvent.mouseDown(document.body);
        await waitFor(() => expect(view.getByText(/保存服务不可用/)).toBeTruthy());
        // 乐观保存失败：已回到预览并保留新内容，右上角给出重试
        expect(view.queryByTestId('editor')).toBeNull();
        expect(view.getByRole('button', { name: '放弃修改' })).toBeTruthy();
        fireEvent.click(view.getByRole('button', { name: '重试' }));
        await waitFor(() => expect(view.getByText('已保存')).toBeTruthy());
        expect(onPatch).toHaveBeenCalledTimes(2);
        expect(onPatch.mock.calls[1][0].description).toContain('https://example.com/final.png');
    });
}

it('requirement collapse waits for upload before unmounting the editor', async () => {
    const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValue(upload.promise);
    const onPatch = vi.fn(async (_patch: any) => undefined);
    const view = render(<RequirementDescriptionPanelV5 req={{ id: 'req', description: '<p>原描述</p>' } as Requirement} onPatch={onPatch} />);
    fireEvent.click(view.getByText('原描述')); await paste(view);
    fireEvent.click(view.getByRole('button', { name: '折叠描述' }));
    expect(view.queryByTestId('editor')).not.toBeNull(); expect(onPatch).not.toHaveBeenCalled();
    await act(async () => upload.resolve(result('https://example.com/final.png')));
    await waitFor(() => expect(view.queryByTestId('editor')).toBeNull());
    expect(onPatch).toHaveBeenCalledTimes(1);
});

it('removed pending images do not reappear when their uploads complete', async () => {
    const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValue(upload.promise);
    const ref = createRef<any>(); const view = render(<RichTextEditor ref={ref} value="<p>保留文字</p>" />);
    await paste(view);
    act(() => { mocks.editors[0].images = []; mocks.editors[0].change(); });
    expect(mocks.upload.mock.calls[0][1].signal.aborted).toBe(true);
    await act(async () => upload.resolve(result('https://example.com/deleted.png')));
    expect(await ref.current.getHtmlAfterUploads()).toBe('<p>保留文字</p>');
});

it('toolbar uploads use the same waiting and persistence rules', async () => {
    const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValue(upload.promise);
    const ref = createRef<any>(); const view = render(<RichTextEditor ref={ref} />);
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 5)); });
    const editor = mocks.editors[0];
    act(() => editor.config.MENU_CONF.uploadImage.customUpload(new File(['x'], 'toolbar.png', { type: 'image/png' }), (url: string, alt: string) => editor.dangerouslyInsertHtml(`<p><img src="${url}" alt="${alt}"></p>`)));
    const html = ref.current.getHtmlAfterUploads();
    await act(async () => upload.resolve(result('https://example.com/toolbar.png')));
    expect(await html).toContain('https://example.com/toolbar.png');
    view.unmount();
});

it('pastes video files through the project-material upload and serializes a playable video node', async () => {
    const pending = deferred<ReturnType<typeof result>>();
    mocks.upload.mockReturnValue(pending.promise);
    const ref = createRef<any>();
    const view = render(<RichTextEditor ref={ref} />);
    await pasteVideo(view);

    expect(mocks.upload).toHaveBeenCalledWith(expect.objectContaining({ name: 'recording.mp4', type: 'video/mp4' }), expect.any(Object));
    const html = ref.current.getHtmlAfterUploads();
    await act(async () => pending.resolve(result('https://example.com/recording.mp4')));
    await expect(html).resolves.toContain('<video src="https://example.com/recording.mp4" controls="controls"></video>');
    view.unmount();
});

it('keeps playable video markup in sanitized rich text', () => {
    const html = sanitizeRichTextHtml('<video src="https://example.com/recording.mp4" controls preload="metadata" playsinline></video>');
    expect(html).toContain('<video');
    expect(html).toContain('src="https://example.com/recording.mp4"');
    expect(html).toContain('controls=""');
    expect(html).toContain('preload="metadata"');
});

it('Bug collapse/save handle waits for upload, then persists in the background', async () => {
    const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValue(upload.promise);
    const persisted = deferred<void>(); const onPatch = vi.fn((_patch: any) => persisted.promise);
    const ref = createRef<any>();
    const view = render(<BugDescriptionEditor ref={ref} html="<p>原描述</p>" onPatch={onPatch} />);
    fireEvent.click(view.getByText('原描述')); await paste(view);
    let first!: Promise<boolean>; let repeated!: Promise<boolean>;
    act(() => { first = ref.current.save(); repeated = ref.current.save(); });
    expect(first).toBe(repeated); expect(onPatch).not.toHaveBeenCalled();
    await act(async () => upload.resolve(result('https://example.com/bug.png')));
    await waitFor(() => expect(onPatch).toHaveBeenCalledTimes(1));
    expect(await first).toBe(true);
    expect(view.queryByTestId('editor')).toBeNull();
    expect(onPatch.mock.calls[0][0].description).toContain('https://example.com/bug.png');
    await act(async () => persisted.resolve());
    await waitFor(() => expect(view.getByText('已保存')).toBeTruthy());
});

it('removing a failed image allows saving the remaining text', async () => {
    mocks.upload.mockRejectedValueOnce(new Error('失败'));
    const ref = createRef<any>(); const view = render(<RichTextEditor ref={ref} value="<p>保留文字</p>" />);
    await paste(view);
    await waitFor(() => expect(view.getByRole('button', { name: '移除' })).toBeTruthy());
    fireEvent.click(view.getByRole('button', { name: '移除' }));
    expect(await ref.current.getHtmlAfterUploads()).toBe('<p>保留文字</p>');
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:https://example.com/1');
});

it('warns on browser unload while upload is pending, and stops warning after success', async () => {
    const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValue(upload.promise);
    const view = render(<RichTextEditor />); await paste(view);
    const pending = new Event('beforeunload', { cancelable: true }); window.dispatchEvent(pending);
    expect(pending.defaultPrevented).toBe(true);
    await act(async () => upload.resolve(result('https://example.com/final.png')));
    const done = new Event('beforeunload', { cancelable: true }); window.dispatchEvent(done);
    expect(done.defaultPrevented).toBe(false);
});


it('project real save callback returns to preview, keeps the draft when saving fails and allows retry', async () => {
    const original = { id: 'project', description: '<p>原描述</p>' } as any;
    const pending = deferred<void>();
    mocks.upload.mockResolvedValue(result('https://example.com/final.png'));
    mocks.patchProject.mockReset().mockImplementationOnce(() => pending.promise).mockResolvedValueOnce(undefined);
    mocks.fetchProject.mockResolvedValue({ ...original, description: '<p><img src="https://example.com/final.png"></p>' });
    function ProjectPage() {
        const [project, setProject] = useState(original);
        const { handleSaveProjectDescription } = useProjectDetailFieldEdit({
            projectForDisplay: project, effectiveProjectId: project.id, setOptimisticProject: setProject,
            businessLineOptions: [], detailForm: { setFieldsValue: vi.fn() } as any,
        });
        return <ProjectDetailOverviewPanel projectForDisplay={project} canEditProjectFields onSaveDescription={handleSaveProjectDescription} />;
    }
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = render(<QueryClientProvider client={client}><ProjectPage /></QueryClientProvider>);
    fireEvent.click(view.getByText('原描述')); await paste(view); fireEvent.mouseDown(document.body);
    await waitFor(() => expect(mocks.patchProject).toHaveBeenCalledTimes(1));
    expect(view.queryByTestId('editor')).toBeNull();
    await act(async () => pending.reject(new Error('项目保存失败')));
    await waitFor(() => expect(view.getByText(/项目保存失败/)).toBeTruthy());
    // 失败后页面回滚到旧值，预览仍保留未保存的新内容
    expect(view.container.innerHTML).toContain('https://example.com/final.png');
    fireEvent.click(view.getByRole('button', { name: '重试' }));
    await waitFor(() => expect(view.getByText('已保存')).toBeTruthy());
    expect(mocks.patchProject).toHaveBeenCalledTimes(2);
    expect(JSON.stringify(mocks.patchProject.mock.calls)).not.toContain('blob:');
    client.clear();
});


for (const entity of ['project', 'task'] as const) {
    it(`${entity}: a background detail refresh does not discard an in-flight image`, async () => {
        const upload = deferred<ReturnType<typeof result>>(); mocks.upload.mockReturnValue(upload.promise);
        const save = vi.fn(async (_patch: any) => undefined);
        mocks.patchTask.mockImplementation(({ patch }: any) => save(patch));
        const page = (description: string) => entity === 'project'
            ? <ProjectDetailOverviewPanel projectForDisplay={{ id: 'project', description } as any} canEditProjectFields onSaveDescription={html => save({ description: html })} />
            : <WorkItemExecutionDescriptionPanel requirement={{ id: 'req' } as Requirement} workItem={{ id: 'task', description } as any} requirementNodeId="node" />;
        const view = render(page('<p>原描述</p>'));
        fireEvent.click(view.getByText('原描述')); await paste(view);
        view.rerender(page('<p>服务端刷新</p>'));
        expect(view.queryByTestId('editor')).not.toBeNull();
        expect(mocks.upload.mock.calls[0][1].signal.aborted).toBe(false);
        fireEvent.mouseDown(document.body);
        await act(async () => upload.resolve(result('https://example.com/final.png')));
        await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
        expect(save.mock.calls[0][0].description).toContain('https://example.com/final.png');
        expect(save.mock.calls[0][0].description).toContain('原描述');
    });
}

it('isolates initialization failure, blocks save, retries and exits without losing the original', async () => {
    const ref = createRef<any>();
    const changed = vi.fn();
    mocks.renderError = true;
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    const warning = vi.spyOn(console, 'warn').mockImplementation(() => {});
    try {
        const outside = vi.fn();
        const cancel = vi.fn();
        const view = render(<div><button onClick={outside}>页面其他操作</button><RichTextEditor ref={ref} value="<p>原内容</p>" onChange={changed} onCancel={cancel} /></div>);
        expect((await view.findByRole('alert')).textContent).toContain('内容已保留');
        fireEvent.click(view.getByText('页面其他操作'));
        expect(outside).toHaveBeenCalledOnce();
        await expect(ref.current.getHtmlAfterUploads()).rejects.toThrow('编辑器异常');
        expect(changed).not.toHaveBeenCalled();
        fireEvent.click(view.getByText('退出编辑'));
        expect(cancel).toHaveBeenCalledOnce();
        expect(view.queryByText('退出编辑')).toBeNull();
        expect(view.getByText('原内容')).not.toBeNull();
        mocks.renderError = false;
        fireEvent.click(view.getByText('重试编辑'));
        await waitFor(() => expect(view.queryByTestId('editor')).not.toBeNull());
        expect(await ref.current.getHtmlAfterUploads()).toBe('<p>原内容</p>');
    } finally { mocks.renderError = false; errorLog.mockRestore(); warning.mockRestore(); }
});

it('hides 退出编辑 when the caller cannot leave editing', async () => {
    mocks.renderError = true;
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    const warning = vi.spyOn(console, 'warn').mockImplementation(() => {});
    try {
        const view = render(<RichTextEditor value="<p>原内容</p>" />);
        await view.findByRole('alert');
        expect(view.queryByText('退出编辑')).toBeNull();
        expect(view.getByText('重试编辑')).not.toBeNull();
    } finally { mocks.renderError = false; errorLog.mockRestore(); warning.mockRestore(); }
});

it('requirement description: 退出编辑 after an editor failure returns to the saved description without saving', async () => {
    const onPatch = vi.fn(async () => undefined);
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    const warning = vi.spyOn(console, 'warn').mockImplementation(() => {});
    try {
        const view = render(<RequirementDescriptionPanelV5 req={{ id: 'req', description: '<p>原描述</p>' } as Requirement} onPatch={onPatch} />);
        mocks.renderError = true;
        fireEvent.click(view.getByRole('button', { name: '编辑需求描述' }));
        await view.findByRole('alert');
        fireEvent.click(view.getByText('退出编辑'));
        await waitFor(() => expect(view.queryByRole('alert')).toBeNull());
        expect(view.getByRole('button', { name: '编辑需求描述' })).not.toBeNull();
        expect(view.getByText('原描述')).not.toBeNull();
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)); });
        expect(onPatch).not.toHaveBeenCalled();
    } finally { mocks.renderError = false; errorLog.mockRestore(); warning.mockRestore(); }
});

it('isolates later rendering failure and retries the latest draft', async () => {
    const ref = createRef<any>();
    const view = render(<RichTextEditor ref={ref} value="<p>原内容</p>" />);
    await waitFor(() => expect(mocks.editors.length).toBeGreaterThan(0));
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)); });
    const editor = mocks.editors[mocks.editors.length - 1];
    act(() => { editor.text = '最新草稿'; editor.change(); });
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    const warning = vi.spyOn(console, 'warn').mockImplementation(() => {});
    try {
        mocks.renderError = true;
        view.rerender(<RichTextEditor ref={ref} value="<p>原内容</p>" disabled />);
        expect(await view.findByText('最新草稿')).not.toBeNull();
        await expect(ref.current.getHtmlAfterUploads()).rejects.toThrow('编辑器异常');
        mocks.renderError = false;
        fireEvent.click(view.getByText('重试编辑'));
        await waitFor(() => expect(view.queryByTestId('editor')).not.toBeNull());
        expect(await ref.current.getHtmlAfterUploads()).toBe('<p>最新草稿</p>');
    } finally { mocks.renderError = false; errorLog.mockRestore(); warning.mockRestore(); }
});

it('handles paste and serialization exceptions locally without publishing empty content', async () => {
    const changed = vi.fn();
    const ref = createRef<any>();
    const view = render(<RichTextEditor ref={ref} value="<p>保留文字</p>" onChange={changed} />);
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)); });
    const editor = mocks.editors[mocks.editors.length - 1];
    editor.dangerouslyInsertHtml = () => { throw new Error('插入异常'); };
    fireEvent.paste(view.getByTestId('editor'), { clipboardData: { files: [], getData: (type: string) => type === 'text/plain' ? '# 标题' : '' } });
    expect((await view.findByRole('alert')).textContent).toContain('内容已保留');
    expect(view.getByText('保留文字')).not.toBeNull();
    expect(changed).not.toHaveBeenCalled();
    await expect(ref.current.getHtmlAfterUploads()).rejects.toThrow('编辑器异常');
    fireEvent.click(view.getByText('重试编辑'));
    await waitFor(() => expect(view.queryByTestId('editor')).not.toBeNull());
    mocks.editors[mocks.editors.length - 1].getHtml = () => { throw new Error('序列化异常'); };
    await act(async () => { await expect(ref.current.getHtmlAfterUploads()).rejects.toThrow('编辑器异常'); });
    expect(view.getByRole('alert').textContent).toContain('内容已保留');
    expect(changed).not.toHaveBeenCalled();
});

it('keeps pending image Files through editor failure and retries the upload after recovery', async () => {
    const first = deferred<{ url: string }>();
    mocks.upload.mockReturnValueOnce(first.promise).mockResolvedValue({ url: 'https://example.com/recovered.png' });
    const ref = createRef<any>();
    const view = render(<RichTextEditor ref={ref} value="<p>保留文字</p>" />);
    await paste(view);
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    const warning = vi.spyOn(console, 'warn').mockImplementation(() => {});
    try {
        mocks.renderError = true;
        view.rerender(<RichTextEditor ref={ref} value="<p>保留文字</p>" disabled />);
        await view.findByRole('alert');
        expect(URL.revokeObjectURL).not.toHaveBeenCalled();
        mocks.renderError = false;
        fireEvent.click(view.getByText('重试编辑'));
        await waitFor(() => expect(mocks.upload).toHaveBeenCalledTimes(2));
        // A late result from the pre-recovery attempt must not overwrite the retry.
        await act(async () => first.resolve({ url: 'https://example.com/stale.png' }));
        const html = await ref.current.getHtmlAfterUploads();
        expect(html).toContain('recovered.png');
        expect(html).not.toContain('stale.png');
        expect(html).toContain('保留文字');
    } finally { mocks.renderError = false; errorLog.mockRestore(); warning.mockRestore(); }
});
