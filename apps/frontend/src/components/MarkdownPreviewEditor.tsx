import { appMessage } from '@/utils/appMessage';
import {
    forwardRef,
    useCallback,
    useEffect,
    useImperativeHandle,
    useRef,
    useState,
    type CSSProperties,
} from 'react';
import { Crepe } from '@milkdown/crepe';
import { remarkPreserveEmptyLinePlugin } from '@milkdown/preset-commonmark';
import type { Node as ProseMirrorNode } from '@milkdown/prose/model';
import { Plugin, PluginKey } from '@milkdown/prose/state';
import { Decoration, DecorationSet, type EditorView } from '@milkdown/prose/view';
import { Input } from 'antd';
import { Button, Modal } from '@gate/gate-ui';
import '@milkdown/crepe/theme/common/style.css';
import '@milkdown/crepe/theme/frame.css';
import './MarkdownPreviewEditor.css';
import '@/components/markdown/markdownTypography.css';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';
import {
    buildMarkdownEditorMappedLocations,
    resolveMarkdownEditorLocations,
    type MarkdownEditorLocationHighlight,
    type MarkdownEditorMappedLocation,
    type MarkdownEditorLocationTarget,
} from './markdownEditorLocation';
import { normalizeMarkdownEditorOutput } from './markdownEditorOutput';
import { htmlBlockView } from './markdown/htmlBlockNodeView';
import { milkdownListSpread } from './markdown/milkdownListSpread';
import { applyRemarkStringifyStyle } from './markdown/remarkStringifyStyle';

/**
 * 「编辑 HTML」弹层的兜底层级：高于 contentPreview(2000) 及其确认框，
 * 低于 globalNavigation(3000)，见 src/ui/overlayZIndex.ts。
 * 宿主知道自己层级时应显式传 htmlEditZIndex。
 */
const DEFAULT_HTML_EDIT_Z_INDEX = 2100;

export interface MarkdownPreviewEditorHandle {
    getMarkdown: () => string;
    getMappedLocations: () => MarkdownEditorMappedLocation[];
}

interface MarkdownPreviewEditorProps {
    value: string;
    onChange: (markdown: string) => void;
    disabled?: boolean;
    minHeight?: number;
    className?: string;
    projectId?: string | null;
    /** 「编辑 HTML」弹层层级；挂在预览弹窗里时应传宿主层级之上的值 */
    htmlEditZIndex?: number;
    locateTargets?: MarkdownEditorLocationTarget[];
    activeLocateIndex?: number;
    visibleLocateIndexes?: number[];
    locateRequestKey?: string | number;
    onLocateResult?: (found: boolean) => void;
}

interface LocationHighlightPluginState {
    decorations: DecorationSet;
    activeLocationIndex: number;
    visibleLocationIndexes: number[];
}

interface LocationHighlightPluginMeta {
    replace?: boolean;
    highlights?: MarkdownEditorLocationHighlight[];
    activeLocationIndex: number;
    visibleLocationIndexes?: number[];
}

interface LocationDecorationSpec {
    locationIndexes: number[];
    nodeType: string;
}

const emptyLocateTargets: MarkdownEditorLocationTarget[] = [];
const emptyVisibleLocateIndexes: number[] = [];
const locationHighlightPluginKey = new PluginKey<LocationHighlightPluginState>('quality-location-highlights');

function locationDecorationAttributes(
    spec: LocationDecorationSpec,
    activeLocationIndex: number,
    visibleLocationIndexes: number[],
) {
    const active = spec.locationIndexes.includes(activeLocationIndex);
    const visible = spec.locationIndexes.some((index) => visibleLocationIndexes.includes(index));
    return {
        class: visible
            ? `md-preview-editor__located-block${active ? ' md-preview-editor__located-block--active' : ''}`
            : '',
        'data-quality-location-indexes': spec.locationIndexes.join(' '),
    };
}

function createLocationDecoration(
    highlight: MarkdownEditorLocationHighlight,
    activeLocationIndex: number,
    visibleLocationIndexes: number[],
) {
    const spec: LocationDecorationSpec = {
        locationIndexes: highlight.locationIndexes,
        nodeType: highlight.nodeType,
    };
    return Decoration.node(
        highlight.from,
        highlight.to,
        locationDecorationAttributes(spec, activeLocationIndex, visibleLocationIndexes),
        spec,
    );
}

const locationHighlightPlugin = new Plugin<LocationHighlightPluginState>({
    key: locationHighlightPluginKey,
    state: {
        init: () => ({
            decorations: DecorationSet.empty,
            activeLocationIndex: 0,
            visibleLocationIndexes: [],
        }),
        apply: (transaction, current) => {
            const meta = transaction.getMeta(locationHighlightPluginKey) as LocationHighlightPluginMeta | undefined;
            const mapped = current.decorations.map(transaction.mapping, transaction.doc);
            if (meta?.replace) {
                return {
                    activeLocationIndex: meta.activeLocationIndex,
                    visibleLocationIndexes: meta.visibleLocationIndexes ?? [],
                    decorations: DecorationSet.create(
                        transaction.doc,
                        (meta.highlights ?? []).map((highlight) => (
                            createLocationDecoration(
                                highlight,
                                meta.activeLocationIndex,
                                meta.visibleLocationIndexes ?? [],
                            )
                        )),
                    ),
                };
            }
            if (meta) {
                const decorations = mapped.find().map((decoration) => {
                    const spec = decoration.spec as LocationDecorationSpec;
                    return Decoration.node(
                        decoration.from,
                        decoration.to,
                        locationDecorationAttributes(
                            spec,
                            meta.activeLocationIndex,
                            meta.visibleLocationIndexes ?? current.visibleLocationIndexes,
                        ),
                        spec,
                    );
                });
                return {
                    activeLocationIndex: meta.activeLocationIndex,
                    visibleLocationIndexes: meta.visibleLocationIndexes ?? current.visibleLocationIndexes,
                    decorations: DecorationSet.create(transaction.doc, decorations),
                };
            }
            return {
                activeLocationIndex: current.activeLocationIndex,
                visibleLocationIndexes: current.visibleLocationIndexes,
                decorations: mapped,
            };
        },
    },
    props: {
        decorations: (state) => locationHighlightPluginKey.getState(state)?.decorations ?? null,
    },
});

function getCrepeEditorView(crepe: Crepe | null): EditorView | null {
    if (!crepe) return null;
    let view: EditorView | null = null;
    crepe.editor.action((ctx) => {
        view = ctx.get('editorView') as EditorView | null;
    });
    return view as EditorView | null;
}

function installLocationHighlightPlugin(view: EditorView) {
    if (locationHighlightPluginKey.getState(view.state)) return;
    view.updateState(view.state.reconfigure({
        plugins: [...view.state.plugins, locationHighlightPlugin],
    }));
}

function scrollToLocationHighlight(
    root: HTMLElement | null,
    locationIndex: number,
    onLocateResult?: (found: boolean) => void,
) {
    if (!root) return undefined;
    return window.requestAnimationFrame(() => {
        const located = Array.from(root.querySelectorAll<HTMLElement>('[data-quality-location-indexes]'))
            .find((element) => (
                element.dataset.qualityLocationIndexes?.split(' ').includes(String(locationIndex))
            ));
        located?.scrollIntoView({ block: 'center', behavior: 'smooth' });
        onLocateResult?.(Boolean(located));
    });
}

function collectImageFiles(dataTransfer: DataTransfer | null): File[] {
    if (!dataTransfer) return [];
    const files: File[] = [];
    for (const item of Array.from(dataTransfer.items ?? [])) {
        if (item.kind !== 'file' || !item.type.startsWith('image/')) continue;
        const file = item.getAsFile();
        if (file) files.push(file);
    }
    for (const file of Array.from(dataTransfer.files ?? [])) {
        if (file.type.startsWith('image/') && !files.some((existing) => existing.name === file.name && existing.size === file.size)) {
            files.push(file);
        }
    }
    return files;
}

function hasImageTransfer(dataTransfer: DataTransfer | null): boolean {
    if (!dataTransfer) return false;
    return Array.from(dataTransfer.items ?? []).some((item) => item.kind === 'file' && item.type.startsWith('image/')) ||
        Array.from(dataTransfer.files ?? []).some((file) => file.type.startsWith('image/'));
}

interface UploadedImage {
    url: string;
    alt: string;
}

function imageToMarkdown(image: UploadedImage): string {
    const alt = image.alt.replace(/\\/g, '\\\\').replace(/\]/g, '\\]');
    const url = image.url.replace(/\)/g, '%29').replace(/\s/g, '%20');
    return `![${alt}](${url})`;
}

function insertImagesAtSelection(crepe: Crepe, images: UploadedImage[]): boolean {
    return Boolean(crepe.editor.action((ctx) => {
        const view = ctx.get('editorView') as EditorView | undefined;
        if (!view) return false;
        const { state } = view;
        const imageType = state.schema.nodes.image;
        if (!imageType) return false;

        const tr = images.reduce((currentTr, image, index) => {
            const imageNode = imageType.create({
                src: image.url,
                alt: image.alt,
                title: image.alt,
            });
            const node = imageNode.isInline || !state.schema.nodes.paragraph
                ? imageNode
                : state.schema.nodes.paragraph.create(null, imageNode);
            const nextTr = currentTr.replaceSelectionWith(node, false);
            return index === images.length - 1 ? nextTr : nextTr.insertText('\n\n');
        }, state.tr);
        view.dispatch(tr);
        view.focus();
        return true;
    }));
}

async function uploadAndInsertImages(
    crepe: Crepe,
    images: File[],
    projectId: string | null | undefined,
    source: 'paste' | 'drop',
    onChange: (markdown: string) => void,
    getCurrentMarkdown: () => string,
    setCurrentMarkdown: (markdown: string) => void,
) {
    const hide = appMessage.loading('图片上传中...', 0);
    try {
        const uploadedImages = await Promise.all(images.map(async (file) => {
            const data = await uploadProjectMaterial(file, {
                projectId,
                category: 'rich-text-image',
            });
            return { url: data.url, alt: file.name || 'image' };
        }));
        const currentMarkdown = getCurrentMarkdown();
        const prefix = currentMarkdown.trim().length > 0 ? '\n\n' : '';
        const markdown = `${prefix}${uploadedImages.map(imageToMarkdown).join('\n\n')}\n\n`;
        if (!insertImagesAtSelection(crepe, uploadedImages)) {
            const next = `${currentMarkdown}${markdown}`;
            setCurrentMarkdown(next);
            onChange(next);
        } else {
            window.setTimeout(() => {
                const next = crepe.getMarkdown();
                setCurrentMarkdown(next);
                onChange(next);
            }, 0);
        }
    } catch (error) {
        console.error(`[MarkdownPreviewEditor] ${source} image upload failed`, error);
        appMessage.error('图片上传失败，请重试');
    } finally {
        hide();
    }
}

export const MarkdownPreviewEditor = forwardRef<MarkdownPreviewEditorHandle, MarkdownPreviewEditorProps>(
    function MarkdownPreviewEditor(
        {
            value,
            onChange,
            disabled = false,
            minHeight = 420,
            className = '',
            projectId,
            htmlEditZIndex,
            locateTargets = emptyLocateTargets,
            activeLocateIndex = 0,
            visibleLocateIndexes = emptyVisibleLocateIndexes,
            locateRequestKey,
            onLocateResult,
        },
        ref,
    ) {
        const rootRef = useRef<HTMLDivElement | null>(null);
        const crepeRef = useRef<Crepe | null>(null);
        const valueRef = useRef(value);
        const onChangeRef = useRef(onChange);
        const projectIdRef = useRef(projectId);
        const disabledRef = useRef(disabled);
        const [ready, setReady] = useState(false);
        const [failed, setFailed] = useState(false);
        // 原始 HTML 块的源码编辑弹层：NodeView 是命令式的，用 resolve 把结果送回去
        const [htmlEditing, setHtmlEditing] = useState<{ value: string; draft: string } | null>(null);
        const htmlEditResolveRef = useRef<((next: string | undefined) => void) | null>(null);

        const requestHtmlEdit = useCallback((value: string) => new Promise<string | undefined>((resolve) => {
            htmlEditResolveRef.current = resolve;
            setHtmlEditing({ value, draft: value });
        }), []);

        const closeHtmlEdit = useCallback((next: string | undefined) => {
            htmlEditResolveRef.current?.(next);
            htmlEditResolveRef.current = null;
            setHtmlEditing(null);
        }, []);

        useEffect(() => {
            onChangeRef.current = onChange;
        }, [onChange]);

        useEffect(() => {
            projectIdRef.current = projectId;
        }, [projectId]);

        useEffect(() => {
            disabledRef.current = disabled;
        }, [disabled]);

        const requestHtmlEditRef = useRef(requestHtmlEdit);
        useEffect(() => {
            requestHtmlEditRef.current = requestHtmlEdit;
        }, [requestHtmlEdit]);

        useEffect(() => {
            crepeRef.current?.setReadonly(disabled);
        }, [disabled]);

        useEffect(() => {
            if (!ready) return undefined;
            const view = getCrepeEditorView(crepeRef.current);
            if (!view) return undefined;
            installLocationHighlightPlugin(view);
            const resolution = resolveMarkdownEditorLocations(view.state.doc, locateTargets);
            view.dispatch(view.state.tr.setMeta(locationHighlightPluginKey, {
                replace: true,
                highlights: resolution.highlights,
                activeLocationIndex: activeLocateIndex,
                visibleLocationIndexes: visibleLocateIndexes,
            } satisfies LocationHighlightPluginMeta));
            const frame = scrollToLocationHighlight(rootRef.current, activeLocateIndex, onLocateResult);
            return () => {
                if (frame != null) window.cancelAnimationFrame(frame);
            };
        }, [locateRequestKey, locateTargets, ready, visibleLocateIndexes]);

        useEffect(() => {
            if (!ready) return undefined;
            const view = getCrepeEditorView(crepeRef.current);
            if (!view || !locationHighlightPluginKey.getState(view.state)) return undefined;
            view.dispatch(view.state.tr.setMeta(locationHighlightPluginKey, {
                activeLocationIndex: activeLocateIndex,
                visibleLocationIndexes: visibleLocateIndexes,
            } satisfies LocationHighlightPluginMeta));
            const frame = scrollToLocationHighlight(rootRef.current, activeLocateIndex, onLocateResult);
            return () => {
                if (frame != null) window.cancelAnimationFrame(frame);
            };
        }, [activeLocateIndex, locateRequestKey, onLocateResult, ready, visibleLocateIndexes]);

        useImperativeHandle(ref, () => ({
            getMarkdown: () => normalizeMarkdownEditorOutput(
                crepeRef.current?.getMarkdown() ?? valueRef.current,
            ),
            getMappedLocations: () => {
                const crepe = crepeRef.current;
                const view = getCrepeEditorView(crepe);
                const pluginState = view ? locationHighlightPluginKey.getState(view.state) : null;
                if (!crepe || !view || !pluginState) return [];
                let serializeNode: ((node: ProseMirrorNode) => string) | null = null;
                crepe.editor.action((ctx) => {
                    serializeNode = ctx.get('serializer') as (node: ProseMirrorNode) => string;
                });
                if (!serializeNode) return [];
                const highlights = pluginState.decorations.find().map((decoration) => {
                    const spec = decoration.spec as LocationDecorationSpec;
                    return {
                        from: decoration.from,
                        to: decoration.to,
                        nodeType: spec.nodeType,
                        locationIndexes: spec.locationIndexes,
                    } satisfies MarkdownEditorLocationHighlight;
                });
                return buildMarkdownEditorMappedLocations(
                    view.state.doc,
                    highlights,
                    normalizeMarkdownEditorOutput(crepe.getMarkdown()),
                    serializeNode,
                );
            },
        }), []);

        useEffect(() => {
            const root = rootRef.current;
            if (!root) return undefined;

            let disposed = false;
            setReady(false);
            setFailed(false);
            valueRef.current = value;

            const crepe = new Crepe({
                root,
                defaultValue: value,
                features: {
                    [Crepe.Feature.ImageBlock]: false,
                    [Crepe.Feature.AI]: false,
                    [Crepe.Feature.TopBar]: false,
                },
            });
            crepe.on((listener) => {
                listener.markdownUpdated((_ctx, markdown) => {
                    const normalizedMarkdown = normalizeMarkdownEditorOutput(markdown);
                    valueRef.current = normalizedMarkdown;
                    onChangeRef.current(normalizedMarkdown);
                });
            });
            crepeRef.current = crepe;

            // 原始 HTML 在编辑态渲染成真实内容，而不是一坨源码（use 是同步的，
            // 必须在 remove 之前挂，remove 返回的是 Promise 接不了链式 use）
            crepe.editor.use(htmlBlockView({ onRequestEdit: (value) => requestHtmlEditRef.current(value) }));
            crepe.editor.use(milkdownListSpread);
            // 保存时保留作者原本的 Markdown 书写风格，别把全文重排一遍
            crepe.editor.config(applyRemarkStringifyStyle);

            void crepe.editor.remove(remarkPreserveEmptyLinePlugin)
                .then(() => crepe.create())
                .then(() => {
                    if (disposed) {
                        void crepe.destroy();
                        return;
                    }
                    crepe.setReadonly(disabled);
                    const view = getCrepeEditorView(crepe);
                    if (view) installLocationHighlightPlugin(view);
                    setReady(true);
                })
                .catch(() => {
                    if (!disposed) setFailed(true);
                });

            return () => {
                disposed = true;
                setReady(false);
                crepeRef.current = null;
                void crepe.destroy();
            };
        }, []);

        useEffect(() => {
            const root = rootRef.current;
            if (!root) return undefined;

            const handlePaste = (event: ClipboardEvent) => {
                if (disabledRef.current) return;
                const images = collectImageFiles(event.clipboardData);
                if (images.length === 0) return;

                event.preventDefault();
                event.stopPropagation();

                const crepe = crepeRef.current;
                if (!crepe) return;

                void uploadAndInsertImages(
                    crepe,
                    images,
                    projectIdRef.current,
                    'paste',
                    onChangeRef.current,
                    () => valueRef.current,
                    (markdown) => { valueRef.current = markdown; },
                );
            };

            const handleDragOver = (event: DragEvent) => {
                if (disabledRef.current || !hasImageTransfer(event.dataTransfer)) return;
                event.preventDefault();
                event.stopPropagation();
                event.dataTransfer!.dropEffect = 'copy';
            };

            const handleDrop = (event: DragEvent) => {
                if (disabledRef.current) return;
                const images = collectImageFiles(event.dataTransfer);
                if (images.length === 0) return;

                event.preventDefault();
                event.stopPropagation();

                const crepe = crepeRef.current;
                if (!crepe) return;

                void uploadAndInsertImages(
                    crepe,
                    images,
                    projectIdRef.current,
                    'drop',
                    onChangeRef.current,
                    () => valueRef.current,
                    (markdown) => { valueRef.current = markdown; },
                );
            };

            root.addEventListener('paste', handlePaste, true);
            root.addEventListener('dragover', handleDragOver, true);
            root.addEventListener('drop', handleDrop, true);
            return () => {
                root.removeEventListener('paste', handlePaste, true);
                root.removeEventListener('dragover', handleDragOver, true);
                root.removeEventListener('drop', handleDrop, true);
            };
        }, []);

        const style = {
            '--md-preview-editor-min-height': `${minHeight}px`,
        } as CSSProperties;

        return (
            <div
                className={`md-preview-editor markdown-typography ${disabled ? 'is-disabled' : ''} ${className}`}
                style={style}
            >
                <div ref={rootRef} className="md-preview-editor__root" />
                {!ready && !failed ? (
                    <div className="md-preview-editor__loading">加载编辑器...</div>
                ) : null}
                {failed ? (
                    <div className="md-preview-editor__loading text-[var(--app-danger)]">
                        Markdown 编辑器加载失败
                    </div>
                ) : null}
                {htmlEditing ? (
                    <Modal
                        opened
                        title="编辑 HTML"
                        type="lg"
                        // 编辑器常被挂在预览弹窗里，不跟着宿主层级走就会被盖掉
                        zIndex={htmlEditZIndex ?? DEFAULT_HTML_EDIT_Z_INDEX}
                        onClose={() => closeHtmlEdit(undefined)}
                        styles={{ content: { width: 720, maxWidth: 'calc(100vw - 48px)' } }}
                    >
                        <Input.TextArea
                            value={htmlEditing.draft}
                            onChange={(event) => setHtmlEditing((prev) => (
                                prev ? { ...prev, draft: event.target.value } : prev
                            ))}
                            autoSize={{ minRows: 12, maxRows: 24 }}
                            spellCheck={false}
                            className="!font-mono !text-[13px] !leading-6"
                        />
                        <Modal.Footer className="flex justify-end gap-2">
                            <Button type="secondary" h={32} radius={6} onClick={() => closeHtmlEdit(undefined)}>取消</Button>
                            <Button type="primary" h={32} radius={6} onClick={() => closeHtmlEdit(htmlEditing.draft)}>确定</Button>
                        </Modal.Footer>
                    </Modal>
                ) : null}
            </div>
        );
    },
);
