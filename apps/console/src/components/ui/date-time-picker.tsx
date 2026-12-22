/** Console date/time selection uses a Radix popover and keyboard calendar, always displaying UTC+08 wall time. */
import * as Popover from '@radix-ui/react-popover';
import { useState } from 'react';
import { Calendar } from './calendar';
import { Button } from './button';
import { Select } from './select';
import { IconCalendar, IconClock } from './icons';
import { dateInputValue } from '@/lib/utils';
import { cn } from '@/lib/utils';
const pad = (n: number) => String(n).padStart(2, '0');
const parts = (value: string) => {
    const source = value || dateInputValue(new Date(Date.now() + 3600000).toISOString());
    const [date, time] = source.split('T'); const [year, month, day] = date.split('-').map(Number);
    return { date: new Date(year, month - 1, day), hour: time?.slice(0, 2) || '00', minute: time?.slice(3, 5) || '00' };
};
export function DateTimePicker({ value, onChange, id, label, disabled, invalid, describedBy, className, required }: {
    value: string; onChange: (value: string) => void; id?: string; label: string; disabled?: boolean; invalid?: boolean; describedBy?: string; className?: string; required?: boolean;
}) {
    const [open, setOpen] = useState(false); const [draft, setDraft] = useState(() => parts(value)); const [month, setMonth] = useState(draft.date);
    const changeOpen = (next: boolean) => { if (next) { const current = parts(value); setDraft(current); setMonth(current.date); } setOpen(next); };
    const year = month.getFullYear();
    return <Popover.Root open={open} onOpenChange={changeOpen}>
        <Popover.Trigger asChild><Button id={id} className={cn('field date-time-trigger', className)} variant="secondary" disabled={disabled} aria-label={label} aria-required={required} aria-invalid={invalid || undefined} aria-describedby={describedBy}>
            <span className={value ? '' : 'muted-text'}>{value ? value.replace('T', ' ') : '选择日期与时间'}</span><IconCalendar aria-hidden="true" />
        </Button></Popover.Trigger>
        <Popover.Portal><Popover.Content align="start" sideOffset={6} collisionPadding={8} className="motion-popup console-date-popover surface-overlay z-[80] rounded-lg p-3 shadow-md" aria-label={`${label}选择器`}>
            <div className="mb-2 flex gap-2"><Select aria-label="年份" value={String(year)} onValueChange={(v) => setMonth(new Date(Number(v), month.getMonth(), 1))} options={Array.from({length: 21}, (_, i) => ({value:String(year - 10 + i),icon:IconCalendar,label:`${year - 10 + i} 年`}))} />
                <Select aria-label="月份" value={String(month.getMonth())} onValueChange={(v) => setMonth(new Date(year, Number(v), 1))} options={Array.from({length:12},(_, i)=>({value:String(i),icon:IconCalendar,label:`${i+1} 月`}))} /></div>
            <Calendar mode="single" required selected={draft.date} onSelect={(date) => setDraft({...draft,date})} month={month} onMonthChange={setMonth} />
            <div className="my-3 flex items-center gap-2"><span className="muted-text text-caption shrink-0">UTC+08</span><Select aria-label="小时" value={draft.hour} onValueChange={(hour) => setDraft({...draft,hour})} options={Array.from({length:24},(_,i)=>({value:pad(i),icon:IconClock,label:`${pad(i)} 时`}))} /><Select aria-label="分钟" value={draft.minute} onValueChange={(minute) => setDraft({...draft,minute})} options={Array.from({length:60},(_,i)=>({value:pad(i),icon:IconClock,label:`${pad(i)} 分`}))} /></div>
            <div className="flex justify-end gap-2"><Button variant="subtle" disabled={!value} onClick={() => {onChange('');setOpen(false);}}>清除时间</Button><Button onClick={() => { const d=draft.date; onChange(`${d.getFullYear()}-${pad(d.getMonth()+1)}-${pad(d.getDate())}T${draft.hour}:${draft.minute}`);setOpen(false); }}>确定时间</Button></div>
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}
