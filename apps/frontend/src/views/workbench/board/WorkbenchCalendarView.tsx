import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import * as Popover from '@radix-ui/react-popover';
import dayjs from 'dayjs';
import { DateRangePickerDesktop, type DateRangePickerRef } from '@/ui/DatePicker';
import type { BoardCard, BoardColumn } from '@/api/workbenchApi';
import { EmptyState } from '@/ui/EmptyState';
import { IconCalendar, IconChevronDown, IconChevronRight, IconGripVertical, IconLoader2 } from '@/ui/icons';
import { RequirementPriorityValue } from '@/views/requirement-lifecycle/RequirementFieldValue';
import { RequirementDocumentIcon } from '@/views/requirement-lifecycle/RequirementDocumentIcon';
import { taskProgressStatusLabel, taskProgressTone } from '@/utils/taskProgressPresentation';
import { workbenchCardProgress } from './workbenchProgressPresentation';
import { BOARD_COLUMNS } from './boardModel';
import { ItemNumber, ItemRank, ItemType, ScheduleField } from './WorkbenchViewFields';
import { advice, aiReview, itemNumber, canSchedule, cardKey, calendarDatesOf, datesOf, deadlineOnly, layoutWeekPreview, periodWeeks, rangeWeeks, saveDates, shiftDay, statusLabel, today, type Dates, type SaveSchedule } from './workbenchViewModel';
import { useWorkbenchCalendarDrag } from './useWorkbenchCalendarDrag';
import { calendarPeriodSummary } from './calendarPeriodSummary';

type Undo = { card: BoardCard; beforeStart?: string; beforeEnd?: string };
const weekdays = ['一', '二', '三', '四', '五', '六', '日'];
function CalendarPriority({ priority }: { priority: BoardCard['priority'] }) {
    return <span className="wbv-calendar-priority">{priority === 'P0' || priority === 'P1' || priority === 'P2' || priority === 'P3'
        ? <RequirementPriorityValue priority={priority} /> : <span className="wbv-number">{priority || '—'}</span>}</span>;
}
function CalendarAdvice({ card }: { card: BoardCard }) {
    const progress = workbenchCardProgress(card);
    if (!progress) return null;
    const invalid = card.kind === 'bug' && progress.calculationState !== 'VALID';
    const label = invalid ? progress.calculationState === 'DATA_ERROR' ? '判断信息异常' : '正在更新判断' : taskProgressStatusLabel(progress);
    const tone = taskProgressTone(invalid ? 'NONE' : progress.urgency);
    return <small className="wbv-bar-ai wbv-clip" style={{ color: tone.color }}>
        AI · {label}
        {!invalid && <span className="wbv-advice-detail"> · {progress.actionText || (card.kind === 'task' ? '按计划推进' : '')}</span>}
        {progress.calculationState === 'WAITING_AI_RESULT' && <span> · 更新中</span>}
    </small>;
}
function periodTitle(anchor: string, days: string[], month: boolean) {
    if (month) return dayjs(anchor).format('YYYY 年 M 月');
    return dayjs(days[0]).format('YYYY 年 M 月 D 日') + ' – ' + dayjs(days[6]).format(days[0].slice(0, 7) === days[6].slice(0, 7) ? 'D 日' : 'YYYY 年 M 月 D 日');
}
function CalendarPopup({ trigger, label, open, onChange, children, wide = false }: {
    trigger: ReactNode; label: string; open: boolean; onChange: (open: boolean) => void; children: ReactNode; wide?: boolean;
}) {
    return <Popover.Root open={open} onOpenChange={onChange}><Popover.Trigger asChild>{trigger}</Popover.Trigger>
        <Popover.Portal><Popover.Content className={`wbv-pop wbv-calendar-pop${wide ? ' wbv-unscheduled-pop' : ''}`} aria-label={label} align="end" sideOffset={6} collisionPadding={8}>
            <div className="wbv-pop-heading">{label}<Popover.Close aria-label="关闭浮层">×</Popover.Close></div>{children}
        </Popover.Content></Popover.Portal></Popover.Root>;
}
interface CalendarProps {
    columns: BoardColumn[]; busy: boolean; save: SaveSchedule; onOpen: (card: BoardCard) => void;
    loading?: boolean; loadFailed?: boolean; readOnly?: boolean; searchControl?: ReactNode; filterControl?: ReactNode;
}
export function WorkbenchCalendarView({ scope, ...props }: CalendarProps & { scope: string }) {
    const [anchor, setAnchor] = useState(today);
    const [month, setMonth] = useState(false);
    const [range, setRange] = useState<Dates | null>(null);
    return <CalendarPeriod key={scope} {...props} {...{ anchor, setAnchor, month, setMonth, range, setRange }} />;
}
function CalendarPeriod({ columns, busy, save, onOpen, anchor, setAnchor, month, setMonth, range, setRange, loading, loadFailed, searchControl, filterControl, readOnly = false }: CalendarProps & {
    anchor: string; setAnchor: (day: string) => void; month: boolean; setMonth: (value: boolean) => void; range: Dates | null; setRange: (value: Dates | null) => void;
}) {
    const [popup, setPopup] = useState('');
    const rangePicker = useRef<DateRangePickerRef>(null);
    const [rangeDraft, setRangeDraft] = useState<[Date | null, Date | null]>([null, null]);
    const [undo, setUndo] = useState<Undo | null>(null);
    const [flash, setFlash] = useState('');
    const [failure, setFailure] = useState('');
    const writing = useRef(false);
    const listScroll = useRef(0);
    const items = useMemo(() => columns.flatMap(c => c.groups.flatMap(g => g.cards.map(card => ({ card, ...calendarDatesOf(card) })))), [columns]);
    const requirementTitles = useMemo(() => new Map(columns.flatMap(column => column.groups.flatMap(group => group.cards.map(card => [
        cardKey(card), card.parentRequirementTitle?.trim() || (card.source === 'independent' ? '临时任务' : group.requirementTitle?.trim() || '未关联需求'),
    ] as const)))), [columns]);
    const undated = useMemo(() => items.filter(i => i.card.kind !== 'bug' && !aiReview(i.card) && !i.start && !i.end), [items]);
    const summary = useMemo(() => calendarPeriodSummary(items, anchor, month, range), [items, anchor, month, range]);
    const incomplete = loading || columns.some(column => column.hasMore);
    const otherLabel = range ? '其他日期' : month ? '其他月份' : '其他周';
    const compact = range ? rangeWeeks(range).length > 1 : month;
    const refDay = today();
    const saveWithFeedback: SaveSchedule = async (card, start, end) => {
        setUndo(null);
        setFailure('');
        const result = await save(card, start, end);
        setFlash(cardKey(card));
        if (result.updatedAt) setUndo({ card: { ...card, updatedAt: result.updatedAt }, beforeStart: card.scheduleStart, beforeEnd: card.scheduleEnd });
        return result;
    };
    async function persist(card: BoardCard, after: Dates) {
        const before = datesOf(card);
        if (busy || writing.current || !canSchedule(card) || (after.start === before.start && after.end === before.end)) return;
        writing.current = true;
        try { await saveDates(saveWithFeedback, card, after); }
        catch { setFailure('排期保存失败，已恢复原排期'); }
        finally { writing.current = false; }
    }
    async function restore() {
        if (!undo || busy || writing.current) return;
        writing.current = true;
        try {
            await save(undo.card, undo.beforeStart, undo.beforeEnd);
            setFlash(cardKey(undo.card));
        } catch { setFailure('撤销失败，请刷新后查看最新排期'); }
        finally { writing.current = false; setUndo(null); }
    }
    const drag = useWorkbenchCalendarDrag({ busy: busy || readOnly, onSave: persist, onTray: open => setPopup(open ? 'unscheduled' : '') });
    const resizing = drag.preview?.action === 'start' || drag.preview?.action === 'end' ? drag.preview : null;
    const gridRef = useRef<HTMLDivElement>(null);
    const previousPositions = useRef(new Map<string, number>());
    const weeks = useMemo(() => (range ? rangeWeeks(range) : periodWeeks(anchor, month)).map(days => {
        const layout = layoutWeekPreview(items.filter(item => !range || (item.start || item.end) <= range.end && (item.end || item.start) >= range.start), days, compact, drag.preview);
        if (!range) return { days, ...layout };
        const first = Math.max(0, days.findIndex(day => day >= range.start));
        const last = days.filter(day => day <= range.end).length - 1;
        return { days, ...layout,
            segments: layout.segments.map(segment => ({ ...segment, from: Math.max(first, segment.from), to: Math.min(last, segment.to) })).filter(segment => segment.from <= segment.to),
            byDay: layout.byDay.map((entries, i) => i < first || i > last ? [] : entries),
        };
    }), [anchor, month, range, compact, items, drag.preview]);
    useLayoutEffect(() => {
        const positions = new Map<string, number>();
        for (const node of gridRef.current?.querySelectorAll<HTMLElement>('[data-wbv-key]') ?? []) {
            const key = node.dataset.wbvKey!;
            const top = node.offsetTop + ((node.offsetParent as HTMLElement | null)?.offsetTop ?? 0);
            positions.set(key, top);
            const before = previousPositions.current.get(key);
            if (before === undefined || before === top || node.dataset.resizing || node.dataset.dragging
                || window.matchMedia('(prefers-reduced-motion: reduce)').matches) continue;
            node.getAnimations?.().forEach(animation => animation.cancel());
            node.animate?.([{ transform: `translateY(${before - top}px)` }, { transform: 'translateY(0)' }],
                { duration: 160, easing: 'cubic-bezier(.2,.8,.2,1)' });
        }
        previousPositions.current = positions;
    }, [weeks]);
    const visibleDays = weeks[0].days;
    const rangeTitle = range ? `${dayjs(range.start).format('YYYY/MM/DD')} – ${dayjs(range.end).format('YYYY/MM/DD')}` : periodTitle(anchor, visibleDays, month);
    const inRange = (day: string) => !range || day >= range.start && day <= range.end;
    function resetRange() { setRange(null); setPopup(''); rangePicker.current?.closeDropdown(); }
    useEffect(() => {
        if (!undo) return;
        const timer = window.setTimeout(() => setUndo(null), 8000);
        return () => window.clearTimeout(timer);
    }, [undo]);
    useEffect(() => {
        if (!flash) return;
        const timer = window.setTimeout(() => setFlash(''), 1100);
        return () => window.clearTimeout(timer);
    }, [flash, undo]);
    function openCard(card: BoardCard) {
        if (!drag.allowClick()) return;
        setPopup('');
        onOpen(card);
    }
    function entries(cards: BoardCard[], unscheduled: boolean) {
        return <div className="wbv-entries" {...(readOnly ? { inert: '' } : {})} ref={unscheduled ? node => {
            if (node) node.scrollTop = listScroll.current;
        } : undefined} onScroll={unscheduled ? e => { listScroll.current = e.currentTarget.scrollTop; } : undefined}>
            {cards.map(card => <div className="wbv-entry" key={cardKey(card)}>
                <button className="wbv-entry-title" data-draggable={unscheduled && canSchedule(card) || undefined}
                    onPointerDown={e => { if (unscheduled) drag.begin(e, card, 'schedule'); }} onClick={() => openCard(card)}>
                    {unscheduled && canSchedule(card) && <IconGripVertical size={14} />}<ItemType card={card} />
                    <span className="wbv-entry-main">{unscheduled ? <>
                        <span className="wbv-clip" title={card.title}>{card.title}</span>
                        <span className="wbv-entry-requirement" title={requirementTitles.get(cardKey(card))}>
                            <RequirementDocumentIcon size={14} /><span className="wbv-clip">{requirementTitles.get(cardKey(card))}</span>
                        </span>
                    </> : <><span className="wbv-clip" title={card.title}>{card.title}</span>
                        <small><ItemNumber card={card} /> {statusLabel(card)} · {(card.assignees ?? [card.assignee]).map(u => u.name).filter(Boolean).join('、')} · <CalendarPriority priority={card.priority} /></small></>}</span>
                    {unscheduled && <span className="wbv-entry-meta">{statusLabel(card)}<CalendarPriority priority={card.priority} /><ItemRank card={card} /></span>}
                </button>
                {unscheduled && <ScheduleField card={card} save={saveWithFeedback} disabled={busy} />}
            </div>)}
            {!cards.length && <EmptyState variant="compact" />}
        </div>;
    }
    function navigate(n: number) {
        setPopup('');
        if (range) {
            const offset = (dayjs(range.end).diff(dayjs(range.start), 'day') + 1) * n;
            const next = { start: shiftDay(range.start, offset), end: shiftDay(range.end, offset) };
            setRange(next); setAnchor(next.start); return;
        }
        setAnchor(month ? dayjs(anchor).add(n, 'month').format('YYYY-MM-DD') : shiftDay(anchor, 7 * n));
    }
    return <section className="wbv-calendar" aria-label="事项日历">
        <div className="wbv-calendar-tools" role="group" aria-label="日历工具栏">
            {searchControl}
            <button className="wbv-icon wbv-prev" aria-label={range ? '上一时间段' : month ? '上个月' : '上一周'} onClick={() => navigate(-1)}><IconChevronRight size={16} /></button>
            <span className="wbv-range-picker"><DateRangePickerDesktop ref={rangePicker} locale="zh" inputFormat="YYYY/MM/DD" withinPortal zIndex={1300}
                dropdownPosition="bottom-start" popoverOffset={6} allowSingleDateInRange hideIcons h="auto" w="auto"
                value={rangeDraft} onDropdownOpen={() => {
                    setPopup('');
                    const start = range?.start || (month ? dayjs(anchor).startOf('month').format('YYYY-MM-DD') : visibleDays[0]);
                    const end = range?.end || (month ? dayjs(anchor).endOf('month').format('YYYY-MM-DD') : visibleDays[6]);
                    setRangeDraft([dayjs(start).toDate(), dayjs(end).toDate()]);
                }}
                onChange={dates => {
                    setRangeDraft(dates);
                    if (!dates[0] || !dates[1]) return;
                    const selected = dates.map(date => dayjs(date).format('YYYY-MM-DD')).sort();
                    setRange({ start: selected[0], end: selected[1] }); setAnchor(selected[0]);
                    rangePicker.current?.closeDropdown();
                }}
                targetComponent={() => <span className="wbv-control wbv-range-trigger"><span className="sr-only">选择时间范围：</span><span>{rangeTitle}</span><IconChevronDown size={14} /></span>}
            /></span>
            <button className="wbv-icon" aria-label={range ? '下一时间段' : month ? '下个月' : '下一周'} onClick={() => navigate(1)}><IconChevronRight size={16} /></button>
            <button className="wbv-control" onClick={() => { resetRange(); setAnchor(refDay); }}>今天</button>{filterControl}<div className="wbv-spacer" />
            {incomplete ? loadFailed ? <span className="wbv-hint" role="status">事项尚未加载完整，请在下方重试</span>
                : <button className="wbv-control wbv-other-periods" disabled aria-busy="true" aria-label={`${otherLabel}，加载中`}>
                    {otherLabel} · <span role="status" aria-label="加载中"><IconLoader2 size={14} aria-hidden="true" className="animate-spin motion-reduce:animate-none" /></span>
                </button>
                : summary.outsideCount > 0 && <CalendarPopup label={`${otherLabel}的事项 · ${summary.outsideCount} 项`} open={popup === 'periods'} onChange={open => setPopup(open ? 'periods' : '')}
                    trigger={<button className="wbv-control wbv-other-periods">{otherLabel} · {summary.outsideCount}</button>}>
                    <div className="wbv-period-options">
                        {([{ label: '此前', periods: summary.before }, { label: '之后', periods: summary.after }]).map(group => group.periods.length > 0 && <section key={group.label}>
                            <div className="wbv-hint">{group.label}</div>
                            {group.periods.map(period => <button key={period.start} className="wbv-period-option" onClick={() => { resetRange(); setAnchor(period.start); }}>
                                <span>{period.label}</span><span>{period.count} 项 <IconChevronRight size={13} /></span>
                            </button>)}
                        </section>)}
                    </div>
                    <p className="wbv-period-note">按当前筛选统计，已完成事项仅含近 7 天。跨期事项会出现在多个周期，总数按事项去重。</p>
                </CalendarPopup>}
            <CalendarPopup wide label={`未排期 · ${undated.length}`} open={popup === 'unscheduled'} onChange={open => setPopup(open ? 'unscheduled' : '')}
                trigger={<button className="wbv-control wbv-unscheduled"><IconCalendar size={15} />未排期 · {undated.length}</button>}>
                {undated.some(i => canSchedule(i.card)) && <p className="wbv-hint">拖到日历安排日期，也可以直接编辑排期。</p>}
                {entries(undated.map(i => i.card), true)}
            </CalendarPopup>
            <div className="wbv-switch" role="group" aria-label="日历范围">{['周','月'].map((label, i) => <button key={label} aria-pressed={!range && month === !!i}
                onClick={() => { setMonth(!!i); resetRange(); }}>{label}</button>)}</div>
        </div>
        {failure && <div className="wbv-inline-error" role="alert">{failure}<button onClick={() => setFailure('')}>关闭</button></div>}
        <div className="wbv-legend">{BOARD_COLUMNS.map(c => <span key={c.status}><i data-status={c.status} />{c.label}</span>)}</div>
        <div className="wbv-calendar-stage" {...(readOnly ? { inert: '' } : {})}>
        <div className="wbv-calendar-scroll"><div key={`${anchor}:${month}:${range?.end}`} ref={gridRef} className="wbv-grid wbv-period-enter" data-month={compact}>
            {compact && <div className="wbv-weekdays">{weekdays.map(d => <span key={d}>周{d}</span>)}</div>}
            {weeks.map(({ days, lanes, segments, byDay }) => <div className="wbv-week" data-wbv-week={days[0]} data-range-start={range?.start} data-range-end={range?.end} key={days[0]}
                style={{ gridTemplateRows: compact ? `28px repeat(${lanes},auto) 22px` : `62px repeat(${lanes},auto) 1fr` }}>
                {days.map((day, d) => <div key={day} className="wbv-day-bg" data-outside={!inRange(day) || undefined} data-today={inRange(day) && day === refDay || undefined} data-drop={drag.preview?.day === day || undefined}
                    data-muted={!range && month && day.slice(0,7) !== anchor.slice(0,7) || d > 4 || undefined} style={{ gridColumn: d + 1, gridRow: '1 / -1' }} />)}
                {days.map((day, d) => inRange(day) && <div className="wbv-date" data-date={day} key={day} style={{ gridColumn: d+1, gridRow: 1 }} data-today={day === refDay || undefined}>
                    {!compact && <small>周{weekdays[d]}</small>}<div className="wbv-date-label"><span>{range ? dayjs(day).format('M/D') : Number(day.slice(8))}</span>{day === refDay && <small className="wbv-today-label">今日</small>}</div></div>)}
                {segments.map(({ item, from, to, lane }) => {
                    const {card, start, end} = item;
                    const text = advice(card);
                    const requirementTitle = card.parentRequirementTitle?.trim() || (card.source === 'independent' ? '临时任务' : '未关联需求');
                    const label = [itemNumber(card), card.title, card.recommendationRank && `推荐处理顺序 ${card.recommendationRank}`, statusLabel(card), card.priority, (card.assignees ?? [card.assignee]).map(u => u.name).join('、'), card.parentRequirementTitle, card.kind === 'bug' ? `创建于 ${start}` : [start,end].filter(Boolean).join(' – '), text].filter(Boolean).join(' · ');
                    const draggable = canSchedule(card) && !busy;
                    return <button key={cardKey(card) + ':' + from} className="wbv-bar" data-wbv-key={days[0] + ":" + cardKey(card) + ":" + from} data-status-label={statusLabel(card)} data-status={card.status} data-highlight={flash === cardKey(card) || undefined}
                        data-resizing={resizing?.card === card || undefined} data-dragging={!resizing && drag.preview?.card === card || undefined} data-draggable={draggable || undefined} title={label} aria-label={label}
                        style={{ gridColumn: `${from+1} / span ${to-from+1}`, gridRow: lane+2,
                            marginInlineStart: resizing?.card === card && resizing.action === 'start' && resizing.day === start && days[from] === start ? resizing.edgeInset + 4 : undefined,
                            marginInlineEnd: resizing?.card === card && resizing.action === 'end' && resizing.day === end && days[to] === end ? resizing.edgeInset + 4 : undefined,
                        }}
                        onClick={() => openCard(card)} onPointerDown={e => drag.begin(e, card, 'move')}>
                        <span className="wbv-bar-meta"><span className="wbv-number wbv-clip" title={requirementTitle}>{requirementTitle}</span><ItemRank card={card} /></span>
                        <span className="wbv-bar-title"><ItemType card={card} /><span className="wbv-clip">{card.title}</span>
                            {to > from && !compact && <small>{statusLabel(card)}</small>}<CalendarPriority priority={card.priority} /></span>
                        <CalendarAdvice card={card} />
                        {draggable && start && days[from] === start && !deadlineOnly(card) && <i className="wbv-handle left" title="拖动开始日期"
                            onPointerDown={e => { e.stopPropagation(); drag.begin(e, card, 'start'); }} />}
                        {draggable && end && days[to] === end && <i className="wbv-handle right" title="拖动结束日期"
                            onPointerDown={e => { e.stopPropagation(); drag.begin(e, card, 'end'); }} />}
                    </button>;
                })}
                {compact && byDay.map((items, i) => {
                    const hidden = items.length - segments.filter(segment => segment.from <= i && segment.to >= i).length;
                    return hidden > 0 && <div className="wbv-more" key={days[i]} style={{ gridColumn: i+1, gridRow: lanes+2 }}>
                        <CalendarPopup label={`${dayjs(days[i]).format('M 月 D 日')} · 全部 ${items.length} 项`} open={popup === days[i]} onChange={open => setPopup(open ? days[i] : '')}
                            trigger={<button aria-label={`${days[i]} 另有 ${hidden} 项`}>另有 {hidden} 项</button>}>
                            {entries(items.map(i => i.card), false)}
                        </CalendarPopup></div>;
                })}
            </div>)}
        </div></div>
        {!incomplete && summary.visibleCount === 0 && !drag.preview && <div className="wbv-calendar-empty">
            <EmptyState label={<span>{range ? '所选时间范围内' : month ? '本月' : '本周'}暂无事项{summary.outsideCount > 0 && <span className="wbv-empty-detail">{otherLabel}还有 {summary.outsideCount} 项事项</span>}</span>}
                action={summary.outsideCount > 0 ? <button className="wbv-control wbv-other-periods" onClick={() => setPopup('periods')}>查看{otherLabel}</button> : undefined} />
        </div>}
        </div>
        {drag.preview && !resizing && createPortal(<div className="wbv-ghost" data-status={drag.preview.card.status}
            style={{ left: Math.max(4, Math.min(window.innerWidth - 210, drag.preview.x + 14)), top: Math.min(window.innerHeight - 60, drag.preview.y + 12) }}>
            <span className="wbv-clip">{drag.preview.card.title}</span><small>{drag.preview.dates
                ? [...new Set([drag.preview.dates.start, drag.preview.dates.end].filter(Boolean))].join(' – ') : '拖到目标日期'}</small></div>, document.body)}
        {undo && createPortal(<div className="wbv-toast" role="status">排期已更新<button disabled={busy} onClick={() => void restore()}>撤销</button></div>, document.body)}
    </section>;
}
