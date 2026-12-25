import { forwardRef, type ElementRef } from 'react';
import {
    DatePickerDesktop,
    DateRangePickerDesktop,
    DateTimePickerDesktop,
    DateTimeRangePickerDesktop,
    type DatePickerDesktopProps,
    type DateRangePickerDesktopProps,
} from '@/ui/DatePicker';

type ManagementDatePickerProps = Omit<
    DatePickerDesktopProps,
    'value' | 'onChange' | 'onClear' | 'locale' | 'inputFormat'
> & {
    value?: Date | null;
    withTime?: boolean;
    onChange?: (value: Date | null) => void;
};

type ManagementDateRangePickerProps = Omit<
    DateRangePickerDesktopProps,
    'value' | 'onChange' | 'onClear' | 'locale'
> & {
    value?: [Date | null, Date | null] | null;
    withTime?: boolean;
    onChange?: (value: [Date | null, Date | null] | null) => void;
};

export const ManagementDatePicker = forwardRef<ElementRef<typeof DatePickerDesktop>, ManagementDatePickerProps>(({
    value,
    withTime = false,
    onChange,
    placeholder = withTime ? '日期和时间' : '年 / 月 / 日',
    ...props
}, ref) => {
    const Picker = withTime ? DateTimePickerDesktop : DatePickerDesktop;
    return (
        <Picker
            ref={ref}
            locale="zh"
            inputFormat={withTime ? 'YYYY/MM/DD HH:mm:ss' : 'YYYY/MM/DD'}
            {...(withTime ? { withSeconds: true } : {})}
            placeholder={placeholder}
            type="primary"
            size="md"
            h="40px"
            w="100%"
            r="6px"
            px="8px"
            fz="14px"
            fw={500}
            placeholderFw={400}
            withClear
            withinPortal={false}
            {...props}
            value={value ?? null}
            onChange={(nextValue) => onChange?.(nextValue)}
            onClear={() => onChange?.(null)}
        />
    );
});

export const ManagementDateRangePicker = forwardRef<ElementRef<typeof DateRangePickerDesktop>, ManagementDateRangePickerProps>(({
    value,
    withTime = false,
    onChange,
    placeholder = withTime ? '开始时间 - 结束时间' : '开始日期 - 结束日期',
    endTimePlaceholder = withTime ? '结束时间' : '结束日期',
    allowSingleDateInRange = true,
    ...props
}, ref) => {
    const Picker = withTime ? DateTimeRangePickerDesktop : DateRangePickerDesktop;
    return (
        <Picker
            ref={ref}
            locale="zh"
            inputFormat={withTime ? 'YYYY/MM/DD HH:mm:ss' : 'YYYY/MM/DD'}
            {...(withTime ? { withSeconds: true } : {})}
            placeholder={placeholder}
            endTimePlaceholder={endTimePlaceholder}
            type="primary"
            size="md"
            h="40px"
            w="100%"
            r="6px"
            px="8px"
            fz="14px"
            fw={500}
            placeholderFw={400}
            withClear
            withinPortal={false}
            allowSingleDateInRange={allowSingleDateInRange}
            {...props}
            value={value ?? [null, null]}
            onChange={(nextValue) => onChange?.(nextValue)}
            onClear={() => onChange?.(null)}
        />
    );
});
