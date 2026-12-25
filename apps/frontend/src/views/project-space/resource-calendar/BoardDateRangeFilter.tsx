/**
 * @file src/views/project-space/resource-calendar/BoardDateRangeFilter.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 看板日期范围筛选触发器与快捷区间（本周/本月/2周内等），被 ResourceCalendarBoard.tsx 引用。
 * @owner miquel-fe
 */
import { useEffect, useState } from 'react';
import type { Dayjs } from 'dayjs';
import dayjs from 'dayjs';
import { DateRangePickerDesktop } from '@/ui/DatePicker';
import { IconCalendar } from '@/ui/icons';
import { boardDateRangeShortcuts } from './types';
import { getBoardShortcutDateRange } from './utils';

export function BoardDateRangeFilter({
    value,
    onChange,
    triggerVariant = 'filterTag',
}: {
    value: [Dayjs, Dayjs] | null;
    onChange: (value: [Dayjs, Dayjs]) => void;
    triggerVariant?: 'filterTag' | 'summary';
}) {
    const toDateRangeValue = (range: [Dayjs, Dayjs] | null): [Date | null, Date | null] => (
        range ? [range[0].toDate(), range[1].toDate()] : [null, null]
    );
    const [draftValue, setDraftValue] = useState<[Date | null, Date | null]>(() => toDateRangeValue(value));

    useEffect(() => {
        setDraftValue(toDateRangeValue(value));
    }, [value]);

    const applyRange = (nextRange: [Dayjs, Dayjs]) => {
        setDraftValue([nextRange[0].toDate(), nextRange[1].toDate()]);
        onChange(nextRange);
    };

    return (
        <DateRangePickerDesktop
            value={draftValue}
            locale="zh"
            inputFormat={triggerVariant === 'summary' ? 'YYYY-MM-DD' : 'YYYY/MM/DD'}
            allowSingleDateInRange
            withClear={false}
            withinPortal
            zIndex={320}
            dropdownPosition="bottom-start"
            popoverOffset={4}
            h={32}
            w={triggerVariant === 'summary' ? 'auto' : 272}
            targetComponent={triggerVariant === 'summary' ? BoardDateSummaryTrigger : BoardDateRangeTrigger}
            onDropdownOpen={() => setDraftValue(toDateRangeValue(value))}
            onDropdownClose={() => {
                if (!draftValue[0] || !draftValue[1]) {
                    setDraftValue(toDateRangeValue(value));
                }
            }}
            footerSection={(
                <div className="resource-calendar-board-date-shortcuts">
                    {boardDateRangeShortcuts.map((shortcut) => (
                        <button
                            key={shortcut.key}
                            type="button"
                            className="resource-calendar-board-date-shortcut"
                            onClick={() => applyRange(getBoardShortcutDateRange(shortcut.key))}
                        >
                            {shortcut.label}
                        </button>
                    ))}
                </div>
            )}
            onChange={(nextValue) => {
                setDraftValue(nextValue);
                if (nextValue?.[0] && nextValue[1]) {
                    onChange([dayjs(nextValue[0]), dayjs(nextValue[1])]);
                }
            }}
        />
    );
}

function BoardDateSummaryTrigger({ value }: { value?: string }) {
    return (
        <span className="applied-filter-chip" title="编辑日期筛选">
            <IconCalendar size={14} stroke={1.5} aria-hidden />
            <span className="applied-filter-field">日期</span>
            <span className="applied-filter-text">{value?.split(',').map(part => part.trim()).join(' 至 ') || '选择日期范围'}</span>
        </span>
    );
}

function BoardDateRangeTrigger({
    value,
    onClick,
    'data-dropdown-open': dropdownOpen,
}: {
    value?: string;
    onClick?: () => void;
    'data-dropdown-open'?: boolean;
}) {
    return (
        <div
            className="resource-calendar-board-date-filter"
            data-dropdown-open={dropdownOpen}
            onClick={onClick}
        >
            <IconCalendar size={14} stroke={1.5} aria-hidden />
            <span>{value?.split(',').join('  -  ') || '选择日期范围'}</span>
        </div>
    );
}
