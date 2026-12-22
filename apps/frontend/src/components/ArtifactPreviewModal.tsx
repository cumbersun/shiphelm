import { ConcentricRing as Loading } from '@/ui/ConcentricRing';
import { lazy, Suspense, useEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from 'react';
import { Button, Modal, showNotification } from '@gate/gate-ui';
import { ArtifactPreviewBody } from '@/components/ArtifactPreviewBody';
import type { RichTextEditorHandle } from '@/components/rich-text-editor';
import {
    downloadArtifactPreviewFile,
    getArtifactPreviewKind,
    type ArtifactPreviewSource,
} from '@/utils/artifactMarkdown';
import { IconCloudDownload, IconDeviceFloppy, IconMaximize, IconMinimize, IconPencil, IconRefresh } from '@/ui/icons';
import { PreviewCloseButton } from '@/ui/PreviewCloseButton';
import { usePreviewTransition } from '@/ui/usePreviewTransition';
import { showErrorToast } from '@/utils/errorToast';

const RichTextEditor = lazy(async () => {
    const mod = await import('@/components/rich-text-editor');
    return { default: mod.RichTextEditor };
});

/** 需求详情抽屉 zIndex=1000，预览需在其之上 */
export const ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX = 1100;
/** 非全屏预览固定宽度 */
export const ARTIFACT_PREVIEW_MODAL_WIDTH = 960;

export interface ArtifactPreviewModalProps {
    open: boolean;
    fileName: string;
    body: string;
    onClose: () => void;
    /** 受限附件下载由调用方重新鉴权并读取，避免使用预览缓存。 */
    onDownload?: () => Promise<void> | void;
    previewSource?: ArtifactPreviewSource;
    format?: string;
    mimeType?: string;
    loading?: boolean;
    loadingContent?: ReactNode;
    error?: string;
    onRetry?: () => void;
    canEditContent?: boolean;
    editButtonInHeader?: boolean;
    stayOpenAfterSave?: boolean;
    renderEditor?: (props: { value: string; onChange: (value: string) => void; disabled: boolean }) => ReactNode;
    prepareSave?: (body: string) => Promise<string>;
    /** 打开后在内容加载完成时直接进入编辑态（编辑入口） */
    startInEditMode?: boolean;
    saving?: boolean;
    onSave?: (body: string) => Promise<void> | void;
    projectId?: string | null;
    zIndex?: number;
    closeOnClickOutside?: boolean;
    /** Optional host shared with a parent dialog's scroll-lock allowlist. */
    portalTarget?: HTMLElement;
}

type UnsavedConfirmAction = 'close' | 'discard';

function buildPreviewModalContentStyle(fullscreen: boolean, tall = false): CSSProperties {
    // content 做成纵向 flex 容器：header / footer 各自占实际高度，body 吃掉剩余空间。
    // 写死 body 高度对不齐——文件名换行、编辑态多出的按钮都会改变 header / footer 高度。
    const shared: CSSProperties = { display: 'flex', flexDirection: 'column' };
    if (fullscreen) {
        return {
            ...shared,
            width: '100vw',
            maxWidth: '100vw',
            height: '100vh',
            maxHeight: '100vh',
            flex: '0 0 auto',
            borderRadius: 0,
        };
    }
    return {
        ...shared,
        width: ARTIFACT_PREVIEW_MODAL_WIDTH,
        maxWidth: `min(${ARTIFACT_PREVIEW_MODAL_WIDTH}px, calc(100vw - 32px))`,
        // 上下各留 30px；Markdown 长文固定撑满该高度，正文在弹窗内滚动。
        ...(tall ? { height: 'calc(100vh - 60px)' } : null),
        maxHeight: 'calc(100vh - 60px)',
        flex: `0 0 ${ARTIFACT_PREVIEW_MODAL_WIDTH}px`,
        borderRadius: 12,
    };
}

/**
 * 产出文件预览：Gate UI Modal 展示 Markdown 安全渲染或纯文本。
 */
export function ArtifactPreviewModal({
    open,
    fileName,
    body,
    onClose,
    previewSource,
    onDownload,
    format,
    mimeType,
    loading = false,
    loadingContent,
    error,
    onRetry,
    canEditContent = false,
    editButtonInHeader = false,
    stayOpenAfterSave = false,
    renderEditor,
    prepareSave,
    startInEditMode = false,
    saving = false,
    onSave,
    projectId,
    zIndex,
    closeOnClickOutside = false,
    portalTarget,
}: ArtifactPreviewModalProps) {
    const previewTransition = usePreviewTransition(open, onClose, fileName);
    const [preparingSave, setPreparingSave] = useState(false);
    const saveLock = useRef(false);
    saving = saving || preparingSave;
    const [downloading, setDownloading] = useState(false);
    const [fullscreen, setFullscreen] = useState(false);
    const [editing, setEditing] = useState(false);
    const [baseline, setBaseline] = useState(body);
    const [draft, setDraft] = useState(body);
    const [unsavedConfirmAction, setUnsavedConfirmAction] = useState<UnsavedConfirmAction | null>(null);
    const richTextEditorRef = useRef<RichTextEditorHandle | null>(null);
    const editable = canEditContent && Boolean(onSave);
    const previewKind = getArtifactPreviewKind(fileName, { previewSource, format, mimeType });
    const isMarkdown = previewKind === 'markdown';
    const isHtml = previewKind === 'html';
    const dirty = draft !== baseline;
    const activeBody = editable ? draft : body;
    const downloadBody = editing ? baseline : activeBody;
    const downloadDisabled = loading || downloading || (!onDownload && (Boolean(error) || (previewKind === 'unsupported' && downloadBody.trim().length === 0)));
    const confirmZIndex = (zIndex ?? ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX) + 1;
    const editEntryMode = startInEditMode && editable;

    // Markdown 正文需等行内图片上传完成后再读取。
    const getDraftBody = async () => isMarkdown
        ? await richTextEditorRef.current?.getHtmlAfterUploads() ?? draft
        : draft;

    useEffect(() => {
        if (!open) {
            setFullscreen(false);
            setEditing(false);
            setUnsavedConfirmAction(null);
        }
    }, [open]);

    useEffect(() => {
        setBaseline(body);
        setDraft(body);
        if (!startInEditMode) {
            setEditing(false);
        }
    }, [body, fileName, startInEditMode]);

    useEffect(() => {
        if (!open || !editEntryMode || loading) return;
        setEditing(true);
    }, [open, editEntryMode, loading, fileName]);

    const requestClose = () => {
        if (editing && dirty) {
            setUnsavedConfirmAction('close');
            return;
        }
        previewTransition.close();
    };

    const handleDiscard = () => {
        if (editEntryMode) {
            if (dirty) {
                setUnsavedConfirmAction('close');
                return;
            }
            previewTransition.close();
            return;
        }
        if (!dirty) {
            setEditing(false);
            return;
        }
        setUnsavedConfirmAction('discard');
    };

    const handleConfirmUnsaved = () => {
        if (unsavedConfirmAction === 'close') {
            setUnsavedConfirmAction(null);
            previewTransition.close();
            return;
        }
        if (unsavedConfirmAction === 'discard') {
            setDraft(baseline);
            setEditing(false);
            setUnsavedConfirmAction(null);
        }
    };

    const handleSave = async () => {
        if (!editable || !onSave || saving || saveLock.current) return;
        saveLock.current = true; setPreparingSave(true);
        try {
            let currentDraft = await getDraftBody();
            if (currentDraft === baseline) return;
            if (prepareSave) currentDraft = await prepareSave(currentDraft);
            await onSave(currentDraft);
            setDraft(currentDraft);
            setBaseline(currentDraft);
            if (editEntryMode && !stayOpenAfterSave) {
                previewTransition.close();
            } else {
                setEditing(false);
            }
            showNotification({ type: 'success', message: '文档已保存' });
        } catch (error) {
            showErrorToast(error, '文档保存失败');
        } finally { saveLock.current = false; setPreparingSave(false); }
    };

    const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement | HTMLDivElement>) => {
        if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
            event.preventDefault();
            void handleSave();
        }
    };

    // HTML 沿用原有弹窗高度，iframe 填满正文可用空间，不用最小高度撑出第二层滚动条。
    const previewContentStyle = buildPreviewModalContentStyle(fullscreen, isMarkdown);
    const loadingHeightClass = 'h-full min-h-0';
    const headerActions = (
        <div className="flex shrink-0 items-center gap-1.5">
            {editable && editButtonInHeader && !editing && <Button type="secondary" size="xs" h={28} radius={99} leftSection={<IconPencil size={16} />} disabled={loading || Boolean(error)} aria-label="编辑文档" onClick={() => setEditing(true)}>编辑</Button>}
            <Button
                type="secondary"
                size="xs"
                h={28}
                radius={99}
                leftSection={<IconCloudDownload size={16} stroke={1.5} aria-hidden />}
                loading={downloading}
                disabled={downloadDisabled}
                aria-label="下载文件"
                onClick={async () => {
                    setDownloading(true);
                    try {
                        if (onDownload) await onDownload();
                        else downloadArtifactPreviewFile(fileName, downloadBody, mimeType, format);
                    } catch (error) { showErrorToast(error, '文件下载失败，请重试'); }
                    finally { setDownloading(false); }
                }}
            >
                下载
            </Button>
            <Button
                type="secondary"
                size="xs"
                h={28}
                radius={99}
                leftSection={fullscreen ? <IconMinimize size={16} stroke={1.5} aria-hidden /> : <IconMaximize size={16} stroke={1.5} aria-hidden />}
                aria-label={fullscreen ? '退出全屏' : '全屏预览'}
                onClick={() => setFullscreen((current) => !current)}
            >
                {fullscreen ? '退出' : '全屏'}
            </Button>
        </div>
    );

    return (
        <>
            <Modal
                opened={previewTransition.opened}
                classNames={{
                    ...previewTransition.classNames,
                    // 用独立 class 管理间距，避免全屏切换/热更新时 padding 简写残留。
                    body: fullscreen && isHtml ? '!p-0' : '!pt-0',
                }}
                {...{ transitionProps: previewTransition.transitionProps }}
                onClose={requestClose}
                onKeyDown={(event) => {
                    if (event.key !== 'Escape' || event.defaultPrevented) return;
                    event.preventDefault();
                    event.stopPropagation();
                    if (!saving) requestClose();
                }}
                type="lg"
                withHeader={false}
                withCloseButton={false}
                zIndex={zIndex}
                // Gate forwards these Mantine portal options but omits them from its public type.
                {...(portalTarget ? { portalProps: { target: portalTarget } } : {})}
                // QC 实测（2026-08-31）：预览打开后，Abee 浮窗能点链接、能拖动，唯独滚不动对话历史。
                // 根因是 gate-ui Modal 底层 Mantine 默认启用 react-remove-scroll（removeScrollLock
                // 默认 false → 锁定生效，实测表现为 body 被加上 data-scroll-locked + overflow:hidden）。
                // 该库只放行 Modal 子树内的滚动、拦截子树外的一切滚动，而 Abee 浮窗是独立的 <aside>，
                // 不在 Modal 子树内，于是滚轮被吞——但它不拦点击，所以「能点不能滚」。
                // 关掉锁定的代价是预览打开时背景页仍可滚动；相比「边看文档边问 Abee」这个核心场景，
                // 这个取舍是划算的（产品侧 2026-08-31 拍板：兑现承诺，让预览下的 Abee 真正可用）。
                removeScrollLock
                closeOnClickOutside={closeOnClickOutside && !saving}
                closeOnEscape={!saving}
                style={{
                    '--gui-modal-size': fullscreen ? '100vw' : `${ARTIFACT_PREVIEW_MODAL_WIDTH}px`,
                    // 保持紧凑标题栏，操作与关闭按钮在同一行居中。
                    '--gui-modal-header-pt': '20px',
                    '--gui-modal-header-pb': '12px',
                } as CSSProperties}
                styles={{
                    content: previewContentStyle,
                    // 全屏铺满整个页面，外层留白会在四周露出一圈遮罩
                    inner: fullscreen ? { padding: 0 } : undefined,
                    body: {
                        flex: '1 1 auto',
                        minHeight: 0,
                        height: fullscreen || isMarkdown ? undefined : (isHtml ? 'calc(100vh - 204px)' : 'min(62vh, 560px)'),
                        // HTML 只在 iframe 内滚动，外层滚动条不再改变 iframe 的可用宽度。
                        overflow: isHtml && !editing ? 'hidden' : undefined,
                        overflowY: isHtml && !editing ? 'hidden' : 'auto',
                    },
                }}
            >
                <Modal.Header className="flex w-full items-center gap-3 !px-8">
                    <h2
                        className="m-0 min-w-0 flex-1 truncate text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]"
                        title={fileName}
                    >
                        {fileName}
                    </h2>
                    {headerActions}
                    <PreviewCloseButton onClick={requestClose} disabled={saving} />
                </Modal.Header>

                <div className={loading ? undefined : 'preview-content-ready'} key={loading ? 'loading' : 'ready'} style={{ height: '100%' }}>
                    {loading ? (loadingContent ??
                        <div className={`flex items-center justify-center gap-2 text-[13px] text-[var(--app-text-muted)] ${loadingHeightClass}`}>
                            <Loading size={16} />
                            <span>加载文件内容...</span>
                        </div>
                    ) : error ? (
                        <div role="alert" className="flex min-h-[160px] flex-col items-center justify-center gap-3 text-[13px] text-[var(--app-text-secondary)]">
                            <span>{error}</span>
                            {onRetry && <Button type="secondary" size="xs" radius={99} onClick={onRetry}>重试</Button>}
                        </div>
                    ) : editing ? (
                        renderEditor ? <div onKeyDown={handleKeyDown}>{renderEditor({ value: draft, onChange: setDraft, disabled: saving })}</div> : isMarkdown ? (
                            // 与预览同一滚动容器、同一 Markdown 排版和内边距，进入编辑内容不位移。
                            <div onKeyDown={handleKeyDown}>
                                <Suspense fallback={<div className="flex min-h-[200px] items-center justify-center text-[13px] text-[var(--app-text-muted)]">加载编辑器...</div>}>
                                    <RichTextEditor
                                        ref={richTextEditorRef}
                                        format="markdown"
                                        variant="seamless"
                                        value={draft}
                                        onChange={setDraft}
                                        onCancel={handleDiscard}
                                        disabled={saving}
                                        projectId={projectId}
                                        minHeight={200}
                                        autoFocus="start"
                                        placeholder="输入正文"
                                    />
                                </Suspense>
                            </div>
                        ) : (
                            <div
                                className={`grid min-h-0 grid-cols-1 gap-3 lg:grid-cols-2 ${fullscreen ? 'h-full min-h-[360px]' : 'h-[min(62vh,560px)] min-h-[360px]'}`}
                                onKeyDown={handleKeyDown}
                            >
                                <textarea
                                    value={draft}
                                    onChange={(event) => setDraft(event.target.value)}
                                    disabled={saving}
                                    spellCheck={false}
                                    className="h-full min-h-[280px] resize-none rounded border border-solid border-[var(--app-border)] bg-[var(--app-surface)] px-3 py-2 font-mono text-[13px] leading-6 text-[var(--app-text)] outline-none focus:border-[var(--app-accent)] disabled:cursor-wait disabled:opacity-70"
                                    aria-label="正文源码编辑"
                                />
                                <div className="h-full min-h-[280px] overflow-y-auto overflow-x-hidden rounded border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-3">
                                    <ArtifactPreviewBody
                                        fileName={fileName}
                                        body={draft}
                                        scrollClassName="min-h-0"
                                        plainPreClassName="whitespace-pre-wrap break-words font-mono text-[13px] leading-6 text-[var(--app-text-secondary)]"
                                        previewSource={previewSource}
                                        format={format}
                                        mimeType={mimeType}
                                    />
                                </div>
                            </div>
                        )
                    ) : (
                        <ArtifactPreviewBody
                            fileName={fileName}
                            body={activeBody}
                            // 全屏时滚动容器要有确定高度，否则里面 iframe 的 h-full 拿不到
                            // 参照高度，直接退化成 auto，HTML 只剩 min-h 那点高度显示不全
                            scrollClassName={fullscreen || isHtml ? 'min-h-0 h-full' : 'min-h-0'}
                            plainPreClassName="whitespace-pre-wrap break-words font-mono text-[14px] leading-relaxed text-[var(--app-text-secondary)]"
                            previewSource={previewSource}
                            format={format}
                            mimeType={mimeType}
                            htmlIframeClassName="block box-border h-full min-h-0 w-full rounded border border-solid border-[var(--app-border)] bg-white"
                        />
                    )}
                </div>

                {editable ? (
                    <Modal.Footer className="!flex !flex-wrap !justify-end !gap-2 !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))]">
                        {!editing && !editEntryMode && !editButtonInHeader ? (
                            <Button
                                type="secondary"
                                size="md"
                                h={40}
                                radius={99}
                                leftSection={<IconPencil size={16} stroke={1.5} aria-hidden />}
                                disabled={loading}
                                aria-label="编辑文档"
                                onClick={() => setEditing(true)}
                            >
                                编辑
                            </Button>
                        ) : null}
                        {editing ? (
                            <>
                                <Button
                                    type="primary"
                                    size="md"
                                    h={40}
                                    radius={99}
                                    leftSection={<IconDeviceFloppy size={16} stroke={1.5} aria-hidden />}
                                    loading={saving}
                                    disabled={!dirty || saving}
                                    aria-label="保存文档"
                                    onClick={() => void handleSave()}
                                >
                                    保存
                                </Button>
                                <Button
                                    type="secondary"
                                    size="md"
                                    h={40}
                                    radius={99}
                                    leftSection={editEntryMode ? undefined : <IconRefresh size={16} stroke={1.5} aria-hidden />}
                                    disabled={saving}
                                    aria-label={editEntryMode ? '取消编辑' : '放弃修改'}
                                    onClick={handleDiscard}
                                >
                                    {editEntryMode ? '取消' : '放弃'}
                                </Button>
                            </>
                        ) : null}
                    </Modal.Footer>
                ) : null}
            </Modal>

            <Modal
                opened={unsavedConfirmAction != null}
                onClose={() => setUnsavedConfirmAction(null)}
                title="放弃未保存修改？"
                type="xs"
                withCloseButton
                zIndex={confirmZIndex}
                closeOnClickOutside={!saving}
                closeOnEscape={!saving}
                style={{ '--gui-modal-size': '301px' } as CSSProperties}
                styles={{
                    overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                    content: {
                        flex: '0 0 301px',
                        width: 301,
                        maxWidth: 'calc(100vw - 32px)',
                        borderRadius: 8,
                        background: 'var(--color-layer-1,var(--app-surface))',
                        padding: 0,
                    },
                    header: {
                        minHeight: 0,
                        padding: '20px 16px 0',
                        background: 'var(--color-layer-1,var(--app-surface))',
                    },
                    title: {
                        margin: 0,
                        fontSize: 16,
                        lineHeight: 1.3,
                        fontWeight: 600,
                    },
                    body: { padding: 0 },
                }}
            >
                <p className="m-0 px-4 pb-2 pt-2 text-[14px] font-normal leading-[1.5] text-[var(--color-text-text-primary,var(--app-text))]">
                    {unsavedConfirmAction === 'close'
                        ? '当前正文草稿尚未保存，关闭后无法恢复。'
                        : '当前正文草稿尚未保存，放弃后无法恢复。'}
                </p>
                <Modal.Footer className="flex w-full shrink-0 items-start gap-3 rounded-b-lg bg-[var(--color-layer-1,var(--app-surface))] p-4">
                    <Button
                        type="secondary"
                        size="md"
                        h={40}
                        radius={99}
                        fullWidth
                        disabled={saving}
                        onClick={() => setUnsavedConfirmAction(null)}
                    >
                        继续编辑
                    </Button>
                    <Button
                        type="red"
                        size="md"
                        h={40}
                        radius={99}
                        fullWidth
                        disabled={saving}
                        onClick={handleConfirmUnsaved}
                    >
                        放弃修改
                    </Button>
                </Modal.Footer>
            </Modal>
        </>
    );
}
