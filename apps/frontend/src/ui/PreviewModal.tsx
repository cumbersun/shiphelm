import { Button, Modal } from '@gate/gate-ui';
import { useEffect, type CSSProperties, type ReactNode } from 'react';
import { usePreviewTransition } from './usePreviewTransition';
import { PreviewCloseButton } from './PreviewCloseButton';

/** 预览区左右各留白 180px、上下各留白 80px（设计稿约定） */
export const PREVIEW_VIEWPORT_INSET_X = 360;
/** 关闭按钮 32px + 与预览区间距 24px */
const CLOSE_AREA_HEIGHT = 56;
export const PREVIEW_VIEWPORT_INSET_Y = 160 + CLOSE_AREA_HEIGHT;

/** 外框（预览区 + 间距 + 关闭按钮）整体上限 */
const OVERLAY_MAX_WIDTH = `calc(100vw - ${PREVIEW_VIEWPORT_INSET_X}px)`;
const OVERLAY_MAX_HEIGHT = 'calc(100vh - 160px)';
const CONTENT_MAX_HEIGHT = `calc(100vh - ${PREVIEW_VIEWPORT_INSET_Y}px)`;

export interface PreviewModalProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    /** 预览区内容；容器已按最大尺寸约束，内容自身用 max-h-full / max-w-full 收缩 */
    children: ReactNode;
    closeAriaLabel?: string;
    /** 文档预览使用顶部标题栏，媒体保留底部关闭入口。 */
    title?: string;
    sessionKey?: string;
    /** 需高于全站最高浮层（详情抽屉 1002/1003、抽屉内下拉 1200） */
    zIndex?: number;
    dataNodeId?: string;
}

function CloseIcon() {
    return (
        <svg
            viewBox="0 0 10.748 10.7526"
            fill="none"
            className="h-[10.753px] w-[10.748px]"
            aria-hidden
        >
            <path
                d="M5.3763 4.52734L9.89909 0.00455729L10.748 0.853516L6.22526 5.3763L10.748 9.89909L9.89909 10.748L5.3763 6.22526L0.848958 10.7526L0 9.9043L4.52734 5.3763L0 0.848958L0.848958 0L5.3763 4.52734Z"
                fill="currentColor"
            />
        </svg>
    );
}

/**
 * Codrive 全局预览浮层容器（Figma 2297:279848）。
 *
 * 负责遮罩、居中、动效、尺寸约束，以及文档顶部 / 媒体底部的关闭入口；预览区内容由调用方渲染。
 * 预览区不带白底外壳 —— 图片 / 视频直接浮在遮罩上，文档卡片自带底色。
 */
export function PreviewModal({
    open,
    onOpenChange,
    children,
    closeAriaLabel = '关闭预览',
    title,
    sessionKey = title ?? '',
    zIndex = 2000,
    dataNodeId = '2297:279848',
}: PreviewModalProps) {
    const previewTransition = usePreviewTransition(open, () => onOpenChange(false), sessionKey);
    const close = previewTransition.close;

    useEffect(() => {
        if (!open) return;
        // The project AntD drawer can reclaim focus after this global portal opens.
        // Consume Escape before that drawer sees it, even when focus is outside.
        const handleEscape = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.defaultPrevented) return;
            event.preventDefault();
            event.stopPropagation();
            close();
        };
        document.addEventListener('keydown', handleEscape, true);
        return () => document.removeEventListener('keydown', handleEscape, true);
    }, [open, close]);

    return (
        <Modal
            opened={previewTransition.opened}
            classNames={previewTransition.classNames}
            {...{ transitionProps: previewTransition.transitionProps }}
            onClose={close}
            zIndex={zIndex}
            withHeader={false}
            withCloseButton={false}
            closeOnClickOutside
            closeOnEscape
            styles={{
                overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                // 放大后的图片需要越出 1x 预览框显示，这两层默认会裁剪/滚动
                inner: { padding: 0, overflow: 'visible' },
                content: {
                    flex: '0 0 auto',
                    width: 'auto',
                    minWidth: 0,
                    maxWidth: OVERLAY_MAX_WIDTH,
                    maxHeight: OVERLAY_MAX_HEIGHT,
                    background: 'transparent',
                    boxShadow: 'none',
                    borderRadius: 0,
                    padding: 0,
                    overflow: 'visible',
                },
                body: { padding: 0, overflow: 'visible' },
            }}
            data-node-id={dataNodeId}
        >
            <div className="flex flex-col items-center gap-6">
                {title ? (
                    <div className="absolute inset-x-0 top-0 z-10 flex h-14 items-center gap-3 rounded-t-lg bg-[var(--color-bg-primary,var(--app-surface))] px-5">
                        <h2 className="m-0 min-w-0 flex-1 truncate text-base font-semibold" title={title}>{title}</h2>
                        <PreviewCloseButton label={closeAriaLabel} onClick={close} />
                    </div>
                ) : null}
                <div
                    className="flex min-h-0 min-w-0 items-center justify-center"
                    style={
                        {
                            // 供 children 直接约束自身尺寸（图片/视频等比缩放、文档卡片取 min()）
                            '--preview-max-w': OVERLAY_MAX_WIDTH,
                            '--preview-max-h': CONTENT_MAX_HEIGHT,
                            maxWidth: OVERLAY_MAX_WIDTH,
                            maxHeight: CONTENT_MAX_HEIGHT,
                        } as CSSProperties
                    }
                >
                    {children}
                </div>
                {!title ? <Button
                    type="secondary"
                    size="xs"
                    h={32}
                    w={32}
                    p={0}
                    radius={99}
                    className="relative z-10"
                    aria-label={closeAriaLabel}
                    onClick={close}
                    data-node-id="2297:282906"
                >
                    <CloseIcon />
                </Button> : null}
            </div>
        </Modal>
    );
}
