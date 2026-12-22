import { useToolbarTooltip } from './useToolbarTooltip';
import { Fragment, useEffect, useId, useLayoutEffect, useRef, useState, type ReactElement, type PointerEvent as ReactPointerEvent } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { Button, Checkbox, Tooltip } from '@gate/gate-ui';
import { IconPin, IconGripVertical, IconColumns3, IconArrowUp, IconArrowDown } from '@/ui/icons';
import { SearchInput } from '@/ui/SearchInput';
import { EmptyState } from '@/ui/EmptyState';
import type { EntityColumnConfig, EntityColumnDef, EntityFieldDef, FieldValueType } from './advancedEntityTypes';
import { normalizeEntityViewConfig } from './advancedEntityModel';
import { resolveColumnPins, orderPinnedColumns, moveColumnOrder } from './columnConfigModel';
import { renderFieldIcon } from './FilterValuePresentation';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from './managementListStyles';
import './AdvancedFilterPopover.css';
import './RequirementColumnConfigPopover.css';
import './RequirementOverlayTheme.css';
import './RequirementToolbarSummary.css';

type Layout = Pick<EntityColumnConfig, 'visible' | 'order'> & { fixedLeft: string[] };
type Props<Row> = {
    columns: EntityColumnDef<Row>[];
    fields: EntityFieldDef[];
    value: EntityColumnConfig;
    defaultValue?: EntityColumnConfig;
    onChange: (value: EntityColumnConfig) => void;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    iconOnly?: boolean;
    pinningPaused?: boolean;
    enablePinning?: boolean;
    requiredKeys?: string[];
    trigger?: ReactElement;
};

function layoutOf<Row>(value: EntityColumnConfig | undefined, columns: EntityColumnDef<Row>[], enablePinning: boolean, requiredKeys: string[]): Layout {
    const normalized = normalizeEntityViewConfig({ columns: value }, columns).columns!;
    normalized.visible = [...new Set([...normalized.visible, ...requiredKeys.filter(key => columns.some(column => column.key === key))])];
    const fixedLeft = enablePinning ? resolveColumnPins(normalized, columns) : [];
    const order = orderPinnedColumns(normalized.order, fixedLeft);
    return { order, visible: order.filter((key) => normalized.visible.includes(key)), fixedLeft };
}
function equalLayout(a: Layout, b: Layout) {
    return a.fixedLeft.join('\0') === b.fixedLeft.join('\0') && a.order.join('\0') === b.order.join('\0') && a.order.filter((key) => a.visible.includes(key)).join('\0')
        === b.order.filter((key) => b.visible.includes(key)).join('\0');
}

const COLUMN_TYPES = [
    { key: 'text', label: '文本' }, { key: 'user', label: '人员' },
    { key: 'date', label: '日期' }, { key: 'enum', label: '选项' },
    { key: 'relation', label: '关联' }, { key: 'number', label: '数字' },
    { key: 'boolean', label: '布尔' }, { key: 'other', label: '其他' },
] as const;
function columnType<Row>(column: EntityColumnDef<Row>, fields: EntityFieldDef[]) {
    const type = column.dataType ?? fields.find(field => field.key === column.key || field.key === column.sortField)?.type;
    if (column.key === 'node_schedules' || type === 'timestamptz') return 'date';
    return COLUMN_TYPES.some(item => item.key === type) ? type : 'other';
}

/** Schema-driven lists share draft layout editing; changing columns never changes the query. */
export function EntityDraftColumnConfigPopover<Row>({ columns, fields, value, defaultValue, onChange, open, onOpenChange, iconOnly = false, pinningPaused = false, enablePinning = true, requiredKeys = [], trigger }: Props<Row>) {
    const applied = layoutOf(value, columns, enablePinning, requiredKeys);
    const defaults = layoutOf(defaultValue, columns, enablePinning, requiredKeys);
    const [draft, setDraft] = useState<Layout>(applied);
    const [keyword, setKeyword] = useState('');
    const [selectedType, setSelectedType] = useState<string | null>(null);
    const [submitted, setSubmitted] = useState(false);
    const [announcement, setAnnouncement] = useState('');
    const [dragOver, setDragOver] = useState<string | null>(null);
    const dragging = useRef<string | null>(null);
    const [draggingKey, setDraggingKey] = useState<string | null>(null);
    const beforeMove = useRef(new Map<string, number>());
    const animations = useRef<Animation[]>([]);
    const focusFrame = useRef<number>();
    const dragPreview = useRef<HTMLDivElement>();
    const pointerDrag = useRef<{ key: string; startY: number; startX: number; y: number; x: number; top: number; target: string; active: boolean }>();
    const scrollFrame = useRef<number>();
    const panel = useRef<HTMLDivElement>(null);
    const tooltip = useToolbarTooltip(open);
    const titleId = useId();
    const helpId = useId();
    const dirty = !equalLayout(draft, applied);
    const customized = !equalLayout(applied, defaults);
    const filtering = Boolean(keyword.trim()) || selectedType !== null;
    const allSelected = columns.length > 0 && columns.every(column => draft.visible.includes(column.key));
    const availableTypes = COLUMN_TYPES.filter(type => columns.some(column => columnType(column, fields) === type.key));
    const byKey = new Map(columns.map((column) => [column.key, column]));
    const shown = draft.order.filter((key) => {
        const column = byKey.get(key);
        return column && column.label.toLocaleLowerCase().includes(keyword.trim().toLocaleLowerCase())
            && (selectedType === null || columnType(column, fields) === selectedType);
    });
    const resetDrag = () => { pointerDrag.current = undefined; if (scrollFrame.current !== undefined) cancelAnimationFrame(scrollFrame.current); dragPreview.current?.remove(); dragPreview.current = undefined; dragging.current = null; setDraggingKey(null); setDragOver(null); };
    useEffect(() => () => {
        dragPreview.current?.remove();
        if (scrollFrame.current !== undefined) cancelAnimationFrame(scrollFrame.current);
        animations.current.forEach((animation) => animation.cancel());
        if (focusFrame.current !== undefined) cancelAnimationFrame(focusFrame.current);
    }, []);
    useLayoutEffect(() => {
        const previous = beforeMove.current;
        beforeMove.current = new Map();
        if (!previous.size || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
        panel.current?.querySelectorAll<HTMLElement>('[data-column-row]').forEach((row) => {
            const top = previous.get(row.dataset.columnRow!);
            const delta = top === undefined ? 0 : top - row.getBoundingClientRect().top;
            if (!delta || !row.animate) return;
            animations.current.push(row.animate([
                { transform: `translateY(${delta}px)` }, { transform: 'translateY(0)' },
            ], { duration: 180, easing: 'cubic-bezier(0.2, 0.8, 0.2, 1)' }));
        });
    }, [draft.order]);
    const changeOpen = (next: boolean) => {
        setDraft(applied); setKeyword(''); setSelectedType(null); setSubmitted(false); setAnnouncement(''); resetDrag(); onOpenChange(next);
    };
    const move = (key: string, target: string, focusAction = 'handle') => {
        if (filtering || key === target || !draft.order.includes(target) || draft.fixedLeft.includes(key) !== draft.fixedLeft.includes(target)) return;
        // Read the current visual position before interrupting a running move.
        beforeMove.current = new Map(Array.from(panel.current?.querySelectorAll<HTMLElement>('[data-column-row]') ?? [])
            .map((row) => [row.dataset.columnRow!, row.getBoundingClientRect().top]));
        animations.current.forEach((animation) => animation.cancel());
        animations.current = [];
        const order = moveColumnOrder(draft.order, key, target);
        setDraft({ ...draft, order, fixedLeft: order.filter((key) => draft.fixedLeft.includes(key)) });
        setAnnouncement(`${byKey.get(key)?.label}已移至第 ${order.indexOf(key) + 1} 位，尚未应用`);
        if (focusFrame.current !== undefined) cancelAnimationFrame(focusFrame.current);
        focusFrame.current = requestAnimationFrame(() => {
            const handle = Array.from(panel.current?.querySelectorAll<HTMLButtonElement>('[data-column-action]') ?? [])
                .find((item) => item.closest<HTMLElement>('[data-column-row]')?.dataset.columnRow === key && item.dataset.columnAction === focusAction);
            handle?.focus(); handle?.scrollIntoView({ block: 'nearest' });
        });
    };
    const updateDragTarget = () => {
        const state = pointerDrag.current;
        if (!state?.active) return;
        const rows = Array.from(panel.current?.querySelectorAll<HTMLElement>('[data-column-row]') ?? [])
            .filter((row) => draft.fixedLeft.includes(row.dataset.columnRow!) === draft.fixedLeft.includes(state.key));
        const nearest = rows.reduce<HTMLElement | undefined>((best, row) => {
            const center = (item: HTMLElement) => { const rect = item.getBoundingClientRect(); return rect.top + rect.height / 2; };
            return !best || Math.abs(center(row) - state.y) < Math.abs(center(best) - state.y) ? row : best;
        }, undefined);
        if (nearest) { state.target = nearest.dataset.columnRow!; setDragOver(state.target); }
    };
    const scrollWhileDragging = () => {
        const state = pointerDrag.current;
        const list = panel.current?.querySelector<HTMLElement>('.requirement-column-list');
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
            state.active = true; dragging.current = state.key; setDraggingKey(state.key);
            animations.current.forEach((animation) => animation.cancel()); animations.current = [];
            const row = event.currentTarget.closest<HTMLElement>('[data-column-row]')!;
            const rect = row.getBoundingClientRect(); state.top = rect.top;
            const preview = document.createElement('div');
            preview.className = 'requirement-column-drag-preview'; preview.textContent = byKey.get(state.key)?.label ?? '';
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
        const list = panel.current?.querySelector<HTMLElement>('.requirement-column-list');
        const bounds = list?.getBoundingClientRect();
        if (state?.active && bounds && event.clientX >= bounds.left && event.clientX <= bounds.right
            && event.clientY >= bounds.top && event.clientY <= bounds.bottom) {
            move(state.key, state.target);
            // Settle from the floating row's current position, not its original slot.
            beforeMove.current.set(state.key, state.top + state.y - state.startY);
        }
        resetDrag();
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };
    const togglePin = (key: string) => {
        const pinned = draft.fixedLeft.includes(key);
        beforeMove.current = new Map(Array.from(panel.current?.querySelectorAll<HTMLElement>('[data-column-row]') ?? [])
            .map((row) => [row.dataset.columnRow!, row.getBoundingClientRect().top]));
        const fixedLeft = pinned ? draft.fixedLeft.filter((item) => item !== key) : [...draft.fixedLeft, key];
        const others = draft.order.filter((item) => item !== key && !fixedLeft.includes(item));
        const order = [...fixedLeft, ...(pinned ? [key] : []), ...others];
        setDraft({ ...draft, order, fixedLeft });
        setAnnouncement(`${byKey.get(key)?.label}${pinned ? '已取消固定' : '已固定到左侧'}，尚未应用`);
        if (focusFrame.current !== undefined) cancelAnimationFrame(focusFrame.current);
        focusFrame.current = requestAnimationFrame(() => {
            const button = Array.from(panel.current?.querySelectorAll<HTMLButtonElement>('[data-column-action="pin"]') ?? [])
                .find((item) => item.closest<HTMLElement>('[data-column-row]')?.dataset.columnRow === key);
            button?.focus(); button?.scrollIntoView({ block: 'nearest' });
        });
    };
    const icon = <IconColumns3 size={14} stroke={1.5} aria-hidden />;
    return <Popover.Root open={open} onOpenChange={changeOpen}>
        {trigger ? <Popover.Trigger asChild>{trigger}</Popover.Trigger> : <Tooltip disabled={open} opened={tooltip.opened} position="bottom-end" enterDelay={250} zIndex={1400}
            classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}
            events={{ hover: false, focus: false }} label={`列配置 · 显示 ${applied.visible.length} / ${columns.length} 列`}>
            <Popover.Trigger asChild><Button {...tooltip.triggerProps} type="secondary" size="xs" h={32} w={iconOnly ? 32 : undefined} px={iconOnly ? 0 : 12} radius={99}
                aria-label="列配置" data-column-active={customized || undefined}
                leftSection={iconOnly ? undefined : icon}
                className={`advanced-entity-column-config ${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} advanced-filter-trigger requirement-column-trigger`}>
                {iconOnly ? icon : '列配置'}
            </Button></Popover.Trigger>
        </Tooltip>}
        <Popover.Portal><Popover.Content ref={panel} side="bottom" align="end" sideOffset={4} collisionPadding={16}
            className="advanced-filter-panel advanced-filter-panel-persistent requirement-column-panel"
            aria-labelledby={titleId} aria-describedby={filtering ? helpId : undefined}
            onOpenAutoFocus={(event) => { event.preventDefault(); panel.current?.querySelector<HTMLInputElement>('input[type="search"]')?.focus(); }}
            onEscapeKeyDown={(event) => {
                if (event.isComposing || event.keyCode === 229) { event.preventDefault(); return; }
                if (dragging.current) { event.preventDefault(); resetDrag(); }
            }}
            onFocusOutside={(event) => event.preventDefault()}>
            <div className="advanced-filter-heading requirement-column-heading">
                <div className="requirement-column-heading-title"><span id={titleId}>设置显示列</span>
                    <span className="advanced-filter-dirty" role="status">{dirty ? '未应用修改' : submitted ? '已应用' : ''}</span>
                </div>
                <span className="requirement-column-count">已选 {draft.visible.length} / {columns.length} 列{enablePinning && <> · 固定 {draft.fixedLeft.length} 列</>}</span>
            </div>
            <div className="requirement-column-search"><SearchInput htmlType="search" aria-label="搜索列" placeholder="搜索列" value={keyword}
                onChange={(event) => { setKeyword(event.currentTarget.value); resetDrag(); }} onClear={() => setKeyword('')} />
                <div className="requirement-column-types" role="group" aria-label="字段类型筛选">
                    <button type="button" aria-pressed={selectedType === null} onClick={() => { setSelectedType(null); resetDrag(); }}>全部</button>
                    {availableTypes.map(type => <button key={type.key} type="button" aria-pressed={selectedType === type.key}
                        onClick={() => { setSelectedType(selectedType === type.key ? null : type.key); resetDrag(); }}>{type.label}</button>)}
                </div>
                <div className="requirement-column-select-all"><Checkbox label="全选" aria-label="全选显示列" checked={allSelected}
                    indeterminate={!allSelected && draft.visible.length > 0}
                    onChange={() => {
                        setDraft(allSelected ? defaults : { ...draft, visible: [...draft.order] });
                        setAnnouncement(allSelected ? '已恢复视图默认列，尚未应用' : '已选中全部列，尚未应用');
                    }} /><span>取消全选恢复默认</span></div>
                {filtering && <div className="requirement-column-help" id={helpId}>清除筛选后可调整顺序</div>}
            </div>
            {enablePinning && pinningPaused && <div className="requirement-column-pin-hint">可用宽度不足，暂不固定；设置已保留</div>}
            <div className="requirement-column-list" data-dragging={draggingKey ? true : undefined}>
                {!shown.length && <EmptyState variant="compact" label="未找到匹配列" />}
                {shown.map((key, shownIndex) => {
                    const column = byKey.get(key)!;
                    const field = fields.find((item) => item.key === key || item.key === column.sortField);
                    const checked = draft.visible.includes(key);
                    const last = checked && draft.visible.length === 1;
                    const required = requiredKeys.includes(key);
                    const pinned = draft.fixedLeft.includes(key);
                    const sectionOrder = draft.order.filter((item) => draft.fixedLeft.includes(item) === pinned);
                    const index = sectionOrder.indexOf(key);
                    const dropSide = dragOver === key && draggingKey && draggingKey !== key
                        ? draft.order.indexOf(draggingKey) < draft.order.indexOf(key) ? 'after' : 'before' : undefined;
                    return <Fragment key={key}>
                        {(shownIndex === 0 || draft.fixedLeft.includes(shown[shownIndex - 1]) !== pinned) && <div className="requirement-column-section">{pinned ? '固定在左侧' : enablePinning ? '其他列' : '显示列'}</div>}
                        <div className="requirement-column-row" data-column-row={key} data-drag-over={dropSide} data-drag-source={draggingKey === key || undefined}
                        onKeyDown={(event) => {
                            if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
                            event.preventDefault(); event.stopPropagation();
                            const target = sectionOrder[index + (event.key === 'ArrowUp' ? -1 : 1)];
                            if (target) move(key, target, (event.target as HTMLElement).closest<HTMLElement>('[data-column-action]')?.dataset.columnAction ?? 'handle');
                        }}
                        >
                        <Checkbox checked={checked} disabled={last || required} aria-label={column.label} title={required ? '此列必须显示' : last ? '至少保留一列' : column.label}
                            label={<span className="requirement-column-label">{renderFieldIcon(field ?? { type: columnType(column, fields) as FieldValueType })}<span>{column.label}</span></span>}
                            onChange={(event) => {
                                if (last || required) return;
                                const visible = event.currentTarget.checked ? [...draft.visible, key] : draft.visible.filter((item) => item !== key);
                                const fixedLeft = draft.fixedLeft.filter((item) => visible.includes(item));
                                setDraft({ ...draft, visible, fixedLeft, order: orderPinnedColumns(draft.order, fixedLeft) });
                            }} />
                        <div className="requirement-column-move-actions">
                            {enablePinning && checked && <button type="button" className="requirement-column-step requirement-column-pin" data-column-action="pin"
                                aria-pressed={pinned} aria-label={`${pinned ? '取消固定' : '固定到左侧'}${column.label}`}
                                title={pinned ? '取消固定' : '固定到左侧'} onClick={() => togglePin(key)}>
                                <IconPin size={14} stroke={1.5} aria-hidden />
                            </button>}
                            {(['up', 'down'] as const).map((direction) => {
                                const target = sectionOrder[index + (direction === 'up' ? -1 : 1)];
                                const disabled = filtering || !target;
                                const Arrow = direction === 'up' ? IconArrowUp : IconArrowDown;
                                return <button key={direction} type="button" className="requirement-column-step" data-column-action={direction}
                                    aria-label={`${direction === 'up' ? '上移' : '下移'}${column.label}`} aria-disabled={disabled}
                                    title={filtering ? '清除筛选后可调整顺序' : !target ? direction === 'up' ? '已是第一列' : '已是最后一列' : direction === 'up' ? '上移一位' : '下移一位'}
                                    onClick={() => { if (!disabled) move(key, target, direction); }}><Arrow size={12} stroke={1.5} aria-hidden /></button>;
                            })}
                        <button type="button" className="requirement-column-handle" data-column-handle={key} data-column-action="handle"
                            aria-label={`调整${column.label}顺序`} aria-describedby={filtering ? helpId : undefined} title={filtering ? '清除筛选后可调整顺序' : '拖动调整顺序；聚焦后可按 ↑ ↓'}
                            disabled={filtering || sectionOrder.length < 2}
                            onPointerDown={(event) => {
                                if (event.button !== 0 || !event.isPrimary) return;
                                event.currentTarget.focus();
                                pointerDrag.current = { key, startX: event.clientX, startY: event.clientY, x: event.clientX, y: event.clientY, top: 0, target: key, active: false };
                                event.currentTarget.setPointerCapture(event.pointerId);
                            }}
                            onPointerMove={pointerMove} onPointerUp={pointerEnd}
                            onPointerCancel={resetDrag} onLostPointerCapture={resetDrag}
                            onDragStart={(event) => event.preventDefault()}>
                            <IconGripVertical size={14} stroke={1.5} aria-hidden /></button>
                        </div>
                    </div></Fragment>;
                })}
            </div>
            {draft.visible.length === 1 && <span className="requirement-column-minimum">至少保留一列</span>}
            <span role="status" className="sr-only">{announcement}</span>
            <div className="advanced-filter-footer">
                <Button type="text" size="sm" className="advanced-filter-clear" disabled={equalLayout(draft, defaults)}
                    title={enablePinning ? "恢复当前视图原有的显示列、顺序和固定设置，应用后生效" : "恢复当前视图原有的显示列和顺序，应用后生效"}
                    onClick={() => { setDraft(defaults); setAnnouncement('已恢复视图默认列，尚未应用'); }}>恢复默认</Button>
                <div className="requirement-column-footer-actions"><Button type="secondary" size="sm" h={32} radius={99}
                    onClick={() => changeOpen(false)}>{dirty ? '取消' : '关闭'}</Button>
                    <Button type="primary" size="sm" h={32} radius={99}
                        onClick={() => {
                            if (!dirty) { onOpenChange(false); return; }
                            onChange({ ...value, visible: draft.visible, order: draft.order, ...(enablePinning ? { fixedLeft: draft.fixedLeft } : {}) }); setSubmitted(true); setAnnouncement('');
                            onOpenChange(false);
                        }}>应用</Button></div>
            </div>
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}
