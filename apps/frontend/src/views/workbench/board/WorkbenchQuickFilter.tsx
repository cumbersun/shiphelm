import { useId, useRef, useState, type KeyboardEvent } from 'react';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { ManagementFilterIcon } from '@/components/advanced-entity/ManagementToolbarIcons';
import { InlineLoading } from '@/ui/InlineLoading';
import { PopupMenu } from '@/ui/PopupMenu';
import { SelectChevronIcon } from '@/ui/SelectChevronIcon';
import { IconCheck } from '@/ui/icons';
import type { WorkbenchQuickFilter as FilterValue } from './workbenchFilterContracts';

const OPTIONS: { key: FilterValue; label: string; heading?: string }[] = [
    { key: 'all', label: '全部' },
    { key: 'task', label: '仅看任务', heading: '类型' },
    { key: 'bug', label: '仅看 Bug' },
    { key: 'unscheduled', label: '未排期任务', heading: '排期与时间' },
    { key: 'overdue', label: '已逾期任务' },
    { key: 'due_today', label: '今日到期' },
    { key: 'starts_today', label: '今日开始' },
];

export function WorkbenchQuickFilter({ value, pending, onChange }: {
    value: FilterValue;
    pending: boolean;
    onChange: (value: FilterValue) => void;
}) {
    const [open, setOpen] = useState(false);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const optionRefs = useRef<Array<HTMLButtonElement | null>>([]);
    const descriptionId = useId();
    const label = OPTIONS.find(option => option.key === value)!.label;
    const select = (next: FilterValue) => {
        onChange(next);
        setOpen(false);
    };
    const navigate = (event: KeyboardEvent<HTMLDivElement>) => {
        const current = optionRefs.current.findIndex(button => button === document.activeElement);
        let next: number;
        switch (event.key) {
            case 'ArrowDown': next = (current + 1) % OPTIONS.length; break;
            case 'ArrowUp': next = (current - 1 + OPTIONS.length) % OPTIONS.length; break;
            case 'Home': next = 0; break;
            case 'End': next = OPTIONS.length - 1; break;
            default: return;
        }
        event.preventDefault();
        optionRefs.current[next]?.focus();
    };

    return <div className="workbench-quick-filter">
        <span id={descriptionId} className="sr-only">当前筛选：{label}{pending ? '，正在更新' : ''}</span>
        <PopupMenu open={open} onOpenChange={setOpen}>
            <PopupMenu.Trigger asChild>
                <button ref={triggerRef} type="button"
                    aria-label="筛选" aria-describedby={descriptionId} aria-busy={pending || undefined}
                    title={value === 'all' ? '筛选' : `筛选：${label}`}
                    className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} workbench-filter-trigger`}
                    data-filter-active={value !== 'all' || undefined}>
                    {pending ? <InlineLoading size={14} aria-hidden="true" /> : <ManagementFilterIcon />}
                    <span className="workbench-filter-label">{value === 'all' ? '筛选' : `筛选：${label}`}</span>
                    <SelectChevronIcon opened={open} className="!size-[14px]" />
                </button>
            </PopupMenu.Trigger>
            <PopupMenu.Content size="sm" align="end" aria-label="工作台快捷筛选"
                styles={{ content: { width: 220, minWidth: 0, maxWidth: 'calc(100vw - 32px)', maxHeight: 'var(--radix-popover-content-available-height)', overflowY: 'auto' } }}
                onOpenAutoFocus={event => {
                    event.preventDefault();
                    optionRefs.current[OPTIONS.findIndex(option => option.key === value)]?.focus();
                }}
                popupRender={() => <div data-workbench-tour="filters" role="menu" aria-label="快捷筛选（单选）" onKeyDown={navigate}>
                    {OPTIONS.map((option, index) => <div key={option.key} role="presentation">
                        {option.heading && <div className="workbench-filter-heading" role="presentation">{option.heading}</div>}
                        <button ref={element => { optionRefs.current[index] = element; }} type="button"
                            role="menuitemradio" aria-checked={value === option.key}
                            className="workbench-filter-option" onClick={() => select(option.key)}>
                            <span>{option.label}</span>
                            <span className="workbench-filter-check">{value === option.key && <IconCheck size={14} stroke={1.5} aria-hidden="true" />}</span>
                        </button>
                    </div>)}
                </div>} />
        </PopupMenu>
    </div>;
}
