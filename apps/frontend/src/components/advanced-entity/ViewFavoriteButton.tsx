import { IconStar } from '@/ui/icons';
/**
 * @file src/components/advanced-entity/ViewFavoriteButton.tsx
 * @module query-views
 * @description 列表和详情共用的收藏操作，展示当前项目的实际收藏状态。
 * @owner hankin
 */
import { Tooltip } from '@gate/gate-ui';

export function ViewFavoriteButton({ name, active, loading = false, onToggle }: {
    name: string; active: boolean; loading?: boolean; onToggle: () => void;
}) {
    const label = active ? '取消收藏' : '收藏';
    return <Tooltip label={label}><span className="inline-flex" onClick={(e) => e.stopPropagation()}>
        <button type="button" aria-label={`${label}：${name}`} aria-pressed={active} disabled={loading}
            className={`inline-flex size-[28px] shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 hover:bg-[var(--color-bg-secondary)] disabled:cursor-default ${active ? 'text-[var(--color-function-star)]' : 'text-[var(--color-text-text-secondary)]'}`}
            onClick={onToggle}><IconStar size={14} stroke={1.8} fill={active ? 'currentColor' : 'none'} aria-hidden="true" /></button>
    </span></Tooltip>;
}
