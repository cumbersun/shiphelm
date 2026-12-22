import { IconFileText, IconLoader2, IconX } from '@/ui/icons';
import type { PendingFile } from '@/hooks/useLimenFileUpload';

/** T10：待发送附件的预览块，交互对齐 limen webui 的 file-preview-bar（图片缩略图/文档图标+文件名+大小，
 * 上传中蒙层，悬浮出移除按钮），视觉走 Abee 既有 CSS 变量风格。 */

function formatSize(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function LimenFileChip({ file, onRemove }: { file: PendingFile; onRemove: () => void }) {
    const isImage = file.previewUrl !== null;
    const isProcessing = file.status === 'processing';
    const isError = file.status === 'error';

    return (
        <div
            className={[
                'group relative flex h-14 flex-none items-center gap-1.5 overflow-hidden rounded-lg border border-solid bg-[var(--app-surface-alt)] px-2',
                isImage ? 'w-14 justify-center' : 'max-w-[160px]',
                isError ? 'border-[var(--app-danger,#e11d48)]' : 'border-[var(--app-border)]',
            ].join(' ')}
        >
            {isImage ? (
                <img src={file.previewUrl!} alt={file.name} className="h-full w-full rounded-md object-cover" />
            ) : (
                <>
                    <IconFileText size={16} stroke={1.5} className="flex-none text-[var(--app-text-muted)]" aria-hidden />
                    <div className="min-w-0 flex-1">
                        <p className="truncate text-[11px] font-medium text-[var(--app-text)]">{file.name}</p>
                        <p className="text-[10px] text-[var(--app-text-muted)]">{formatSize(file.size)}</p>
                    </div>
                </>
            )}
            {isProcessing && (
                <div className="absolute inset-0 flex items-center justify-center rounded-lg bg-[var(--app-surface)]/70">
                    <IconLoader2 size={14} stroke={1.5} className="animate-spin text-[var(--app-text-muted)]" aria-hidden />
                </div>
            )}
            <button
                type="button"
                onClick={onRemove}
                title="移除附件"
                aria-label={`移除附件 ${file.name}`}
                className="absolute right-0 top-0 hidden h-4 w-4 items-center justify-center rounded-full bg-[var(--app-text)] text-[var(--app-surface)] group-hover:flex"
            >
                <IconX size={9} stroke={2} aria-hidden />
            </button>
        </div>
    );
}
