import { IconX } from '@/ui/icons';
import './AdvancedFilterPopover.css';

export type AppliedFilterItem = { key: string; label: string; value: string; onRemove?: () => void };
/** Summary for flat domain filters. Do not translate these into query-platform predicates. */
export function AppliedFilterItems({ items }: { items: AppliedFilterItem[] }) {
    if (!items.length) return null;
    return <div className="applied-filter-summary" role="group" aria-label="已应用筛选条件">
        <div className="applied-filter-summary-bar"><span className="applied-filter-label">已筛选</span>
            <div className="flex max-h-24 min-w-0 flex-wrap items-center gap-2 overflow-y-auto">
                {items.map(item => <span key={item.key} className="applied-filter-condition">
                    <span className="applied-filter-chip" title={`${item.label}：${item.value}`}>
                        <span className="applied-filter-field">{item.label}</span><span className="applied-filter-text">{item.value}</span>
                    </span>
                    {item.onRemove && <button type="button" className="applied-filter-more" aria-label={`清除${item.label}筛选`} onClick={item.onRemove}><IconX size={14} aria-hidden /></button>}
                </span>)}
            </div>
        </div>
    </div>;
}
