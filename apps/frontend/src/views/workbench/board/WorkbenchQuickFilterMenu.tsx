import { useState } from 'react';
import { Filter } from 'lucide-react';
import { SelectItemCheckIcon } from '@gate/gate-ui';
import { PopupMenu } from '@/ui/PopupMenu';
import { SelectChevronIcon } from '@/ui/SelectChevronIcon';

export interface WorkbenchQuickFilterOption<Key extends string> {
    key: Key;
    label: string;
}

interface WorkbenchQuickFilterMenuProps<Key extends string> {
    options: readonly WorkbenchQuickFilterOption<Key>[];
    value: string;
    /** 再次点击已选中的项传 null，由调用方回到默认值。 */
    onSelect: (key: Key | null) => void;
}

/** 工作台单选快捷筛选：看板与待回复消息共用同一套触发器和菜单样式。 */
export function WorkbenchQuickFilterMenu<Key extends string>({ options, value, onSelect }: WorkbenchQuickFilterMenuProps<Key>) {
    const [open, setOpen] = useState(false);
    return (
        <PopupMenu open={open} onOpenChange={setOpen}>
            <PopupMenu.Trigger asChild><button type="button" aria-label="筛选" className="flex h-[28px] w-auto shrink-0 cursor-pointer items-center justify-between gap-2 rounded-full border-0 bg-[var(--color-cmpt-input,var(--color-bg-secondary))] px-2 text-[14px] font-medium leading-[18px] text-[var(--color-text-text-primary)]"><Filter size={14} aria-hidden="true" className="shrink-0" /><span className="whitespace-nowrap text-left">{options.find((option) => option.key === value)?.label ?? '筛选'}</span><SelectChevronIcon opened={open} className="!size-[14px]" /></button></PopupMenu.Trigger>
            <PopupMenu.Content size="sm" align="end" styles={{ content: { width: 'max-content', minWidth: 'var(--radix-popover-trigger-width)' } }} classNames={{ item: 'flex h-10 w-full cursor-pointer items-center rounded-[6px] border-0 bg-transparent px-2 text-left text-[14px] text-[var(--color-text-text-primary)] hover:bg-[var(--color-cmpt-input)]', label: 'w-full' }} menu={options.map((option) => ({ key: option.key, label: <span className="flex w-full items-center justify-between gap-2"><span className="min-w-0 flex-1 whitespace-nowrap">{option.label}</span><span className="flex size-4 shrink-0 items-center justify-center">{value === option.key ? <SelectItemCheckIcon checked size={16} color="var(--color-text-text-primary)" /> : null}</span></span>, onClick: () => onSelect(value === option.key ? null : option.key) }))} />
        </PopupMenu>
    );
}
