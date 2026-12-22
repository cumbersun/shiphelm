import { openPreviewModal } from '@/components/GlobalPreviewModal/store';

/**
 * 只读态富文本里点到 <img> 就打开全局大图预览，返回是否命中。
 *
 * 各处描述面板的只读容器同时承担「点一下进入编辑」「点链接跳转」等职责，
 * 图片这一条要排在它们前面，否则点图片会直接跳进编辑态，大图永远打不开。
 */
export function previewImageFromEvent(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLImageElement)) return false;
    openPreviewModal({
        url: target.currentSrc || target.src,
        fileName: target.alt || undefined,
        kind: 'image',
    });
    return true;
}
