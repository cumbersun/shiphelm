import { useLayoutEffect, type RefObject } from 'react';

const FALLBACK_CLASS = 'crte-image-fallback';
/** 已加载失败的地址：预览/编辑切换会重建图片，命中时绘制前直接显示占位，不再等重新请求失败而高度跳变。 */
const failedSources = new Set<string>();

/**
 * 图片加载失败时在原位插入统一占位块（图片仍保留在内容里，不改动保存的 HTML）。
 * 预览：插在 img 后并隐藏 img；编辑器：插在缩放容器内（叶子节点视图，ProseMirror 忽略其内部变更）。
 * Markdown 编辑器的图片没有缩放容器，插入兄弟节点会被 ProseMirror 回滚，不处理。
 */
function showFallback(img: HTMLImageElement) {
    const src = img.getAttribute('src');
    if (img.classList.contains('ProseMirror-separator') || !src) return;
    failedSources.add(src);
    const host = img.closest('.tiptap') ? img.closest<HTMLElement>('[data-resize-container]') : img;
    if (!host || host.dataset.loadError) return;
    host.dataset.loadError = 'true';
    const fallback = document.createElement('span');
    fallback.className = FALLBACK_CLASS;
    fallback.setAttribute('role', 'img');
    fallback.setAttribute('aria-label', '图片加载失败');
    fallback.textContent = '图片加载失败';
    if (host === img) img.after(fallback);
    else host.append(fallback);
}

function scan(root: ParentNode) {
    root.querySelectorAll('img').forEach(img => {
        const src = img.getAttribute('src');
        if ((src && failedSources.has(src)) || (img.complete && img.naturalWidth === 0)) showFallback(img);
    });
}

/** 监听容器内图片的加载失败（error 不冒泡，用捕获）；新出现的图片在绘制前按已失败地址补占位。 */
export function useBrokenImageFallback(ref: RefObject<HTMLElement | null>, deps: unknown[]) {
    useLayoutEffect(() => {
        const root = ref.current;
        if (!root) return undefined;
        const onError = (event: Event) => { if (event.target instanceof HTMLImageElement) showFallback(event.target); };
        root.addEventListener('error', onError, true);
        scan(root);
        // 编辑器节点视图重建、预览 HTML 更新都会换掉 img；MutationObserver 回调早于下一次绘制。
        const observer = new MutationObserver(records => {
            if (!failedSources.size) return;
            for (const record of records) record.addedNodes.forEach(node => {
                if (node instanceof HTMLImageElement) { if (failedSources.has(node.getAttribute('src') ?? '')) showFallback(node); }
                else if (node instanceof Element) scan(node);
            });
        });
        observer.observe(root, { childList: true, subtree: true });
        return () => { root.removeEventListener('error', onError, true); observer.disconnect(); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
    }, deps);
}
