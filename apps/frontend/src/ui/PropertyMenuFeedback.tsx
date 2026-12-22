import { EmptyState } from './EmptyState';

/** Shared compact loading, empty and retry states for property option menus. */
export function PropertyMenuFeedback({ loading, error, label = '无匹配结果', onRetry }: {
    loading?: boolean; error?: boolean; label?: string; onRetry?: () => void;
}) {
    if (loading) return <div role="status" className="px-3 py-4 text-center text-[13px] font-normal text-[var(--color-text-text-tertiary)]">加载中…</div>;
    if (error) return <div role="alert" className="flex items-center justify-center gap-2 px-3 py-3 text-[13px] font-normal text-[var(--color-text-text-secondary)]">
        加载失败{onRetry && <button type="button" onClick={onRetry} className="cursor-pointer rounded-md border-0 bg-transparent px-2 py-1 text-[var(--color-text-text-primary)] hover:bg-[var(--color-cmpt-button-soft)]">重试</button>}
    </div>;
    return <EmptyState variant="compact" label={label} className="justify-center px-2 py-3" />;
}
