import { useState } from 'react';
import * as Popover from '@radix-ui/react-popover';
import type { DateRange } from 'react-day-picker';
import { Calendar } from '@/components/ui/calendar';
import { Button } from '@/components/ui/button';
import { IconCalendar } from '@/components/ui/icons';
import { offsetDay } from './shared';

const presets = [7, 30, 90];
const parseDay = (iso: string) => new Date(iso + 'T12:00:00');
const formatDay = (d: Date) => [
    d.getFullYear(), String(d.getMonth() + 1).padStart(2, '0'), String(d.getDate()).padStart(2, '0'),
].join('-');

type Props = {
    range: string;
    from: string;
    to: string;
    today: string;
    onChange: (range: string, from: string, to: string) => void;
};

export function DateRangeFilter({ range, from, to, today, onChange }: Props) {
    const [open, setOpen] = useState(false);
    const [draft, setDraft] = useState<DateRange>();
    const first = draft?.from;
    const triggerLabel = range === 'custom' ? `${from} 至 ${to}` : `近 ${range} 天`;
    function apply(nextRange: string, start: string, end: string) {
        onChange(nextRange, start, end);
        setOpen(false);
    }

    return <Popover.Root open={open} onOpenChange={(next) => { setDraft(undefined); setOpen(next); }}>
        <Popover.Trigger asChild>
            <Button size="sm" variant="secondary" className="ml-auto" aria-label={`统计时段：${triggerLabel}`}>
                <IconCalendar aria-hidden="true" />{triggerLabel}
            </Button>
        </Popover.Trigger>
        <Popover.Portal>
            <Popover.Content aria-label="选择统计时段" align="end" sideOffset={6} collisionPadding={8}
                className="motion-popup console-date-popover stat-range-popover surface-overlay z-[80] rounded-lg p-3 shadow-md">
                <div className="mb-2 flex gap-2">
                    {presets.map((days) => <Button key={days} size="sm" variant={range === String(days) ? 'default' : 'subtle'}
                        aria-pressed={range === String(days)} onClick={() => apply(String(days), offsetDay(today, 1 - days), today)}>
                        近 {days} 天
                    </Button>)}
                </div>
                <div className="mb-2 text-caption text-muted-foreground" aria-live="polite">
                    {first ? `${formatDay(first)} · 请选择结束日期` : '选择起止日期，最多 91 天'}
                </div>
                <Calendar mode="range" required resetOnSelect autoFocus
                    defaultMonth={parseDay(to)} selected={draft ?? { from: parseDay(from), to: parseDay(to) }}
                    disabled={first ? [
                        { before: parseDay(offsetDay(formatDay(first), -90)) },
                        { after: parseDay(offsetDay(formatDay(first), 90)) },
                    ] : undefined}
                    onSelect={(next) => {
                        if (next.from && next.to) apply('custom', formatDay(next.from), formatDay(next.to));
                        else setDraft(next);
                    }}
                />
            </Popover.Content>
        </Popover.Portal>
    </Popover.Root>;
}
