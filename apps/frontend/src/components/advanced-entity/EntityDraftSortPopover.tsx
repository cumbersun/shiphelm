import { useViewFieldOptions } from './ViewFieldPicker';
import { useToolbarTooltip } from './useToolbarTooltip';
import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { Button, SearchSelect, SelectItemCheckIcon, Tooltip } from '@gate/gate-ui';
import { InlineLoading } from '@/ui/InlineLoading';
import { IconArrowDown, IconArrowUp, IconChevronDown, IconGripVertical, IconPlus, IconX } from '@/ui/icons';
import type { EntityFieldDef, EntitySortRule } from './advancedEntityTypes';
import { addEntitySortRule, getEntitySortFieldOptions, moveEntitySortRule, removeEntitySortRule, updateEntitySortRule } from './entitySortModel';
import { FilterEditingContext, useFilterDropdown } from './FilterEditingContext';
import { renderFieldIcon } from './FilterValuePresentation';
import { ManagementSortIcon } from './ManagementToolbarIcons';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from './managementListStyles';
import { ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES, ADVANCED_ENTITY_OVERLAY_FIELD_STYLES } from './advancedEntityOverlayAtoms';
import './AdvancedFilterPopover.css';
import './RequirementSortPopover.css';
import './RequirementToolbarSummary.css';



type Props = {
    fields: EntityFieldDef[];
    value?: EntitySortRule[];
    onChange: (rules: EntitySortRule[]) => void;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    defaultValue?: EntitySortRule[];
    position?: 'top-start' | 'bottom-start';
    queryFeedback?: { pending: boolean; failed: boolean; total?: number; onRetry: () => void };
};

function SortField({ fields, rules, index, onChange }: {
    fields: EntityFieldDef[]; rules: EntitySortRule[]; index: number; onChange: (field: string) => void;
}) {
    const dropdown = useFilterDropdown();
    const field = fields.find((item) => item.key === rules[index].field);
    return <SearchSelect size="sm" className="requirement-sort-field" aria-label={`第 ${index + 1} 级排序字段`}
        withinPortal h5DropdownHeight="min(360px, calc(100dvh - 32px))" withCloseButton={false}
        {...dropdown.gateProps} withSearchBox searchPlaceholder="搜索字段" nothingFound="未找到匹配字段"
        classNames={{ ...ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES, dropdown: 'filter-select-menu' }}
        styles={ADVANCED_ENTITY_OVERLAY_FIELD_STYLES} zIndex={1500}
        leftSection={field && renderFieldIcon(field)} rightSection={<IconChevronDown className="filter-chevron" size={14} stroke={1.5} aria-hidden />}
        value={rules[index].field} data={getEntitySortFieldOptions(fields, rules, index)} allowDeselect={false}
        renderOption={({ option, checked }) => {
            const item = fields.find((entry) => entry.key === (typeof option === 'string' ? option : option.value));
            return <span className="requirement-sort-option">{item && renderFieldIcon(item)}
                <span>{item?.label ?? (typeof option === 'string' ? option : option.label)}</span>
                <SelectItemCheckIcon checked={Boolean(checked)} /></span>;
        }} onChange={(next: string | null) => { if (next) onChange(next); }} />;
}

/** Shared draft sorting: apply explicitly, cancel without changing the list. */
export function EntityDraftSortPopover({ fields: sourceFields, value, onChange, open, onOpenChange, defaultValue, position = 'bottom-start', queryFeedback = { pending: false, failed: false, onRetry: () => undefined } }: Props) {
    const fields = useViewFieldOptions(sourceFields, (value ?? []).map((rule) => rule.field));
    const defaultSort: EntitySortRule[] = defaultValue ?? (fields.some(field => field.key === 'created_at' && field.sortable) ? [{ field: 'created_at', order: 'desc' }] : []);
    const applied = value ?? [];
    const [draft, setDraft] = useState<EntitySortRule[]>(applied);
    const [submitted, setSubmitted] = useState(false);
    const updating = queryFeedback.pending && (submitted || applied.length > 0);
    const [announcement, setAnnouncement] = useState('');
    const panel = useRef<HTMLDivElement>(null);
    const nested = useRef(new Set<string>());
    const escapeFromNested = useRef(false);
    const [dragOver, setDragOver] = useState<string | null>(null);
    const [draggingKey, setDraggingKey] = useState<string | null>(null);
    const beforeMove = useRef(new Map<string, number>());
    const animations = useRef<Animation[]>([]);
    const focusFrame = useRef<number>();
    const dragPreview = useRef<HTMLDivElement>();
    const pointerDrag = useRef<{ key: string; startY: number; startX: number; y: number; x: number; top: number; target: string; active: boolean }>();
    const scrollFrame = useRef<number>();
    const tooltip = useToolbarTooltip(open);
    const titleId = useId();
    const dirty = JSON.stringify(draft) !== JSON.stringify(applied);
    const sortableFields = fields.filter((field) => field.sortable);
    const setNestedOpen = useCallback((id: string, next: boolean) => {
        if (next) nested.current.add(id); else nested.current.delete(id);
    }, []);
    useEffect(() => {
        if (!open) { setDraft(value ?? []); nested.current.clear(); return; }
        // Capture before the inner portal handles Escape and unregisters itself.
        const capture = (event: KeyboardEvent) => {
            if (event.key !== 'Escape') return;
            escapeFromNested.current = nested.current.size > 0 || event.isComposing;
            window.setTimeout(() => { escapeFromNested.current = false; }, 0);
        };
        // Capture at window before portaled selects unregister during document Escape handlers.
        window.addEventListener('keydown', capture, true);
        return () => window.removeEventListener('keydown', capture, true);
    }, [open, value]);
    const changeOpen = (next: boolean) => {
        if (!next && escapeFromNested.current) return;
        resetDrag();
        setDraft(applied);
        setAnnouncement('');
        onOpenChange(next);
    };
    const resetDrag = () => {
        pointerDrag.current = undefined;
        if (scrollFrame.current !== undefined) cancelAnimationFrame(scrollFrame.current);
        dragPreview.current?.remove(); dragPreview.current = undefined;
        setDraggingKey(null); setDragOver(null);
    };
    useEffect(() => {
        if (!open) resetDrag();
    }, [open]);
    useEffect(() => () => {
        dragPreview.current?.remove();
        if (scrollFrame.current !== undefined) cancelAnimationFrame(scrollFrame.current);
        if (focusFrame.current !== undefined) cancelAnimationFrame(focusFrame.current);
        animations.current.forEach((animation) => animation.cancel());
    }, []);
    useLayoutEffect(() => {
        const previous = beforeMove.current;
        beforeMove.current = new Map();
        if (!previous.size || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
        panel.current?.querySelectorAll<HTMLElement>('[data-sort-row]').forEach((row) => {
            const top = previous.get(row.dataset.sortRow!);
            const delta = top === undefined ? 0 : top - row.getBoundingClientRect().top;
            if (!delta || !row.animate) return;
            animations.current.push(row.animate([
                { transform: `translateY(${delta}px)` }, { transform: 'translateY(0)' },
            ], { duration: 180, easing: 'cubic-bezier(0.2, 0.8, 0.2, 1)' }));
        });
    }, [draft]);
    const focusRow = (index: number, action?: string) => {
        if (focusFrame.current !== undefined) cancelAnimationFrame(focusFrame.current);
        focusFrame.current = requestAnimationFrame(() => {
            const row = panel.current?.querySelectorAll<HTMLElement>('[data-sort-row]')[index];
            const control = row?.querySelector<HTMLElement>(action ? `[data-sort-action="${action}"]` : 'input')
                ?? panel.current?.querySelector<HTMLElement>('[data-sort-add]');
            control?.focus(); control?.scrollIntoView({ block: 'nearest' });
        });
    };
    const move = (key: string, target: string, action = 'handle') => {
        const from = draft.findIndex((rule) => rule.field === key);
        const to = draft.findIndex((rule) => rule.field === target);
        if (from < 0 || to < 0 || from === to) return;
        beforeMove.current = new Map(Array.from(panel.current?.querySelectorAll<HTMLElement>('[data-sort-row]') ?? [])
            .map((row) => [row.dataset.sortRow!, row.getBoundingClientRect().top]));
        animations.current.forEach((animation) => animation.cancel()); animations.current = [];
        setDraft(moveEntitySortRule(draft, from, to));
        setAnnouncement(`已移至第 ${to + 1} 级，尚未应用`);
        focusRow(to, action);
    };
    const updateDragTarget = () => {
        const state = pointerDrag.current;
        if (!state?.active) return;
        const rows = Array.from(panel.current?.querySelectorAll<HTMLElement>('[data-sort-row]') ?? []);
        const nearest = rows.reduce<HTMLElement | undefined>((best, row) => {
            const center = (item: HTMLElement) => { const rect = item.getBoundingClientRect(); return rect.top + rect.height / 2; };
            return !best || Math.abs(center(row) - state.y) < Math.abs(center(best) - state.y) ? row : best;
        }, undefined);
        if (nearest) { state.target = nearest.dataset.sortRow!; setDragOver(state.target); }
    };
    const scrollWhileDragging = () => {
        const state = pointerDrag.current;
        const list = panel.current?.querySelector<HTMLElement>('.requirement-sort-rules');
        if (!state?.active || !list) return;
        const bounds = list.getBoundingClientRect();
        if (state.x >= bounds.left && state.x <= bounds.right && state.y >= bounds.top - 24 && state.y <= bounds.bottom + 24) {
            const speed = state.y < bounds.top + 28 ? -6 : state.y > bounds.bottom - 28 ? 6 : 0;
            if (speed) { list.scrollTop += speed; updateDragTarget(); }
        }
        scrollFrame.current = requestAnimationFrame(scrollWhileDragging);
    };
    const pointerMove = (event: ReactPointerEvent<HTMLButtonElement>) => {
        const state = pointerDrag.current;
        if (!state) return;
        state.x = event.clientX; state.y = event.clientY;
        if (!state.active) {
            if (Math.hypot(state.x - state.startX, state.y - state.startY) < 4) return;
            state.active = true; setDraggingKey(state.key);
            animations.current.forEach((animation) => animation.cancel()); animations.current = [];
            const row = event.currentTarget.closest<HTMLElement>('[data-sort-row]')!;
            const rect = row.getBoundingClientRect(); state.top = rect.top;
            const preview = document.createElement('div');
            preview.className = 'requirement-sort-drag-preview'; preview.textContent = `${fields.find((field) => field.key === state.key)?.label ?? state.key} · ${draft.find((rule) => rule.field === state.key)?.order === 'asc' ? '升序' : '降序'}`;
            preview.setAttribute('aria-hidden', 'true');
            const colors = getComputedStyle(panel.current!);
            Object.assign(preview.style, { width: `${rect.width}px`, height: `${rect.height}px`, left: `${rect.left}px`, top: `${rect.top}px`, backgroundColor: colors.backgroundColor, color: colors.color });
            document.body.appendChild(preview); dragPreview.current = preview;
            scrollFrame.current = requestAnimationFrame(scrollWhileDragging);
        }
        event.preventDefault();
        if (dragPreview.current) dragPreview.current.style.transform = `translateY(${state.y - state.startY}px)`;
        updateDragTarget();
    };
    const pointerEnd = (event: ReactPointerEvent<HTMLButtonElement>) => {
        const state = pointerDrag.current;
        const list = panel.current?.querySelector<HTMLElement>('.requirement-sort-rules');
        const bounds = list?.getBoundingClientRect();
        if (state?.active && state.key !== state.target && bounds && event.clientX >= bounds.left && event.clientX <= bounds.right
            && event.clientY >= bounds.top && event.clientY <= bounds.bottom) {
            move(state.key, state.target);
            // Settle from the floating row's current position, not its original slot.
            beforeMove.current.set(state.key, state.top + state.y - state.startY);
        }
        resetDrag();
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };
    return <Popover.Root open={open} onOpenChange={changeOpen}>
        <Tooltip disabled={open} opened={tooltip.opened} position="bottom-start" zIndex={1400} enterDelay={250} leaveDelay={100}
            classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}
            events={{ hover: false, focus: false }} multiline
            label={<div className="requirement-sort-summary">
                <span>{queryFeedback.failed && !queryFeedback.pending ? '排序更新失败，列表尚未更新' : '当前排序'}</span>
                {applied.length ? <>
                    {applied.map((rule) => <div className="requirement-sort-summary-rule" key={rule.field}>
                        <span>{fields.find((field) => field.key === rule.field)?.label ?? rule.field}</span>
                        {rule.order === 'asc' ? <IconArrowUp size={14} stroke={1.5} aria-hidden /> : <IconArrowDown size={14} stroke={1.5} aria-hidden />}
                        <span>{rule.order === 'asc' ? '升序' : '降序'}</span>
                    </div>)}
                    {applied.length > 1 && <span className="requirement-sort-summary-hint">自上而下依次排序</span>}
                </> : <span>未设置排序</span>}
            </div>}>
        <Popover.Trigger asChild>
            <Button {...tooltip.triggerProps} type="secondary" size="xs" h={32} px={12} radius={99}
                leftSection={updating ? <InlineLoading size={14} label="正在更新排序" aria-hidden="true" /> : <ManagementSortIcon />}
                aria-busy={updating || undefined}
                className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} advanced-filter-trigger requirement-sort-trigger`}
                data-sort-active={applied.length > 0 || undefined}>
                {applied.length ? `排序 (${applied.length})` : '排序'}
            </Button>
        </Popover.Trigger>
        </Tooltip>
        <Popover.Portal>
            <Popover.Content ref={panel} side={position === 'top-start' ? 'top' : 'bottom'} align="start" sideOffset={4} collisionPadding={16}
                className="advanced-filter-panel advanced-filter-panel-persistent requirement-sort-panel"
                data-testid="entity-sort-panel" aria-labelledby={titleId} aria-describedby={undefined}
                onOpenAutoFocus={(event) => { event.preventDefault(); panel.current?.focus(); }}
                onEscapeKeyDown={(event) => {
                    if (pointerDrag.current?.active && !event.isComposing) { event.preventDefault(); resetDrag(); }
                }}
                onFocusOutside={(event) => event.preventDefault()}
                onPointerDownOutside={(event) => { if (nested.current.size) event.preventDefault(); }}>
                <div className="advanced-filter-heading">
                    <span id={titleId}>设置排序</span>
                    <div className="advanced-filter-heading-status" role="status" aria-live="polite">
                        {dirty && <span className="advanced-filter-dirty">未应用修改</span>}
                        {(!dirty || queryFeedback.pending || queryFeedback.failed) && <div className="advanced-filter-query-feedback">
                            {queryFeedback.pending ? '更新中…' : queryFeedback.failed ? '更新失败，当前列表尚未更新' : submitted
                                ? queryFeedback.total === undefined ? '已应用 · 排序已更新' : `已应用 · 共 ${queryFeedback.total} 条记录` : '当前排序'}
                            {queryFeedback.failed && !queryFeedback.pending && <Button type="text" size="xs" aria-label="重试排序查询" onClick={queryFeedback.onRetry}>重试</Button>}
                        </div>}
                    </div>
                </div>
                <div className="advanced-filter-body">
                    <FilterEditingContext.Provider value={{ showErrors: false, setNestedOpen }}>
                        <div className="requirement-sort-rules" data-dragging={draggingKey ? true : undefined}>
                            {draft.map((rule, index) => <div key={rule.field} data-sort-row={rule.field} className="requirement-sort-row"
                                data-drag-source={draggingKey === rule.field || undefined}
                                data-drag-over={dragOver === rule.field && draggingKey && draggingKey !== rule.field
                                    ? draft.findIndex((item) => item.field === draggingKey) < index ? 'after' : 'before' : undefined}>
                                <span className="requirement-sort-number" aria-hidden>{index + 1}</span>
                                <SortField fields={sortableFields} rules={draft} index={index} onChange={(field) => {
                                    setDraft(updateEntitySortRule(draft, index, { field })); focusRow(index);
                                }} />
                                <div role="radiogroup" aria-label={`第 ${index + 1} 级排序方向`} className="requirement-sort-direction">
                                    {(['asc', 'desc'] as const).map((order) => <button key={order} type="button" role="radio"
                                        aria-checked={rule.order === order} tabIndex={rule.order === order ? 0 : -1}
                                        onClick={() => setDraft(updateEntitySortRule(draft, index, { order }))}
                                        onKeyDown={(event) => {
                                            if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return;
                                            event.preventDefault();
                                            const next = event.key === 'Home' ? 'asc' : event.key === 'End' ? 'desc' : order === 'asc' ? 'desc' : 'asc';
                                            setDraft(updateEntitySortRule(draft, index, { order: next }));
                                            event.currentTarget.parentElement?.querySelectorAll<HTMLButtonElement>('button')[next === 'asc' ? 0 : 1]?.focus();
                                        }}>
                                        {order === 'asc' ? <IconArrowUp size={14} stroke={1.5} aria-hidden /> : <IconArrowDown size={14} stroke={1.5} aria-hidden />}
                                        <span>{order === 'asc' ? '升序' : '降序'}</span>
                                    </button>)}
                                </div>
                                <button type="button" className="filter-remove" aria-label={`删除第 ${index + 1} 级排序`} onClick={() => {
                                    setDraft(removeEntitySortRule(draft, index)); focusRow(Math.min(index, draft.length - 2));
                                }}><IconX size={14} stroke={1.5} aria-hidden /></button>
                                <div className="requirement-sort-move-actions" onFocusCapture={() => {
                                    if (focusFrame.current !== undefined) cancelAnimationFrame(focusFrame.current);
                                }} onKeyDown={(event) => {
                                    if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
                                    event.preventDefault(); event.stopPropagation();
                                    const target = draft[index + (event.key === 'ArrowUp' ? -1 : 1)];
                                    if (target) move(rule.field, target.field, (event.target as HTMLElement).dataset.sortAction);
                                }}>
                                    {(['up', 'down'] as const).map((direction) => {
                                        const target = draft[index + (direction === 'up' ? -1 : 1)];
                                        const Arrow = direction === 'up' ? IconArrowUp : IconArrowDown;
                                        return <button key={direction} type="button" className="requirement-sort-step" data-sort-action={direction}
                                            aria-label={`${direction === 'up' ? '上移' : '下移'}第 ${index + 1} 级排序`} aria-disabled={!target}
                                            title={!target ? direction === 'up' ? '已是第一级' : '已是最后一级' : direction === 'up' ? '上移一级' : '下移一级'}
                                            onClick={() => { if (target) move(rule.field, target.field, direction); }}>
                                            <Arrow size={12} stroke={1.5} aria-hidden /></button>;
                                    })}
                                    <button type="button" data-sort-handle data-sort-action="handle" className="requirement-sort-handle" disabled={draft.length < 2}
                                        aria-label={`调整第 ${index + 1} 级排序优先级`} title="拖动调整优先级；聚焦后可按 ↑ ↓"
                                        onPointerDown={(event) => {
                                            if (event.button !== 0 || !event.isPrimary) return;
                                            event.currentTarget.focus();
                                            pointerDrag.current = { key: rule.field, startX: event.clientX, startY: event.clientY, x: event.clientX, y: event.clientY, top: 0, target: rule.field, active: false };
                                            event.currentTarget.setPointerCapture(event.pointerId);
                                        }}
                                        onPointerMove={pointerMove} onPointerUp={pointerEnd}
                                        onPointerCancel={resetDrag} onLostPointerCapture={resetDrag}
                                        onDragStart={(event) => event.preventDefault()}>
                                        <IconGripVertical size={14} stroke={1.5} aria-hidden />
                                    </button>
                                </div>
                            </div>)}
                        </div>
                    </FilterEditingContext.Provider>
                    <div className="requirement-sort-actions">
                        <Button type="text" size="sm" data-sort-add className="filter-action" leftSection={<IconPlus size={14} stroke={1.5} aria-hidden />}
                            disabled={draft.length >= sortableFields.length} onClick={() => { setDraft(addEntitySortRule(draft, sortableFields)); focusRow(draft.length); }}>添加排序</Button>
                    </div>
                    <span className="sr-only" role="status">{announcement}</span>
                </div>
                <div className="advanced-filter-footer requirement-sort-footer">
                    <Button type="text" size="sm" className="advanced-filter-clear requirement-sort-reset"
                        disabled={JSON.stringify(draft) === JSON.stringify(defaultSort)}
                        title={defaultSort.length ? "恢复当前页面或视图的默认排序，应用后生效" : "清除排序，应用后生效"}
                        onClick={() => { setDraft(defaultSort); setAnnouncement(defaultSort.length ? '已恢复默认排序，尚未应用' : '已清除排序，尚未应用'); }}>恢复默认</Button>
                    <Button type="secondary" size="sm" h={32} radius={99} onClick={() => changeOpen(false)}>{dirty ? '取消' : '关闭'}</Button>
                    <Button type="primary" size="sm" h={32} radius={99} aria-disabled={dirty && queryFeedback.pending}
                        onClick={() => {
                            if (!dirty) { onOpenChange(false); return; }
                            if (queryFeedback.pending) return;
                            setSubmitted(true); setAnnouncement(''); onChange(draft); onOpenChange(false);
                        }}>
                        {dirty && queryFeedback.pending ? '更新中…' : '应用'}
                    </Button>
                </div>
            </Popover.Content>
        </Popover.Portal>
    </Popover.Root>;
}
