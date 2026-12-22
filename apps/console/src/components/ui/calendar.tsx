// Console's shadcn/ui Calendar uses React DayPicker with the shared locale and icon set.
import { DayPicker, type DayPickerProps } from 'react-day-picker';
import { zhCN } from 'react-day-picker/locale';
import 'react-day-picker/style.css';
import { IconChevronLeft, IconChevronRight } from './icons';
import { cn } from '@/lib/utils';

export function Calendar(props: DayPickerProps) {
    return <DayPicker
        locale={zhCN}
        showOutsideDays
        components={{ Chevron: ({ orientation }) => orientation === 'left'
            ? <IconChevronLeft aria-hidden="true" /> : <IconChevronRight aria-hidden="true" /> }}
        {...props}
        className={cn('console-calendar', props.className)}
    />;
}
