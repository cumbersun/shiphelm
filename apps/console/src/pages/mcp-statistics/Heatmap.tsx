import { useId, useRef, useState, type CSSProperties, type KeyboardEvent } from 'react';
import { Tooltip } from '@/components/ui/tooltip';
import { EmptyState } from '@/components/states';
import { display, type Row } from './data';
import './heatmap.css';

const weekdays = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'];
const countLevels = ['0 次', '1 次', '2–5 次', '6–20 次', '21+ 次'];
const durationLevels = ['0 秒', '<1 秒', '1–<10 秒', '10–<60 秒', '≥1 分'];

export function Heatmap({ rows, metric, onDay }: { rows: Row[]; metric: 'duration' | 'calls'; onDay: (day: string) => void }) {
    const duration = metric === 'duration';
    const levels = duration ? durationLevels : countLevels;
    const metricLabel = duration ? '累计调用耗时' : '调用次数';
    const [focusedDay, setFocusedDay] = useState('');
    const dayButtons = useRef<(HTMLButtonElement | null)[]>([]);
    const directions = useId();
    if (!rows.length) return <EmptyState />;

    // The daily report includes every date, including days with incomplete coverage.
    const start = String(rows[0].day);
    const end = String(rows[rows.length - 1].day);
    const offset = (new Date(start + 'T00:00:00Z').getUTCDay() + 6) % 7;
    const weekCount = Math.ceil((offset + rows.length) / 7);
    const months = new Map<number, number>();
    rows.forEach((r, index) => {
        const day = String(r.day);
        if (!index || day.endsWith('-01')) {
            months.set(Math.floor((index + offset) / 7), Number(day.slice(5, 7)));
        }
    });
    const focus = rows.some((r) => r.day === focusedDay) ? focusedDay : end;
    function moveDay(event: KeyboardEvent<HTMLButtonElement>, index: number) {
        const shift: Record<string, number> = { ArrowUp: -1, ArrowDown: 1, ArrowLeft: -7, ArrowRight: 7 };
        let next: number;
        if (event.key === 'Home') next = 0;
        else if (event.key === 'End') next = rows.length - 1;
        else if (Object.hasOwn(shift, event.key)) next = index + shift[event.key];
        else return;
        event.preventDefault();
        dayButtons.current[Math.max(0, Math.min(rows.length - 1, next))]?.focus();
    }

    return (
        <div
            className="stat-calendar"
            role="group"
            aria-label={`每日${metricLabel}，${start} 至 ${end}`}
            aria-describedby={directions}
        >
            <span id={directions} className="sr-only">
                上下方向键按日移动，左右方向键按周移动，回车查看当天明细。
            </span>
            <div className="stat-heat" style={{ '--calendar-weeks': weekCount } as CSSProperties}>
                {Array.from(months, ([week, month]) => (
                    <span
                        key={week}
                        aria-hidden="true"
                        className="stat-month"
                        style={{ gridColumn: week + 2, gridRow: 1 }}
                    >
                        {month}月
                    </span>
                ))}
                {[0, 2, 4, 6].map((day) => (
                    <span
                        key={day}
                        className="stat-weekday"
                        aria-hidden="true"
                        style={{ gridColumn: 1, gridRow: day + 2 }}
                    >
                        {weekdays[day]}
                    </span>
                ))}
                {rows.map((r, index) => {
                    const day = String(r.day);
                    const weekday = (index + offset) % 7;
                    const week = Math.floor((index + offset) / 7);
                    const count = Number(r.calls);
                    const ms = Number(r.total_duration_ms);
                    const level = duration
                        ? Number(ms > 0) + Number(ms >= 1000) + Number(ms >= 10000) + Number(ms >= 60000)
                        : Number(count > 0) + Number(count > 1) + Number(count > 5) + Number(count > 20);
                    const partial = (!r.complete && !count) || (duration && Number(r.timed) < count);
                    const calls = r.complete || count ? `调用 ${count} 次` : '调用次数未知';
                    const formatted = display(r, 'total_duration_ms');
                    const elapsed = formatted === '—' ? '耗时未知' : `累计耗时 ${formatted}`;
                    const label = `${day} ${weekdays[weekday]} · ${calls} · ${elapsed}` +
                        (duration && count ? ` · 已计时 ${r.timed ?? 0}/${count} 次` : '') +
                        (!r.complete ? ' · 采集覆盖不足' : '');
                    return (
                        <Tooltip key={day} label={label}>
                            <button
                                ref={(el) => {
                                    dayButtons.current[index] = el;
                                }}
                                className="stat-calendar-cell"
                                data-level={level}
                                data-partial={partial || undefined}
                                style={{ gridRow: weekday + 2, gridColumn: week + 2 }}
                                aria-label={label}
                                tabIndex={day === focus ? 0 : -1}
                                onFocus={() => setFocusedDay(day)}
                                onKeyDown={(event) => moveDay(event, index)}
                                onClick={() => onDay(day)}
                            />
                        </Tooltip>
                    );
                })}
            </div>
            <div className="stat-calendar-key" aria-label={metricLabel + '色阶'}>
                {levels.map((text, level) => (
                    <span key={text}>
                        <i aria-hidden="true" data-level={level} />
                        {text}
                    </span>
                ))}
                <span>
                    <i aria-hidden="true" data-partial />
                    数据不完整
                </span>
            </div>
        </div>
    );
}
