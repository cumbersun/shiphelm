import { useEffect, useState } from 'react';
import { LoadingOutlined, PaperClipOutlined } from '@ant-design/icons';
import { fetchLimenThreadFileContent } from '@/api/limen/files';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';

/**
 * T13/T62.5：已发送气泡内的图片附件缩略图，移植自 limen webui 的
 * components/chat/attachment-image.tsx。发送前的待发 chip 用本地 blob URL
 * （LimenFileChip），消息发出后时间线重建自服务端 messages，本地 blob 已失效，
 * 改为经 T1 代理拉 `GET /threads/{id}/files/content` 的 base64 内容拼 data URL。
 * 加载中转圈；无 threadId / 拉取失败 / 超 1MB 截断时回退为文件名 chip（与非图片
 * 附件一致）；点击缩略图走全局图片预览，和缺陷、需求附件同一套缩放。
 *
 * 预览层 z-index 设到 3000，高于悬浮面板的 z-[2000] 和菜单的 2100，保证浮窗/半屏
 * 两种形态下预览都盖得住。
 *
 * 不引入 react-query：模块级 Map 按 threadId+path 缓存 data URL 即可（会话内
 * 消息列表反复重渲，同图不重复拉取），简单实现优先。
 */

/** 高于悬浮面板 z-[2000] 和菜单 2100，保证预览层压得住两种面板形态。 */
const IMAGE_PREVIEW_Z_INDEX = 3000;

const EXT_MIME: Record<string, string> = {
    '.jpg': 'image/jpeg',
    '.jpeg': 'image/jpeg',
    '.png': 'image/png',
    '.gif': 'image/gif',
    '.webp': 'image/webp',
    '.heic': 'image/heic',
};

export const LIMEN_IMAGE_ATTACHMENT_EXTENSIONS = new Set(Object.keys(EXT_MIME));

function mimeFromName(filename: string): string {
    const ext = '.' + (filename.split('.').pop()?.toLowerCase() ?? '');
    return EXT_MIME[ext] ?? 'image/jpeg';
}

/** data URL 缓存；'failed' 表示拉过且失败（不无限重试，避免坏图反复打接口）。 */
const contentCache = new Map<string, string | 'failed'>();

type LimenAttachmentImageProps = {
    threadId: string | null;
    path: string;
    fileId?: string;
    filename: string;
};

/** 回退形态：与 LimenAgentOverlay 原有的文件名 chip 样式一致。 */
function FilenameChip({ filename }: { filename: string }) {
    return (
        <span className="inline-flex items-center gap-1 rounded-md bg-[color-mix(in_srgb,var(--app-accent)_16%,var(--app-surface))] px-1.5 py-0.5 text-[11px] text-[var(--app-text-muted)]">
            <PaperClipOutlined className="text-[10px]" />
            {filename}
        </span>
    );
}

export function LimenAttachmentImage({ threadId, path, fileId, filename }: LimenAttachmentImageProps) {
    const cacheKey = `${threadId}|${path}`;
    const cached = contentCache.get(cacheKey);
    const [dataUrl, setDataUrl] = useState<string | null>(typeof cached === 'string' ? cached : null);
    const [failed, setFailed] = useState(cached === 'failed');
    const [loading, setLoading] = useState(!cached);
    // dataUrl 拉取成功，但内容本身损坏到浏览器解不出图时，缩略图退回文件名 chip。
    const [renderFailed, setRenderFailed] = useState(false);

    useEffect(() => {
        if (!threadId || !path) {
            setLoading(false);
            setFailed(true);
            return;
        }
        const hit = contentCache.get(cacheKey);
        if (hit) {
            setLoading(false);
            if (typeof hit === 'string') setDataUrl(hit);
            else setFailed(true);
            return;
        }
        let cancelled = false;
        setLoading(true);
        fetchLimenThreadFileContent(threadId, path, fileId)
            .then((data) => {
                if (data.encoding !== 'base64' || data.truncated) throw new Error('not renderable');
                const url = `data:${mimeFromName(filename)};base64,${data.content}`;
                contentCache.set(cacheKey, url);
                if (!cancelled) setDataUrl(url);
            })
            .catch(() => {
                contentCache.set(cacheKey, 'failed');
                if (!cancelled) setFailed(true);
            })
            .finally(() => {
                if (!cancelled) setLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [threadId, path, fileId, filename, cacheKey]);

    if (loading) {
        return (
            <span className="flex h-16 w-16 items-center justify-center rounded-md bg-[color-mix(in_srgb,var(--app-accent)_16%,var(--app-surface))]">
                <LoadingOutlined className="text-[14px] text-[var(--app-text-muted)]" />
            </span>
        );
    }
    if (failed || !dataUrl || renderFailed) {
        return <FilenameChip filename={filename} />;
    }
    return (
        <button
            type="button"
            title={filename}
            aria-label={`预览 ${filename}`}
            className="block cursor-pointer overflow-hidden rounded-md border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-0"
            onClick={() => openPreviewModal({
                url: dataUrl,
                fileName: filename,
                kind: 'image',
                zIndex: IMAGE_PREVIEW_Z_INDEX,
            })}
        >
            <img
                src={dataUrl}
                alt=""
                width={64}
                height={64}
                onError={() => setRenderFailed(true)}
                className="block h-16 w-16 object-cover"
            />
        </button>
    );
}
