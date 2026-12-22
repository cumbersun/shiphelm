import { DocumentPreviewSkeleton } from '@/ui/ContentSkeletons';
import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';

import { ArtifactPreviewBody } from '@/components/ArtifactPreviewBody';
import { PreviewModal } from '@/ui';
import { usePreviewModalStore } from './store';
import { fetchPreviewText, getPreviewKind } from './util';
import { ZoomableImage } from './ZoomableImage';

/** 文档类预览固定尺寸，受外框上限收敛 */
const DOC_CARD_CLASS =
    'flex h-[min(720px,var(--preview-max-h))] w-[min(960px,var(--preview-max-w))] flex-col overflow-auto pt-14 rounded-lg bg-[var(--color-bg-primary,var(--app-surface))]';

// 组件尚未接入业务页，开发环境暴露调试入口便于本地验收；生产构建不包含。
if (import.meta.env.DEV) {
    (window as unknown as Record<string, unknown>).__codrivePreview = (item: unknown) =>
        usePreviewModalStore.getState().openPreview(item as never);
}

function DocCardNotice({ children }: { children: ReactNode }) {
    return (
        <div className={`${DOC_CARD_CLASS} items-center justify-center gap-2 text-[13px] text-[var(--app-text-muted)]`}>
            {children}
        </div>
    );
}

/**
 * 全局预览弹窗（Figma 2297:279848）：挂载一次，由 usePreviewModalStore 驱动。
 * 支持图片、视频、Markdown、文本文档；图片/视频按原始尺寸自适应，文档固定尺寸。
 */
export function GlobalPreviewModal() {
    const open = usePreviewModalStore((state) => state.open);
    const item = usePreviewModalStore((state) => state.item);
    const closePreview = usePreviewModalStore((state) => state.closePreview);

    const kind = item ? item.kind ?? getPreviewKind(item) : 'unsupported';
    const isTextual = kind === 'markdown' || kind === 'html' || kind === 'text';

    const textQuery = useQuery({
        queryKey: ['preview-modal-text', item?.url],
        queryFn: () => fetchPreviewText(item!.url),
        enabled: open && isTextual && Boolean(item?.url),
        staleTime: 5 * 60 * 1000,
        retry: false,
    });

    if (!item) return null;

    const fileName = item.fileName ?? '附件';

    const renderContent = () => {
        if (kind === 'image') {
            return <ZoomableImage src={item.url} alt={fileName} />;
        }

        if (kind === 'video') {
            return (
                <video
                    src={item.url}
                    controls
                    preload="metadata"
                    className="max-h-[var(--preview-max-h)] max-w-[var(--preview-max-w)] object-contain"
                />
            );
        }

        if (isTextual) {
            if (textQuery.isPending) {
                return (
                    <div className={DOC_CARD_CLASS}><DocumentPreviewSkeleton /></div>
                );
            }
            if (textQuery.isError) {
                return (
                    <DocCardNotice>
                        {textQuery.error instanceof Error ? textQuery.error.message : '预览内容加载失败'}
                    </DocCardNotice>
                );
            }
            return (
                <div className={`${DOC_CARD_CLASS} preview-content-ready`}>
                    <ArtifactPreviewBody
                        fileName={fileName}
                        body={textQuery.data ?? ''}
                        scrollClassName="min-h-0 p-2"
                        plainPreClassName="whitespace-pre-wrap break-words px-4 py-3 font-mono text-[14px] leading-relaxed text-[var(--app-text-secondary)]"
                        previewSource="document"
                        mimeType={item.mimeType}
                    />
                </div>
            );
        }

        return <DocCardNotice>暂不支持预览该格式</DocCardNotice>;
    };

    return (
        <PreviewModal
            open={open}
            title={isTextual ? fileName : undefined}
            sessionKey={item.url}
            onOpenChange={(next) => {
                if (!next) closePreview();
            }}
            closeAriaLabel={`关闭 ${fileName} 预览`}
            zIndex={item.zIndex}
        >
            {renderContent()}
        </PreviewModal>
    );
}
