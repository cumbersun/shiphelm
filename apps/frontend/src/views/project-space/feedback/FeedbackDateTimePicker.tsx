import { DateTimePickerDesktop } from '@/ui/DatePicker';
import dayjs from 'dayjs';
import { useEffect } from 'react';

const DATE_TIME_FORMAT = 'YYYY-MM-DD HH:mm:ss';

export function feedbackDateTimeDisplay(value: string) {
    const date = value ? dayjs(value) : null;
    return date?.isValid() ? date.format(DATE_TIME_FORMAT) : value;
}

function focusCalendar(marker: HTMLSpanElement | null) {
    // The calendar is portaled outside the modal's keyboard focus scope.
    marker?.closest('[role="dialog"]')?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus();
}

/** Confirm a date and time together; closing the calendar does not save a partial selection. */
export function FeedbackDateTimePicker({ label, value, disabled, autoFocusCalendar, onChange, onDismiss }: {
    label: string; value: string; disabled: boolean; autoFocusCalendar?: boolean;
    onChange: (value: string) => void; onDismiss: (cancelled?: boolean) => void;
}) {
    const date = value ? dayjs(value) : null;
    useEffect(() => {
        if (disabled) return;
        // The calendar is a portal: consume Escape before the enclosing drawer's native listener.
        const cancel = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.isComposing) return;
            event.preventDefault(); event.stopPropagation(); onDismiss(true);
        };
        window.addEventListener('keydown', cancel, true);
        return () => window.removeEventListener('keydown', cancel, true);
    }, [disabled, onDismiss]);
    return <div className="flex min-w-0 flex-1 items-center gap-1">
        <DateTimePickerDesktop
            locale="zh" inputFormat={DATE_TIME_FORMAT} withSeconds confirmLabel="确定"
            value={date?.isValid() ? date.toDate() : null} disabled={disabled}
            initiallyOpened withinPortal zIndex={1300} dropdownPosition="bottom-end" popoverOffset={4}
            h={24} w="100%"
            footerSection={autoFocusCalendar ? <span hidden ref={focusCalendar} /> : undefined}
            targetComponent={({ value: displayValue }) => <span aria-label={label}
                className="block h-6 w-full min-w-0 truncate text-left text-[12px] font-medium leading-6"
                title={displayValue || undefined}>{displayValue || '选择日期时间'}</span>}
            onChange={(next) => onChange(next ? dayjs(next).format(DATE_TIME_FORMAT) : '')}
            onDropdownClose={() => onDismiss()}
        />
        {value ? <button type="button" aria-label={`清除${label}`} disabled={disabled}
            className="h-5 w-5 shrink-0 rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary)]"
            onClick={() => onChange('')}>×</button> : null}
    </div>;
}
