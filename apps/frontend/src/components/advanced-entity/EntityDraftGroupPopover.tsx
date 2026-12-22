import { useViewFieldOptions } from './ViewFieldPicker';
import { useToolbarTooltip } from './useToolbarTooltip';
import { useCallback, useEffect, useId, useRef, useState, cloneElement, type ReactElement } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { Button, SearchSelect, SelectItemCheckIcon, Tooltip } from '@gate/gate-ui';
import { InlineLoading } from '@/ui/InlineLoading';
import { IconChevronDown, IconGripVertical, IconPlus, IconX } from '@/ui/icons';
import type { EntityFieldDef } from './advancedEntityTypes';
import { MAX_ENTITY_GROUP_LEVELS, normalizeGroupFields } from './entityGroupModel';
import { FieldTypeTabs } from './FieldTypeSelect';
import { matchesFieldType, type FieldTypeCategory } from './fieldTypeCategory';
import { FilterEditingContext, useFilterDropdown } from './FilterEditingContext';
import { renderFieldIcon } from './FilterValuePresentation';
import { ManagementGroupIcon } from './ManagementToolbarIcons';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from './managementListStyles';
import { ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES, ADVANCED_ENTITY_OVERLAY_FIELD_STYLES } from './advancedEntityOverlayAtoms';
import './AdvancedFilterPopover.css';
import './RequirementGroupPopover.css';
import './RequirementToolbarSummary.css';

type Props = {
    fields: EntityFieldDef[];
    value: string[];
    onChange: (fields: string[]) => void;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    position?: 'top-start' | 'bottom-start';
    trigger?: ReactElement<{ disabled?: boolean }>;
    disabled?: boolean;
    queryFeedback?: { pending: boolean; failed: boolean; onRetry: () => void };
};

function GroupField({ fields, draft, index, invalid, onChange }: {
    fields: EntityFieldDef[]; draft: string[]; index: number; invalid: boolean; onChange: (value: string) => void;
}) {
    const dropdown = useFilterDropdown();
    const errorId = useId();
    const [category, setCategory] = useState<FieldTypeCategory>('all');
    const field = fields.find((item) => item.key === draft[index]);
    // Keep the selected field in data regardless of category/search, so its label never disappears.
    const available = fields.filter((item) => !draft.some((key, position) => position !== index && key === item.key));
    return <div className="requirement-group-field"><SearchSelect size="sm" aria-label={`第 ${index + 1} 级分组字段`}
        withinPortal h5DropdownHeight="min(360px, calc(100dvh - 32px))"
        {...dropdown.gateProps} withSearchBox searchPlaceholder="搜索字段" placeholder="请选择分组字段"
        classNames={{ ...ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES, dropdown: 'filter-select-menu requirement-group-menu' }}
        styles={ADVANCED_ENTITY_OVERLAY_FIELD_STYLES} zIndex={1500} allowDeselect={false}
        value={draft[index] || null} data={available.map((item) => ({ value: item.key, label: item.label }))}
        error={invalid} aria-describedby={invalid ? errorId : undefined}
        leftSection={field && renderFieldIcon(field)} rightSection={<IconChevronDown className="filter-chevron" size={14} stroke={1.5} aria-hidden />}
        filter={(keyword, option) => {
            const key = typeof option === 'string' ? option : option.value;
            const item = available.find((entry) => entry.key === key);
            return Boolean(item && matchesFieldType(item, category, keyword));
        }}
        nothingFound={<span>未找到匹配字段{category !== 'all' && <button type="button" className="requirement-group-show-all"
            onMouseDown={(event) => event.preventDefault()} onClick={() => setCategory('all')}>查看全部分类</button>}</span>}
        withCloseButton={false}
        dropdownTitle={<div className="requirement-group-categories">
            <FieldTypeTabs fields={available} value={category} onChange={setCategory} />
        </div>}
        renderOption={({ option, checked }) => {
            const item = fields.find((entry) => entry.key === (typeof option === 'string' ? option : option.value));
            return <span className="requirement-group-option">{item && renderFieldIcon(item)}
                <span>{item?.label}</span><SelectItemCheckIcon checked={Boolean(checked)} /></span>;
        }}
        onChange={(next: string | null) => { if (next) onChange(next); }} />
        {invalid && <div id={errorId} className="filter-error">请选择分组字段</div>}
    </div>;
}

/** Shared draft grouping; the caller owns query execution and persistence. */
export function EntityDraftGroupPopover({ fields: sourceFields, value, onChange, open, onOpenChange, position = 'bottom-start', trigger, disabled = false, queryFeedback = { pending: false, failed: false, onRetry: () => undefined } }: Props) {
    const fields = useViewFieldOptions(sourceFields, value);
    const groupable = fields.filter((field) => field.groupable);
    const applied = normalizeGroupFields(value, groupable);
    const [draft, setDraft] = useState<string[]>(applied);
    const [submitted, setSubmitted] = useState(false);
    const [showErrors, setShowErrors] = useState(false);
    const [announcement, setAnnouncement] = useState('');
    const panel = useRef<HTMLDivElement>(null);
    const nested = useRef(new Set<string>());
    const escapeFromNested = useRef(false);
    const dragIndex = useRef<number | null>(null);
    const [dragOver, setDragOver] = useState<number | null>(null);
    const tooltip = useToolbarTooltip(open);
    const titleId = useId();
    const helpId = useId();
    const dirty = JSON.stringify(draft) !== JSON.stringify(applied);
    const updating = queryFeedback.pending && (submitted || applied.length > 0);
    const setNestedOpen = useCallback((id: string, next: boolean) => {
        if (next) nested.current.add(id); else nested.current.delete(id);
    }, []);
    useEffect(() => {
        if (!open) { setDraft(value); setShowErrors(false); nested.current.clear(); return; }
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
        if (next && (disabled || groupable.length === 0)) return;
        if (!next && escapeFromNested.current) return;
        setDraft(applied); setShowErrors(false); setAnnouncement(''); onOpenChange(next);
    };
    const focusRow = (index: number, handle = false) => requestAnimationFrame(() => {
        const row = panel.current?.querySelectorAll<HTMLElement>('[data-group-row]')[index];
        (row?.querySelector<HTMLElement>(handle ? '[data-group-handle]' : 'input')
            ?? panel.current?.querySelector<HTMLElement>('[data-group-add]'))?.focus();
    });
    const move = (from: number, to: number) => {
        if (to < 0 || to >= draft.length || from === to) return;
        const next = [...draft];
        const [item] = next.splice(from, 1); next.splice(to, 0, item);
        setDraft(next); setAnnouncement(`已移至第 ${to + 1} 级，尚未应用`); focusRow(to, true);
    };
    return <Popover.Root open={open} onOpenChange={changeOpen}>
        {trigger ? <Popover.Trigger asChild>{cloneElement(trigger, { disabled: disabled || groupable.length === 0 })}</Popover.Trigger> : <Tooltip disabled={open || applied.length === 0} opened={applied.length > 0 && tooltip.opened} position="bottom-start" zIndex={1400} enterDelay={250}
            classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}
            events={{ hover: false, focus: false }} multiline label={<div className="requirement-group-summary">
                <span>{queryFeedback.failed && !queryFeedback.pending ? '分组更新失败，请打开重试' : '当前分组'}</span>
                {applied.map((key, index) => <span key={key}>{index === 0 ? '先按' : '再按'} {groupable.find((item) => item.key === key)?.label ?? key}</span>)}
            </div>}>
            <Popover.Trigger asChild><Button disabled={disabled || groupable.length === 0} {...tooltip.triggerProps} type="secondary" size="xs" h={32} px={12} radius={99}
                className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} advanced-filter-trigger requirement-group-trigger`}
                data-group-active={applied.length > 0 || undefined} aria-busy={updating || undefined}
                leftSection={updating ? <InlineLoading size={14} label="正在更新分组" aria-hidden="true" /> : <ManagementGroupIcon />}>
                {applied.length ? `分组 (${applied.length})` : '分组'}
            </Button></Popover.Trigger>
        </Tooltip>}
        <Popover.Portal><Popover.Content ref={panel} side={position === 'top-start' ? 'top' : 'bottom'} align="start" sideOffset={4} collisionPadding={16}
            className="advanced-filter-panel advanced-filter-panel-persistent requirement-group-panel" data-testid="requirement-group-panel"
            aria-labelledby={titleId} aria-describedby={helpId}
            onOpenAutoFocus={(event) => { event.preventDefault(); focusRow(0); }}
            onFocusOutside={(event) => event.preventDefault()}
            onPointerDownOutside={(event) => { if (nested.current.size) event.preventDefault(); }}>
            <div className="advanced-filter-heading"><span id={titleId}>设置分组</span>
                <div className="advanced-filter-heading-status" role="status" aria-live="polite">
                    {dirty && <span className="advanced-filter-dirty">未应用修改</span>}
                    {(!dirty || queryFeedback.pending || queryFeedback.failed) && <div className="advanced-filter-query-feedback">
                        {queryFeedback.pending ? '更新中…' : queryFeedback.failed ? '分组更新失败' : submitted
                            ? applied.length ? `已应用 · ${applied.length}级分组` : '已取消分组' : '当前分组'}
                        {queryFeedback.failed && !queryFeedback.pending && <Button type="text" size="xs" aria-label="重试分组查询" onClick={queryFeedback.onRetry}>重试</Button>}
                    </div>}
                </div>
            </div>
            <div className="advanced-filter-body">
                <FilterEditingContext.Provider value={{ showErrors, setNestedOpen }}>
                    <div className="requirement-group-rules">{draft.map((key, index) => <div key={key || `empty-${index}`} data-group-row
                        className="requirement-group-row" data-drag-over={dragOver === index || undefined}
                        onDragOver={(event) => { if (dragIndex.current !== null) { event.preventDefault(); setDragOver(index); } }}
                        onDragLeave={() => setDragOver(null)} onDrop={(event) => { event.preventDefault(); if (dragIndex.current !== null) move(dragIndex.current, index); dragIndex.current = null; setDragOver(null); }}>
                        <span className="requirement-group-level">第{index + 1}级</span>
                        <GroupField fields={groupable} draft={draft} index={index} invalid={showErrors && !key}
                            onChange={(next) => { setDraft(draft.map((item, position) => position === index ? next : item)); focusRow(index); }} />
                        <button type="button" className="filter-remove" aria-label={`删除第 ${index + 1} 级分组`}
                            onClick={() => { setDraft(draft.filter((_, position) => position !== index)); focusRow(Math.min(index, draft.length - 2)); }}>
                            <IconX size={14} stroke={1.5} aria-hidden /></button>
                        <button type="button" className="requirement-group-handle" data-group-handle disabled={draft.length < 2} draggable={draft.length > 1}
                            aria-label={`调整第 ${index + 1} 级分组层级`} title="拖动或按 ↑ ↓ 调整层级"
                            onKeyDown={(event) => { if (event.key === 'ArrowUp' || event.key === 'ArrowDown') { event.preventDefault(); move(index, index + (event.key === 'ArrowUp' ? -1 : 1)); } }}
                            onDragStart={(event) => { dragIndex.current = index; event.dataTransfer.effectAllowed = 'move'; event.dataTransfer.setData('text/plain', String(index)); }}
                            onDragEnd={() => { dragIndex.current = null; setDragOver(null); }}><IconGripVertical size={14} stroke={1.5} aria-hidden /></button>
                    </div>)}</div>
                </FilterEditingContext.Provider>
                <div className="requirement-group-actions"><Button type="text" size="sm" className="filter-action" data-group-add
                    leftSection={<IconPlus size={14} stroke={1.5} aria-hidden />} disabled={draft.length >= MAX_ENTITY_GROUP_LEVELS || draft.length >= groupable.length}
                    onClick={() => { setDraft([...draft, '']); focusRow(draft.length); }}>添加分组</Button>
                    <span id={helpId}>最多 {MAX_ENTITY_GROUP_LEVELS} 级，自上而下分组</span></div>
                <span role="status" className="sr-only">{announcement}</span>
            </div>
            <div className="advanced-filter-footer">
                <Button type="text" size="sm" className="advanced-filter-clear" disabled={!draft.length}
                    onClick={() => { setDraft([]); setShowErrors(false); focusRow(-1); }}>清空全部条件</Button>
                <div className="requirement-group-footer-actions"><Button type="secondary" size="sm" h={32} radius={99} onClick={() => changeOpen(false)}>{dirty ? '取消' : '关闭'}</Button>
                    <Button type="primary" size="sm" h={32} radius={99} aria-disabled={dirty && queryFeedback.pending}
                        onClick={() => {
                            if (!dirty) { onOpenChange(false); return; }
                            if (queryFeedback.pending) return;
                            const invalidIndex = draft.findIndex((key) => !key);
                            if (invalidIndex >= 0) { setShowErrors(true); focusRow(invalidIndex); return; }
                            setSubmitted(true); setShowErrors(false); setAnnouncement(''); onChange(normalizeGroupFields(draft, groupable));
                            onOpenChange(false);
                        }}>{dirty && queryFeedback.pending ? '更新中…' : '应用'}</Button></div>
            </div>
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}
