import { getBusinessFilterPresentation, sortBusinessFilterOptions, sortBusinessFilterIds } from './businessFilterPresentation';
import { FieldTypeSelect } from './FieldTypeSelect';
import { EmptyState } from '@/ui/EmptyState';
import { presentCreatorFilter, isReplacedPersonnelShortcut, getPersonnelFilterOperatorOptions } from './selectionFilterValue';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { OPERATOR_LABELS } from './filterPresentation';
import { ConcentricRing as GateLoading } from '@/ui/ConcentricRing';
import {
    Fragment,
    useCallback,
    useContext,
    useId,
    useEffect,
    useMemo,
    useRef,
    useState,
    type MouseEvent as ReactMouseEvent,
    type ReactNode,
    type ElementRef,
} from 'react';
import { IconPlus, IconX, IconTrash, IconChevronDown } from '@/ui/icons';
import { FilterEditingContext, useFilterDropdown } from './FilterEditingContext';
import { getFilterValueError } from './filterEditing';
import './AdvancedFilterPopover.css';
import './RequirementToolbarSummary.css';
import styles from './AdvancedFilterBuilder.module.css';


import {
    AsyncSearchMultiSelect as GateAsyncSearchMultiSelect,
    AsyncSearchSelect as GateAsyncSearchSelect,
    Button as GateButton,
    Input as GateInput,
    NumberInput as GateNumberInput,
    SearchMultiSelect as GateSearchMultiSelect,
    SearchSelect as GateSearchSelect,
    Select as GateSelect,
    SelectItemCheckIcon as GateSelectItemCheckIcon,
    type SelectProps as GateSelectProps,
} from '@/ui/compat';
import { CascaderSelect } from '@/ui';
import { OverflowTooltipText as SharedOverflowTooltipText } from '@/ui/OverflowTooltipText';
import { renderFieldIcon, renderValueLabel } from './FilterValuePresentation';
import { Tag } from '@/ui/Tag';
import { BusinessLineMultiCascader } from '@/components/BusinessLineMultiCascader';
import { isRelatedFilterGroup } from './filterDraftValidation';
import { isSelectionListOperator } from './selectionFilterValue';
import type {
    EntityFieldDef,
    FieldOptionsLoader,
    FilterCondition,
    FilterGroup,
    FilterOperator,
    SelectOption,
} from './advancedEntityTypes';
import {
    ensureSelectOptionsForValues,
    fromCascaderValue,
    getFilterConditionRenderIssue,
    hasHierarchicalSelectOptions,
    mergeFilterConditionOptions,
    normalizeSelectOptions,
    toCascaderValue,
    updateFilterConditionValue,
} from './advancedEntityModel';
import {
    ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES,
    ADVANCED_ENTITY_OVERLAY_FIELD_CSS_VARS,
    ADVANCED_ENTITY_OVERLAY_FIELD_STYLES,
    AdvancedEntityOverlayLogicIcon,
    AdvancedEntityOverlayCloseIcon,
} from './advancedEntityOverlayAtoms';
import { ManagementDatePicker, ManagementDateRangePicker } from './ManagementDatePicker';
import { getNumericFilterRangeError } from './numericFilterRange';
import { TEMPORAL_PRESET_OPTIONS, isRelativeTemporalValue, changeTemporalPreset, getTemporalFilterOperatorOptions, formatPickedTemporalCondition, formatPickedFilterDate, parsePickedFilterDate } from './temporalFilterValue';

export type AdvancedFilterBuilderProps = {
    fields: EntityFieldDef[];
    value?: FilterGroup;
    onChange: (value: FilterGroup) => void;
    readOnly?: boolean;
    searchUserOptions?: (keyword: string) => Promise<SelectOption[]>;
    resolveUserOptions?: (userIds: string[]) => Promise<SelectOption[]>;
    loadFieldOptions?: FieldOptionsLoader;
    onDatePickerOpenChange?: (open: boolean) => void;
};



const FILTER_CONTROL_CLASS_NAME = `min-w-0 w-full ${ADVANCED_ENTITY_OVERLAY_FIELD_CSS_VARS}`;
const FILTER_DROPDOWN_MAX_WIDTH = 500;
const FILTER_DATE_PICKER_Z_INDEX = 1500;
type FilterDropdownSizeOptions = Exclude<NonNullable<GateSelectProps['middlewares']>['size'], boolean | undefined>;
type FilterDropdownSizeApplyArgs = Parameters<NonNullable<FilterDropdownSizeOptions['apply']>>[0];

const FILTER_DROPDOWN_MIDDLEWARES: NonNullable<GateSelectProps['middlewares']> = {
    // Use the viewport so menus can flip above a row near the screen bottom.
    flip: { boundary: [], rootBoundary: 'viewport', padding: 8 },
    shift: { boundary: [], rootBoundary: 'viewport' },
    size: {
        boundary: [],
        rootBoundary: 'viewport',
        apply: ({ availableWidth, availableHeight, elements, rects }: FilterDropdownSizeApplyArgs) => {
            const boundedMaxWidth = Math.min(
                FILTER_DROPDOWN_MAX_WIDTH,
                Math.max(0, availableWidth),
            );
            const matchedMinWidth = Math.min(rects.reference.width, boundedMaxWidth);

            elements.floating.style.minWidth = `${matchedMinWidth}px`;
            elements.floating.style.maxWidth = `${boundedMaxWidth}px`;
            elements.floating.style.setProperty('--filter-dropdown-max-height', `${Math.max(0, availableHeight)}px`);
        },
    },
};

type FilterDropdownOption = Parameters<NonNullable<GateSelectProps['renderOption']>>[0];

function OverflowTooltipText({ children }: { children: ReactNode }) {
    return (
        <SharedOverflowTooltipText
            className="block min-w-0 flex-1 truncate text-[12px] font-normal leading-[1.3]"
            tooltipClassName="requirement-toolbar-summary-tooltip"
        >
            {children}
        </SharedOverflowTooltipText>
    );
}

function renderFilterDropdownOption({ option, checked }: FilterDropdownOption) {
    const optionValue = typeof option === 'string' ? option : option.value;
    const optionLabel = typeof option === 'string' ? option : option.label || optionValue;

    return (
        <div className="flex min-w-0 flex-1 items-center gap-2">
            <OverflowTooltipText>{optionLabel}</OverflowTooltipText>
            <GateSelectItemCheckIcon checked={Boolean(checked)} />
        </div>
    );
}

function valueOptionRenderer(field: EntityFieldDef, options: SelectOption[]) {
    return ({ option, checked }: FilterDropdownOption) => {
        const value = typeof option === 'string' ? option : option.value;
        const item = options.find((entry) => entry.value === value)
            ?? { value, label: typeof option === 'string' ? option : option.label || value };
        return <div className="flex min-w-0 flex-1 items-center gap-2">
            <OverflowTooltipText>{renderValueLabel(item, field)}</OverflowTooltipText>
            <GateSelectItemCheckIcon checked={Boolean(checked)} />
        </div>;
    };
}

const FILTER_VALUE_DROPDOWN_PROPS = {
    maxDropdownHeight: 'min(300px, var(--filter-dropdown-max-height, 300px))',
    withinPortal: true,
    h5DropdownHeight: 'min(360px, calc(100dvh - 32px))',
    withCloseButton: false,
    rightSection: <IconChevronDown className="filter-chevron" size={14} stroke={1.5} aria-hidden />,
    classNames: {
        ...ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES,
        dropdown: 'filter-select-menu',
        option: '!min-w-0 !max-w-full !whitespace-nowrap',
    },
    styles: ADVANCED_ENTITY_OVERLAY_FIELD_STYLES,
    popoverWidth: 'max-content' as const,
    popoverMaxWidth: FILTER_DROPDOWN_MAX_WIDTH,
    middlewares: FILTER_DROPDOWN_MIDDLEWARES,
    renderOption: renderFilterDropdownOption,
    zIndex: 1500,
};

type FilterMultiValueTargetProps = {
    value?: string[];
    onClick: (event?: ReactMouseEvent<HTMLButtonElement>) => void;
    dropdownOpened?: boolean;
    disabled?: boolean;
    invalid?: boolean;
};

type FilterSelectedItem = { value: string; label: string; content: ReactNode };

/** Trigger and remove buttons are siblings, never nested interactive elements. */
function FilterMultiTarget({ items, placeholder, onClick, onRemove, dropdownOpened = false, disabled = false, invalid = false }: {
    items: FilterSelectedItem[];
    placeholder: string;
    onRemove: (value: string) => void;
} & FilterMultiValueTargetProps) {
    return (
        <div className="filter-multi-target" data-open={dropdownOpened || undefined} data-disabled={disabled || undefined} data-invalid={invalid || undefined}>
            <button type="button" className="filter-multi-trigger" aria-expanded={dropdownOpened}
                aria-label={items.length ? items.map((item) => item.label).join(', ') : placeholder}
                title={items.length ? items.map((item) => item.label).join('、') : undefined}
                disabled={disabled} onClick={onClick} />
            <span className="filter-multi-tags">
                {items.length ? items.map((item, index) => (
                    <span className="filter-selected-tag" key={item.value} title={item.label}
                        onClick={(event) => {
                            if (disabled) return;
                            event.stopPropagation();
                            const trigger = event.currentTarget.closest('.filter-multi-target')?.querySelector<HTMLButtonElement>('.filter-multi-trigger');
                            trigger?.focus();
                            trigger?.click();
                        }}>
                        {item.content}
                        <button type="button" className="filter-tag-remove" aria-label={`移除${item.label}`}
                            title={`移除${item.label}`} disabled={disabled}
                            onPointerDown={(event) => event.stopPropagation()}
                            onMouseDown={(event) => event.stopPropagation()}
                            onKeyDown={(event) => {
                                if (event.key === 'Enter' || event.key === ' ') event.stopPropagation();
                            }}
                            onClick={(event) => {
                                event.preventDefault();
                                event.stopPropagation();
                                const container = event.currentTarget.closest('.filter-value');
                                onRemove(item.value);
                                requestAnimationFrame(() => {
                                    const buttons = container?.querySelectorAll<HTMLButtonElement>('.filter-tag-remove');
                                    const next = buttons?.[Math.min(index, buttons.length - 1)];
                                    (next ?? container?.querySelector<HTMLButtonElement>('.filter-multi-trigger'))?.focus();
                                });
                            }}>
                            <IconX size={12} stroke={1.5} aria-hidden />
                        </button>
                    </span>
                )) : <span className="filter-placeholder">{placeholder}</span>}
            </span>
            <IconChevronDown size={14} stroke={1.5} aria-hidden className={`filter-chevron shrink-0 ${dropdownOpened ? 'rotate-180' : ''}`} />
        </div>
    );
}

function createFilterMultiValueTarget(options: SelectOption[], placeholder: string, field: EntityFieldDef, onRemove: (value: string) => void) {
    return function FilterMultiValueTarget({ value = [], ...props }: FilterMultiValueTargetProps) {
        const items = sortBusinessFilterIds(value, options, field).map((itemValue) => {
            const option = options.find((item) => item.value === itemValue) ?? { value: itemValue, label: itemValue };
            return { value: itemValue, label: getBusinessFilterPresentation(option, field).label, content: renderValueLabel(option, field, true) };
        });
        return <FilterMultiTarget {...props} items={items} placeholder={placeholder} onRemove={onRemove} />;
    };
}

function renderCascaderFilterLabel(option: { value: string; label?: ReactNode }, field: EntityFieldDef) {
    const valueOption = { value: option.value, label: String(option.label ?? option.value) };
    return getBusinessFilterPresentation(valueOption, field).unavailable ? renderValueLabel(valueOption, field) : option.label;
}

function createCascaderMultiValueTarget(options: SelectOption[], placeholder: string, field: EntityFieldDef) {
    const labelByValue = new Map(options.map((option) => [option.value, option.label]));
    return function CascaderMultiValueTarget({ value = [], selectedOptions, onClick, onRemove, ...props }: {
        value: string[];
        selectedOptions: Array<{ value: string; label: ReactNode }>;
        onClick: () => void;
        onRemove: (value: string) => void;
        dropdownOpened?: boolean;
        disabled?: boolean;
    }) {
        const items = sortBusinessFilterIds(value, options, field).map((itemValue) => {
            const label = String(selectedOptions.find((option) => option.value === itemValue)?.label ?? labelByValue.get(itemValue) ?? itemValue);
            const option = { value: itemValue, label };
            const presentation = getBusinessFilterPresentation(option, field);
            return { value: itemValue, label: presentation.label, content: presentation.unavailable
                ? renderValueLabel(option, field, true)
                : <Tag variant="status" tone="muted" className="filter-value-tag">{label}</Tag> };
        });
        return <FilterMultiTarget {...props} items={items} placeholder={placeholder} onRemove={onRemove}
            onClick={(event) => { event?.preventDefault(); event?.stopPropagation(); onClick(); }} />;
    };
}
export function AdvancedFilterBuilder({
    fields,
    value,
    onChange,
    readOnly = false,
    searchUserOptions,
    resolveUserOptions,
    loadFieldOptions,
    onDatePickerOpenChange,
}: AdvancedFilterBuilderProps) {
    const user = useCurrentUserStore((state) => state.user);
    const root = presentCreatorFilter(value ?? createFilterGroup('and', fields, false), fields, user);
    const nestingDepth = getFilterGroupDepth(root);
    // Reserve readable controls plus each nested card, connector and group action gutter.

    return (
        <fieldset
            disabled={readOnly}
            aria-disabled={readOnly}
            data-filter-builder-read-only={readOnly ? 'true' : 'false'}
            className={`m-0 min-w-0 border-0 p-0 ${readOnly
                ? 'pointer-events-none select-none opacity-60 [&_[data-filter-condition-remove]]:invisible [&_[data-filter-group-actions]]:hidden'
                : ''}`}
        >
        <div
            className={`min-w-0 max-w-full pb-1 ${styles.scrollArea}`}
            role={nestingDepth > 0 ? 'region' : undefined}
            aria-label={nestingDepth > 0 ? '筛选条件编辑区，可横向滚动' : undefined}
            tabIndex={nestingDepth > 0 ? 0 : undefined}
            data-filter-scroll-area
        >
            <div style={{ minWidth: nestingDepth > 0 ? 520 + nestingDepth * 114 : undefined }}>
                <FilterGroupEditor
                    group={root}
                    fields={fields}
                    depth={0}
                    onChange={onChange}
                    onRemove={undefined}
                    searchUserOptions={searchUserOptions}
                    resolveUserOptions={resolveUserOptions}
                    loadFieldOptions={loadFieldOptions}
                    onDatePickerOpenChange={onDatePickerOpenChange}
                />
            </div>
        </div>
        </fieldset>
    );
}

export function getFilterGroupDepth(group: FilterGroup | undefined): number {
    return (group?.children ?? []).reduce((deepest, child) => child.type === 'group'
        ? Math.max(deepest, 1 + getFilterGroupDepth(child)) : deepest, 0);
}

function FilterGroupEditor({
    path = [],
    group,
    fields,
    depth,
    onChange,
    onRemove,
    searchUserOptions,
    resolveUserOptions,
    loadFieldOptions,
    onDatePickerOpenChange,
}: {
    path?: number[];
    group: FilterGroup;
    fields: EntityFieldDef[];
    depth: number;
    onChange: (value: FilterGroup) => void;
    onRemove?: () => void;
    searchUserOptions?: (keyword: string) => Promise<SelectOption[]>;
    resolveUserOptions?: (userIds: string[]) => Promise<SelectOption[]>;
    loadFieldOptions?: FieldOptionsLoader;
    onDatePickerOpenChange?: (open: boolean) => void;
}) {
    const childKeys = useRef(new WeakMap<object, number>());
    const nextChildKey = useRef(0);
    const childKey = (child: FilterGroup | FilterCondition) => {
        let key = childKeys.current.get(child);
        if (key === undefined) { key = nextChildKey.current++; childKeys.current.set(child, key); }
        return key;
    };
    const updateChild = (index: number, child: FilterGroup | FilterCondition) => {
        childKeys.current.set(child, childKey(group.children[index]));
        onChange({
            ...group,
            children: group.children.map((item, idx) => (idx === index ? child : item)),
        });
    };
    const removeChild = (index: number) => {
        onChange({
            ...group,
            children: group.children.filter((_, idx) => idx !== index),
        });
    };
    const addCondition = () => {
        onChange({ ...group, children: [...group.children, createFilterCondition(fields)] });
    };
    const addGroup = () => {
        onChange({ ...group, children: [...group.children, createFilterGroup('and', fields)] });
    };

    const hasChildren = group.children.length > 0;
    const showLogicControl = group.children.length > 1;
    const { showErrors } = useContext(FilterEditingContext);
    const addConditionButton = (
        <GateButton
            size="sm"
            type="text"
            leftSection={<IconPlus size={14} stroke={1.5} aria-hidden />}
            className="filter-action"
            onClick={addCondition}
        >
            添加筛选条件
        </GateButton>
    );
    const addGroupButton = (
        <GateButton
            size="sm"
            type="text"
            leftSection={<IconPlus size={14} stroke={1.5} aria-hidden />}
            className="filter-action"
            onClick={addGroup}
        >
            添加条件组
        </GateButton>
    );
    const groupActions = (
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-4">
            {addConditionButton}
            {addGroupButton}
            <GateButton size="sm" type="text" className="filter-action" disabled={!hasChildren}
                onClick={() => { if (hasChildren) onChange({ ...group, logic: 'and', children: [{ ...group }, createFilterCondition(fields)] }); }}>
                组合现有条件并添加
            </GateButton>
            {onRemove ? (
                <GateButton
                    size="sm"
                    type="text"
                    leftSection={<IconTrash size={14} stroke={1.5} aria-hidden />}
                    className="filter-action filter-action-remove !ml-auto"
                    onClick={(event) => {
                        const panel = event.currentTarget.closest('[data-testid="advanced-filter-panel"]');
                        onRemove?.();
                        requestAnimationFrame(() => panel?.querySelector<HTMLElement>('[data-filter-group-actions] button')?.focus());
                    }}
                >
                    删除组
                </GateButton>
            ) : null}
        </div>
    );

    return (
        <div role="group" aria-label={depth === 0 ? "全部筛选条件" : "筛选条件组"} className="filter-group min-w-0" data-filter-group-depth={depth} data-filter-node-path={path.join('.')}>
            {!hasChildren && depth > 0 && showErrors && <span role="alert">空条件组，请添加条件或删除该组</span>}
            {hasChildren ? (
                <>
                    <div
                        className={`flex items-stretch ${showLogicControl ? 'gap-4' : ''}`}
                        data-filter-group-content
                        data-filter-group-logic-visible={showLogicControl ? 'true' : 'false'}
                    >
                        {showLogicControl ? (
                            <div className="filter-logic-lane">
                                <span className="filter-logic-bracket" aria-hidden />
                                <button
                                    type="button"
                                    className="filter-logic-toggle"
                                    aria-label={`条件逻辑：${group.logic === 'and' ? '且' : '或'}，点击切换`}
                                    title={group.logic === 'and' ? '满足全部条件，点击切换为任一条件' : '满足任一条件，点击切换为全部条件'}
                                    onClick={() => onChange({ ...group, logic: group.logic === 'and' ? 'or' : 'and' })}
                                >
                                    <span>{group.logic === 'and' ? '且' : '或'}</span>
                                    <AdvancedEntityOverlayLogicIcon />
                                </button>
                            </div>
                        ) : depth > 0 ? <div className="w-12 shrink-0" aria-hidden /> : null}
                        <div className="min-w-0 flex-1">
                            <div className="space-y-1.5">
                                {group.children.map((child, index) => child.type === 'group' ? (
                                    <FilterGroupEditor
                                        key={`group-${childKey(child)}`}
                                        group={child}
                                        path={[...path, index]}
                                        fields={fields}
                                        depth={depth + 1}
                                        onChange={(next) => updateChild(index, next)}
                                        onRemove={() => removeChild(index)}
                                        searchUserOptions={searchUserOptions}
                                        resolveUserOptions={resolveUserOptions}
                                        loadFieldOptions={loadFieldOptions}
                                        onDatePickerOpenChange={onDatePickerOpenChange}
                                    />
                                ) : (
                                    <div key={`condition-${childKey(child)}`} data-filter-node-path={[...path, index].join('.')}>
                                        <FilterConditionEditor
                                            condition={child}
                                            fields={fields}
                                            onChange={(next) => updateChild(index, next)}
                                            onRemove={() => removeChild(index)}
                                            searchUserOptions={searchUserOptions}
                                            resolveUserOptions={resolveUserOptions}
                                            loadFieldOptions={loadFieldOptions}
                                            onDatePickerOpenChange={onDatePickerOpenChange}
                                        />
                                    </div>
                                ))}
                            </div>
                        </div>
                    </div>
                    <div
                        className={`mt-3 flex items-center ${showLogicControl || depth > 0 ? 'pl-12' : ''}`}
                        data-filter-group-actions
                    >
                        {groupActions}
                    </div>
                </>
            ) : (
                <div
                    className={depth === 0 ? 'flex items-center' : 'flex items-center pl-12'}
                    data-filter-group-actions
                >
                    {groupActions}
                </div>
            )}
        </div>
    );
}

function FilterConditionEditor({
    condition,
    fields,
    onChange,
    onRemove,
    searchUserOptions,
    resolveUserOptions,
    loadFieldOptions,
    onDatePickerOpenChange,
}: {
    condition: FilterCondition;
    fields: EntityFieldDef[];
    onChange: (value: FilterCondition) => void;
    onRemove: () => void;
    searchUserOptions?: (keyword: string) => Promise<SelectOption[]>;
    resolveUserOptions?: (userIds: string[]) => Promise<SelectOption[]>;
    loadFieldOptions?: FieldOptionsLoader;
    onDatePickerOpenChange?: (open: boolean) => void;
}) {
    const fieldDropdown = useFilterDropdown();
    const operatorDropdown = useFilterDropdown();
    const { showErrors } = useContext(FilterEditingContext);
    const errorId = useId();
    const error = showErrors ? getFilterValueError(condition, fields) : undefined;
    const renderIssue = getFilterConditionRenderIssue(condition, fields);
    const field = fields.find((item) => item.key === condition.field);
    if (!condition.field) {
        return <div className="grid grid-cols-[minmax(0,1fr)_140px_minmax(0,1fr)_20px] items-start gap-1.5">
            <FieldTypeSelect fields={fields} size="sm" className={FILTER_CONTROL_CLASS_NAME} {...FILTER_VALUE_DROPDOWN_PROPS}
                {...fieldDropdown.gateProps} aria-label="筛选字段" placeholder="请选择筛选项" value={null} allowDeselect={false}
                data={fields.filter(item => !item.groupOnly && item.key !== 'mine_created' && !isReplacedPersonnelShortcut(item.key, fields)).map(item => ({ value: item.key, label: item.label }))}
                nothingFound={<div className="flex min-h-[80px] items-center justify-center"><EmptyState variant="compact" label="暂无匹配字段" /></div>}
                onChange={(key: string | null) => { const selected = fields.find(item => item.key === key); if (selected) onChange({ type: 'condition', field: selected.key, op: selected.operators[0] ?? 'eq', value: getDefaultConditionValue(selected) }); }} />
            <GateSelect size="sm" className={FILTER_CONTROL_CLASS_NAME} classNames={{ ...ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES, input: `${ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES.input} !border-0` }} styles={ADVANCED_ENTITY_OVERLAY_FIELD_STYLES} data={[]} value={null} placeholder="运算符" aria-label="运算符" disabled />
            <GateInput size="sm" h={28} className={FILTER_CONTROL_CLASS_NAME} classNames={{ ...ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES, input: `${ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES.input} !border-0` }} styles={ADVANCED_ENTITY_OVERLAY_FIELD_STYLES} placeholder="请选择目标值" disabled />
            <button type="button" aria-label="删除筛选条件" title="删除这条筛选条件" className="mt-1 inline-flex size-5 cursor-pointer items-center justify-center border-0 bg-transparent p-[3px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]" onClick={onRemove}><AdvancedEntityOverlayCloseIcon /></button>
        </div>;
    }

    if (renderIssue || !field) {
        return (
            <div className="rounded-md border border-[#ffccc7] bg-[#fff2f0] px-3 py-2">
                <div className="flex items-start gap-3">
                    <div className="grid min-w-0 flex-1 grid-cols-[minmax(140px,1fr)_minmax(140px,1fr)_minmax(180px,1.4fr)] gap-2 text-[12px]">
                        <FilterFallbackValue label="字段" value={condition.field || '未提供'} />
                        <FilterFallbackValue
                            label="操作符"
                            value={condition.backendOperator ?? condition.op ?? '未提供'}
                        />
                        <FilterFallbackValue label="目标值" value={formatFallbackValue(condition.value)} />
                    </div>
                    <GateButton
                        data-filter-condition-remove="true"
                        aria-label="删除无法渲染的筛选条件"
                        size="xs"
                        type="red"
                        h={32}
                        w={32}
                        px={0}
                        onClick={(event) => {
                        const panel = event.currentTarget.closest('[data-testid="advanced-filter-panel"]');
                        onRemove?.();
                        requestAnimationFrame(() => panel?.querySelector<HTMLElement>('[data-filter-group-actions] button')?.focus());
                    }}
                    >
                        <IconTrash size={14} stroke={1.5} aria-hidden />
                    </GateButton>
                </div>
                <div className="mt-1.5 text-[12px] text-[#cf1322]">
                    {renderIssue}。原始条件已保留，不会被静默隐藏。
                </div>
            </div>
        );
    }

    const operatorOptions = normalizeSelectOptions(getTemporalFilterOperatorOptions(field) ?? getPersonnelFilterOperatorOptions(field, condition.op) ?? field.operators.map((op) => ({
        value: op,
        label: field.operatorLabels?.[op] ?? OPERATOR_LABELS[op] ?? op,
    })));
    const fieldOptions = ensureSelectOptionsForValues(
        fields.filter((item) => !item.groupOnly && (item.key !== 'mine_created' || condition.field === item.key) && !isReplacedPersonnelShortcut(item.key, fields)).map((item) => ({ value: item.key, label: item.label })),
        condition.field ? [condition.field] : [],
    );

    return (
<div>
        <div className="filter-condition" role="group" aria-label="筛选条件">
            <FieldTypeSelect fields={fields}
                size="sm"
                className={FILTER_CONTROL_CLASS_NAME}
                {...FILTER_VALUE_DROPDOWN_PROPS}
                {...fieldDropdown.gateProps}
                aria-label="筛选字段"
                leftSection={renderFieldIcon(field)}
                renderOption={({ option, checked }) => {
                    const item = fields.find((entry) => entry.key === (typeof option === 'string' ? option : option.value));
                    return <div className="flex min-w-0 flex-1 items-center gap-2">
                        {item && renderFieldIcon(item)}
                        <OverflowTooltipText>{item?.label ?? condition.field}</OverflowTooltipText>
                        <GateSelectItemCheckIcon checked={Boolean(checked)} />
                    </div>;
                }}
                value={condition.field}
                data={fieldOptions}
                nothingFound={<div className="flex min-h-[80px] items-center justify-center px-4 py-4"><EmptyState variant="compact" label="暂无匹配字段" /></div>}
                allowDeselect={false}
                onChange={(nextField: string | null) => {
                    if (!nextField) return;
                    const nextDef = fields.find((item) => item.key === nextField) ?? fields[0];
                    onChange({
                        type: 'condition',
                        field: nextDef.key,
                        op: nextDef.operators[0] ?? 'eq',
                        value: getDefaultConditionValue(nextDef),
                    });
                }}
            />

            <GateSelect
                size="sm"
                className={FILTER_CONTROL_CLASS_NAME}
                {...FILTER_VALUE_DROPDOWN_PROPS}
                {...operatorDropdown.gateProps}
                aria-label="筛选操作符"
                value={condition.op}
                data={operatorOptions}
                allowDeselect={false}
                onChange={(op: string | null) => {
                    if (!op) return;
                    onChange({
                        type: 'condition',
                        field: condition.field,
                        op: op as FilterOperator,
                        value: op === 'empty' || op === 'notEmpty' ? undefined : field.type === 'date' && isRelativeTemporalValue(condition.value) ? condition.value : field.related && isRelatedFilterGroup(condition.value) ? condition.value : getDefaultConditionValue(field),
                    });
                }}
            />
            <div className="filter-value" data-filter-invalid={error ? "true" : undefined} role="group" aria-label={`${field.label}目标值`} aria-invalid={Boolean(error)} aria-describedby={error ? errorId : undefined}>
            {renderConditionValue(
                field,
                condition,
                onChange,
                searchUserOptions,
                resolveUserOptions,
                loadFieldOptions,
                onDatePickerOpenChange,
            )}
            </div>
            <button
                data-filter-condition-remove="true"
                type="button"
                aria-label="删除筛选条件"
                className="filter-remove"
                onClick={(event) => {
                        const panel = event.currentTarget.closest('[data-testid="advanced-filter-panel"]');
                        onRemove?.();
                        requestAnimationFrame(() => panel?.querySelector<HTMLElement>('[data-filter-group-actions] button')?.focus());
                    }}
            >
                <IconX size={14} stroke={1.5} aria-hidden />
            </button>
            {error && <div className="filter-error" id={errorId} role="alert">{error}</div>}
        </div>
        {field.related && condition.op !== 'empty' && condition.op !== 'notEmpty' ? (
            <div className="mt-2 border-y-0 border-r-0 border-l border-solid border-[var(--color-line-divider-strong,var(--app-border))] pl-3" aria-label={`${field.label}的子条件`}>
                <AdvancedFilterBuilder
                    fields={field.related.fields}
                    value={isRelatedFilterGroup(condition.value) ? condition.value : undefined}
                    onChange={(value) => onChange({ type: 'condition', field: condition.field, op: condition.op, value })}
                    searchUserOptions={searchUserOptions}
                    resolveUserOptions={resolveUserOptions}
                    loadFieldOptions={loadFieldOptions ? (key, keyword) => loadFieldOptions(`${field.key}.${key}`, keyword) : undefined}
                    onDatePickerOpenChange={onDatePickerOpenChange}
                />
            </div>
        ) : null}
        </div>
    );
}

function FilterFallbackValue({ label, value }: { label: string; value: string }) {
    return (
        <div className="min-w-0 rounded border border-[#ffccc7] bg-white px-2 py-1.5">
            <div className="text-[11px] text-[var(--app-text-muted)]">{label}</div>
            <div className="truncate text-[12px] text-[var(--app-text)]" title={value}>{value}</div>
        </div>
    );
}

function formatFallbackValue(value: unknown): string {
    if (value === undefined) return '未提供';
    if (typeof value === 'string') return value || '空字符串';
    try {
        return JSON.stringify(value);
    } catch {
        return String(value);
    }
}

function renderClearableSelection(target: ReactNode, field: EntityFieldDef, condition: FilterCondition, onChange: (value: FilterCondition) => void) {
    const hasValue = Array.isArray(condition.value) ? condition.value.length > 0 : condition.value !== undefined && condition.value !== null && condition.value !== '';
    return (
        <div className="relative min-w-0 [&_input]:!pr-7">
            {target}
            {hasValue ? (
                <button
                    type="button"
                    aria-label="清空目标值"
                    className="absolute right-2 top-1.5 inline-flex size-4 cursor-pointer items-center justify-center rounded-full border-0 bg-[var(--color-cmpt-input,#f5f6f7)] p-0 text-[var(--color-text-text-tertiary,var(--app-text-muted))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                    onMouseDown={(event) => event.preventDefault()}
                    onClick={(event) => {
                        event.stopPropagation();
                        onChange(updateFilterConditionValue(condition, isSelectionListOperator(condition.op) ? [] : undefined, field.options));
                    }}
                >
                    <AdvancedEntityOverlayCloseIcon />
                </button>
            ) : null}
        </div>
    );
}

function renderConditionValue(
    field: EntityFieldDef,
    condition: FilterCondition,
    onChange: (value: FilterCondition) => void,
    searchUserOptions?: (keyword: string) => Promise<SelectOption[]>,
    resolveUserOptions?: (userIds: string[]) => Promise<SelectOption[]>,
    loadFieldOptions?: FieldOptionsLoader,
    onDatePickerOpenChange?: (open: boolean) => void,
) {
    if (field.related) return <span aria-hidden />;
    if (condition.op === 'empty' || condition.op === 'notEmpty') {
        return <span className="filter-value-hint">无需填写目标值</span>;
    }
    if (field.type === 'mine') {
        return (
            <span className="filter-value-hint">
                当前登录用户
            </span>
        );
    }
    if (field.type === 'user') {
        return renderClearableSelection(
            <RemoteUserSelect
                key={field.key}
                field={field}
                condition={condition}
                onChange={onChange}
                searchUserOptions={searchUserOptions}
                resolveUserOptions={resolveUserOptions}
                loadFieldOptions={field.optionsLoadable ? loadFieldOptions : undefined}
            />, field, condition, onChange,
        );
    }
    if (field.optionsSearchable && loadFieldOptions) {
        return (
            <RemoteFilterOptionSelect
                key={field.key}
                field={field}
                condition={condition}
                onChange={onChange}
                loadFieldOptions={loadFieldOptions}
            />
        );
    }
    if (field.options !== undefined || (field.optionsLoadable && loadFieldOptions)) {
        return renderClearableSelection(
            <FilterOptionSelect
                key={field.key}
                field={field}
                condition={condition}
                onChange={onChange}
                loadFieldOptions={loadFieldOptions}
            />, field, condition, onChange,
        );
    }
    if (field.type === 'date') return <FilterTemporalValue field={field} condition={condition} onChange={onChange} onDatePickerOpenChange={onDatePickerOpenChange} />;
    if (field.type === 'number') {
        if (condition.op === 'between') {
            const values = Array.isArray(condition.value) ? condition.value : ['', ''];
            const error = getNumericFilterRangeError(condition.value);
            return (
                <div className="min-w-0">
                    <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-1">
                        {(['最小值', '最大值'] as const).map((label, index) => (
                            <Fragment key={label}>
                                {index === 1 && <span className="text-[var(--app-text-muted)]">～</span>}
                                <GateNumberInput
                                    size="sm"
                                    h={28}
                                    className={FILTER_CONTROL_CLASS_NAME}
                                    classNames={ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES}
                                    styles={ADVANCED_ENTITY_OVERLAY_FIELD_STYLES}
                                    aria-label={label}
                                    aria-invalid={Boolean(error)}
                                    placeholder={label}
                                    hideControls
                                    value={typeof values[index] === 'number' || typeof values[index] === 'string' ? values[index] : ''}
                                    onChange={(value) => onChange({ ...condition, value: index === 0 ? [value, values[1] ?? ''] : [values[0] ?? '', value] })}
                                />
                            </Fragment>
                        ))}
                    </div>
                    {error && error !== '请填写最小值和最大值' && <div role="alert" className="mt-1 text-[12px] leading-[18px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">{error}</div>}
                </div>
            );
        }
        return (
            <GateNumberInput
                size="sm"
                h={28}
                hideControls
                className={FILTER_CONTROL_CLASS_NAME}
                classNames={ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES}
                styles={ADVANCED_ENTITY_OVERLAY_FIELD_STYLES}
                value={typeof condition.value === 'number' || typeof condition.value === 'string' ? condition.value : ''}
                aria-label={`${field.label}目标值`}
                placeholder="请输入目标值"
                onChange={(value) => onChange({ ...condition, value })}
            />
        );
    }
    return (
        <GateInput
            size="sm"
            className={FILTER_CONTROL_CLASS_NAME}
            classNames={ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES}
            styles={ADVANCED_ENTITY_OVERLAY_FIELD_STYLES}
            value={typeof condition.value === 'string' ? condition.value : ''}
            aria-label={`${field.label}目标值`}
                placeholder="请输入目标值"
            onChange={(event) => onChange({ ...condition, value: event.currentTarget.value })}
        />
    );
}

function RemoteFilterOptionSelect({
    field,
    condition,
    onChange,
    loadFieldOptions,
}: {
    field: EntityFieldDef;
    condition: FilterCondition;
    onChange: (value: FilterCondition) => void;
    loadFieldOptions: FieldOptionsLoader;
}) {
    const [options, setOptions] = useState<SelectOption[]>([]);
    const selectedOptions = useMemo(
        () => mergeFilterConditionOptions([], condition),
        [condition.dicts, condition.value],
    );
    const displayOptions = useMemo(
        () => sortBusinessFilterOptions(mergeFilterConditionOptions(options, condition), field),
        [condition.dicts, condition.value, options, field],
    );
    const loadOptions = useCallback(async (page: number, keyword: string) => {
        const result = await loadFieldOptions(field.key, keyword.trim(), page);
        return Array.isArray(result) ? { options: result, hasMore: false } : result;
    }, [field.key, loadFieldOptions]);
    const rememberOptions = useCallback((data: GateSelectProps['data']) => {
        if (!data) return;
        const nextOptions: SelectOption[] = data.flatMap((option) => {
            if (typeof option === 'string') return [{ value: option, label: option }];
            if ('items' in option) {
                return option.items.map((item) => typeof item === 'string'
                    ? { value: item, label: item }
                    : { ...item, label: item.label ?? item.value });
            }
            return [{ ...option, label: option.label ?? option.value }];
        });
        setOptions((current) => normalizeSelectOptions([...current, ...nextOptions]));
    }, []);
    const commonProps = {
        ...FILTER_VALUE_DROPDOWN_PROPS,
        size: 'sm' as const,
        className: FILTER_CONTROL_CLASS_NAME,
        placeholder: '请选择目标值',
        searchPlaceholder: '搜索目标值',
        withSearchBox: true,
        infiniteScroll: true,
        searchDebounce: 300,
        cacheKey: field.key,
        initFetchData: selectedOptions,
        loadOptions,
        onDataLoaded: rememberOptions,
        nothingFound: <EmptyState />,
    };

    return condition.op === 'in' || condition.op === 'notIn' ? (
        <GateAsyncSearchMultiSelect
            {...commonProps}
            value={normalizeSelectedValues(condition.value)}
            onChange={(value: string[]) => onChange(updateFilterConditionValue(condition, value, displayOptions))}
        />
    ) : (
        <GateAsyncSearchSelect
            {...commonProps}
            value={typeof condition.value === 'string' ? condition.value : null}
            onChange={(value: string | null) => onChange(updateFilterConditionValue(condition, value ?? undefined, displayOptions))}
        />
    );
}

function FilterOptionSelect({
    field,
    condition,
    onChange,
    loadFieldOptions,
}: {
    field: EntityFieldDef;
    condition: FilterCondition;
    onChange: (value: FilterCondition) => void;
    loadFieldOptions?: FieldOptionsLoader;
}) {
    const dropdown = useFilterDropdown();
    const [keyword, setKeyword] = useState('');
    const [options, setOptions] = useState<SelectOption[]>(() => normalizeSelectOptions(field.options));
    const [loading, setLoading] = useState(field.options === undefined && Boolean(loadFieldOptions));
    const multiple = isSelectionListOperator(condition.op);
    const displayOptions = useMemo(
        () => sortBusinessFilterOptions(mergeFilterConditionOptions(options, condition), field),
        [condition.dicts, condition.value, options, field],
    );

    useEffect(() => {
        if (field.options !== undefined && !field.optionsSearchable) {
            setOptions(normalizeSelectOptions(field.options));
            setLoading(false);
            return undefined;
        }

        if (!loadFieldOptions) {
            setOptions([]);
            setLoading(false);
            return undefined;
        }
        const normalizedKeyword = field.optionsSearchable ? keyword.trim() : undefined;
        let active = true;
        const loadOptions = () => {
            setLoading(true);
            void loadFieldOptions(field.key, normalizedKeyword).then((nextOptions) => {
                if (active) setOptions(normalizeSelectOptions(nextOptions));
            }).catch(() => {
                if (active) setOptions([]);
            }).finally(() => {
                if (active) setLoading(false);
            });
        };
        const timer = field.optionsSearchable && normalizedKeyword
            ? window.setTimeout(loadOptions, 300)
            : undefined;
        if (timer === undefined) loadOptions();

        return () => {
            active = false;
            if (timer !== undefined) window.clearTimeout(timer);
        };
    }, [field.key, field.options, field.optionsSearchable, keyword, loadFieldOptions]);

    const multiValueTarget = useMemo(
        () => createFilterMultiValueTarget(displayOptions, '请选择目标值', field, (itemValue) => onChange(
            updateFilterConditionValue(condition, normalizeSelectedValues(condition.value).filter((value) => value !== itemValue), displayOptions),
        )),
        [displayOptions, field, condition, onChange],
    );

    if (loading && !field.optionsSearchable && displayOptions.length === 0) {
        return (
            <GateSelect
                size="sm"
                className={FILTER_CONTROL_CLASS_NAME}
                classNames={ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES}
                styles={ADVANCED_ENTITY_OVERLAY_FIELD_STYLES}
                data={[]}
                loading
                disabled
                placeholder="正在加载选项"
                nothingFound={<GateLoading size={16} />}
            />
        );
    }

    if (hasHierarchicalSelectOptions(displayOptions)) {
        if (multiple) {
            return (
                <BusinessLineMultiCascader
                    onOpenChange={dropdown.onOpenChange}
                    value={Array.isArray(condition.value)
                        ? condition.value.filter((item): item is string => typeof item === 'string')
                        : []}
                    options={displayOptions}
                    placeholder="请选择目标值"
                    loading={loading}
                    searchable
                    searchPlaceholder="搜索目标值"
                    dropdownClassName="filter-select-menu filter-cascader-menu"
                    searchInputHeight={28}
                    className={FILTER_CONTROL_CLASS_NAME}
                    size="sm"
                    renderOption={({ option }) => typeof option === 'string' ? option
                        : renderCascaderFilterLabel(option, field)}
                    targetComponent={createCascaderMultiValueTarget(displayOptions, '请选择目标值', field)}
                    popoverMaxWidth={FILTER_DROPDOWN_MAX_WIDTH}
                    selectParentAsValue
                    zIndex={1500}
                    onChange={(value) => onChange(updateFilterConditionValue(
                        condition,
                        value ?? [],
                        displayOptions,
                    ))}
                />
            );
        }
        return (
            <CascaderSelect
                onOpenChange={dropdown.onOpenChange}
                className="min-w-0 w-full"
                options={displayOptions}
                value={toCascaderValue(displayOptions, condition.value, false) as string[] | undefined}
                changeOnSelect
                placeholder="请选择目标值"
                searchable
                searchPlaceholder="搜索目标值"
                panelClassName="filter-select-menu filter-cascader-menu"
                searchInputHeight={28}
                optionHeight={32}
                maxWidth={FILTER_DROPDOWN_MAX_WIDTH}
                zIndex={1500}
                renderOption={(option) => (
                    <OverflowTooltipText>{renderCascaderFilterLabel(option, field)}</OverflowTooltipText>
                )}
                renderValue={(selectedOptions) => (
                    <span className="block min-w-0 truncate text-[12px] font-normal leading-[1.3]">
                        {selectedOptions.map((option) => renderCascaderFilterLabel(option, field)).reduce<ReactNode[]>((nodes, label, index) => {
                            if (index > 0) nodes.push(<span key={`separator-${index}`}>{' / '}</span>);
                            nodes.push(<span key={`label-${index}`}>{label}</span>);
                            return nodes;
                        }, [])}
                    </span>
                )}
                selectProps={{
                    size: 'sm',
                    className: `${FILTER_CONTROL_CLASS_NAME} filter-rendered-value`,
                    classNames: ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES,
                    styles: ADVANCED_ENTITY_OVERLAY_FIELD_STYLES,
                    clearable: true,
                }}
                onChange={(value) => {
                    const selectedValue = fromCascaderValue(value, false);
                    if (typeof selectedValue === 'string') {
                        const findOption = (options: SelectOption[]): SelectOption | undefined => {
                            for (const option of options) {
                                if (option.value === selectedValue) return option;
                                const nested = findOption(option.children ?? []);
                                if (nested) return nested;
                            }
                            return undefined;
                        };
                        const children = findOption(displayOptions)?.children ?? [];
                        const allInactive = children.length > 0 && children.every((child) => child.inactive === true);
                        if (allInactive) {
                            const childValues = children.flatMap((child) => child.children?.length
                                ? child.children.flatMap((nested) => nested.children?.length
                                    ? nested.children.map((leaf) => leaf.value)
                                    : [nested.value])
                                : [child.value]);
                            onChange({
                                ...updateFilterConditionValue(condition, [selectedValue, ...childValues], displayOptions),
                                op: 'in',
                            });
                            return;
                        }
                    }
                    onChange(updateFilterConditionValue(condition, selectedValue, displayOptions));
                }}
            />
        );
    }

    if (multiple) {
        return (
            <GateSearchMultiSelect
                size="sm"
                className={FILTER_CONTROL_CLASS_NAME}
                {...FILTER_VALUE_DROPDOWN_PROPS}
                {...dropdown.gateProps}
                value={Array.isArray(condition.value) ? condition.value.filter((item): item is string => typeof item === 'string') : []}
                data={displayOptions}
                placeholder="请选择目标值"
                loading={loading}
                targetComponent={multiValueTarget}
                renderOption={valueOptionRenderer(field, displayOptions)}
                withSearchBox
                searchPlaceholder="搜索目标值"
                disableInternalSearch={Boolean(field.optionsSearchable)}
                searchBoxLoading={loading}
                onSearchChange={field.optionsSearchable ? setKeyword : undefined}
                onDropdownClose={() => { dropdown.onDropdownClose(); setKeyword(''); }}
                nothingFound={loading ? <GateLoading size={16} /> : '暂无数据'}
                onChange={(nextValue: string[]) => onChange(
                    updateFilterConditionValue(condition, nextValue, displayOptions),
                )}
            />
        );
    }

    return (
        <GateSearchSelect
            size="sm"
            className={`${FILTER_CONTROL_CLASS_NAME} filter-rendered-value`}
            {...FILTER_VALUE_DROPDOWN_PROPS}
            {...dropdown.gateProps}
            value={typeof condition.value === 'string' ? condition.value : null}
            data={displayOptions}
            renderOption={valueOptionRenderer(field, displayOptions)}
            renderValue={(option) => option ? renderValueLabel({ value: option.value, label: option.label || option.value }, field) : null}
            placeholder="请选择目标值"
            loading={loading}
            withSearchBox
            searchPlaceholder="搜索目标值"
            disableInternalSearch={Boolean(field.optionsSearchable)}
            searchBoxLoading={loading}
            onSearchChange={field.optionsSearchable ? setKeyword : undefined}
            onDropdownClose={() => {
                dropdown.onDropdownClose();
                if (field.optionsSearchable) setKeyword('');
            }}
            nothingFound={loading ? <GateLoading size={16} /> : '暂无数据'}
            onChange={(nextValue: string | null) => onChange(
                updateFilterConditionValue(condition, nextValue ?? undefined, displayOptions),
            )}
        />
    );
}

function RemoteUserSelect({
    field,
    condition,
    onChange,
    searchUserOptions,
    resolveUserOptions,
    loadFieldOptions,
}: {
    field: EntityFieldDef;
    condition: FilterCondition;
    onChange: (value: FilterCondition) => void;
    searchUserOptions?: (keyword: string) => Promise<SelectOption[]>;
    resolveUserOptions?: (userIds: string[]) => Promise<SelectOption[]>;
    loadFieldOptions?: FieldOptionsLoader;
}) {
    const dropdown = useFilterDropdown();
    const [keyword, setKeyword] = useState('');
    const [loadedOptions, setLoadedOptions] = useState<SelectOption[]>(() => normalizeSelectOptions(field.options));
    const [remoteOptions, setRemoteOptions] = useState<SelectOption[]>([]);
    const [resolvedOptions, setResolvedOptions] = useState<SelectOption[]>([]);
    const [loadingOptions, setLoadingOptions] = useState(field.options === undefined && Boolean(loadFieldOptions));
    const [searching, setSearching] = useState(false);
    const userOptionCache = useRef(new Map<string, SelectOption>());
    const multiple = isSelectionListOperator(condition.op);
    const selectedValues = useMemo(() => normalizeSelectedValues(condition.value), [condition.value]);
    const baseOptions = field.options ?? loadedOptions;
    const unresolvedValueKey = useMemo(() => {
        if (loadingOptions) return '';
        const knownValues = new Set(baseOptions.map((option) => option.value));
        return selectedValues.filter((value) => !knownValues.has(value)).join('\u0000');
    }, [baseOptions, loadingOptions, selectedValues]);

    useEffect(() => {
        if (field.options !== undefined) {
            setLoadedOptions(normalizeSelectOptions(field.options));
            setLoadingOptions(false);
            return undefined;
        }
        if (!loadFieldOptions) {
            setLoadedOptions([]);
            setLoadingOptions(false);
            return undefined;
        }

        let active = true;
        setLoadingOptions(true);
        void loadFieldOptions(field.key).then((options) => {
            if (active) setLoadedOptions(normalizeSelectOptions(options));
        }).catch(() => {
            if (active) setLoadedOptions([]);
        }).finally(() => {
            if (active) setLoadingOptions(false);
        });
        return () => {
            active = false;
        };
    }, [field.key, field.options, loadFieldOptions]);

    useEffect(() => {
        const normalizedKeyword = keyword.trim();
        if (!searchUserOptions || !normalizedKeyword) {
            setRemoteOptions([]);
            setSearching(false);
            return undefined;
        }

        let active = true;
        setRemoteOptions([]);
        setSearching(true);
        const timer = window.setTimeout(async () => {
            try {
                const options = await searchUserOptions(normalizedKeyword);
                if (active) setRemoteOptions(normalizeSelectOptions(options));
            } catch {
                if (active) setRemoteOptions([]);
            } finally {
                if (active) setSearching(false);
            }
        }, 300);

        return () => {
            active = false;
            window.clearTimeout(timer);
        };
    }, [keyword, searchUserOptions]);

    useEffect(() => {
        if (!resolveUserOptions || !unresolvedValueKey) {
            setResolvedOptions([]);
            return undefined;
        }

        let active = true;
        void resolveUserOptions(unresolvedValueKey.split('\u0000')).then((options) => {
            if (active) setResolvedOptions(normalizeSelectOptions(options));
        }).catch(() => {
            if (active) setResolvedOptions([]);
        });

        return () => {
            active = false;
        };
    }, [resolveUserOptions, unresolvedValueKey]);

    const options = useMemo(() => {
        const availableOptions = searchUserOptions && keyword.trim()
            ? remoteOptions
            : baseOptions;
        const optionByValue = new Map<string, SelectOption>();
        [...normalizeSelectedValues(condition.value).map((id) => userOptionCache.current.get(id)), ...availableOptions, ...resolvedOptions].forEach((option) => {
            if (!option || typeof option.value !== 'string') return;
            const avatarUrl = option.avatarUrl || userOptionCache.current.get(option.value)?.avatarUrl;
            const user = avatarUrl ? { ...option, avatarUrl } : option;
            optionByValue.set(option.value, user);
            userOptionCache.current.set(option.value, user);
        });
        optionByValue.delete('$current_user');
        return mergeFilterConditionOptions([...optionByValue.values()], condition);
    }, [baseOptions, condition.dicts, condition.value, keyword, remoteOptions, resolvedOptions, searchUserOptions]);
    const multiValueTarget = useMemo(
        () => createFilterMultiValueTarget(options, '请选择人员', field, (itemValue) => onChange(
            updateFilterConditionValue(condition, selectedValues.filter((value) => value !== itemValue), options),
        )),
        [options, field, condition, onChange, selectedValues],
    );
    const loading = loadingOptions || searching;
    const nothingFound = <div className="flex min-h-[80px] items-center justify-center px-4 py-4"><EmptyState variant="compact" label={loading ? '加载中' : '暂无匹配人员'} /></div>;
    if (multiple) {
        return (
            <GateSearchMultiSelect
                size="sm"
                className={FILTER_CONTROL_CLASS_NAME}
                {...FILTER_VALUE_DROPDOWN_PROPS}
                {...dropdown.gateProps}
                value={selectedValues}
                data={options}
                renderOption={valueOptionRenderer(field, options)}
                placeholder="请选择人员"
                targetComponent={multiValueTarget}
                withSearchBox
                searchPlaceholder="搜索人员"
                disableInternalSearch={Boolean(searchUserOptions)}
                searchBoxLoading={loading}
                nothingFound={nothingFound}
                onSearchChange={setKeyword}
                onDropdownClose={() => { dropdown.onDropdownClose(); setKeyword(''); }}
                onChange={(nextValue: string[]) => onChange(
                    updateFilterConditionValue(condition, nextValue, options),
                )}
            />
        );
    }

    return (
        <GateSearchSelect
            size="sm"
            className={`${FILTER_CONTROL_CLASS_NAME} filter-rendered-value${selectedValues.length ? ' filter-person-selected' : ''}`}
            {...FILTER_VALUE_DROPDOWN_PROPS}
            {...dropdown.gateProps}
            value={selectedValues[0] ?? null}
            data={options}
            renderOption={valueOptionRenderer(field, options)}
            renderValue={(option) => option ? renderValueLabel(options.find(item => item.value === option.value) ?? { value: option.value, label: option.label || option.value }, field) : null}
            placeholder="请选择人员"
            withSearchBox
            searchPlaceholder="搜索人员"
            disableInternalSearch={Boolean(searchUserOptions)}
            searchBoxLoading={loading}
            nothingFound={nothingFound}
            onSearchChange={setKeyword}
            onDropdownClose={() => { dropdown.onDropdownClose(); setKeyword(''); }}
            onChange={(nextValue: string | null) => onChange(
                updateFilterConditionValue(condition, nextValue ?? undefined, options),
            )}
        />
    );
}

function FilterTemporalValue({ field, condition, onChange, onDatePickerOpenChange }: {
    field: EntityFieldDef; condition: FilterCondition; onChange: (value: FilterCondition) => void; onDatePickerOpenChange?: (open: boolean) => void;
}) {
    const dropdown = useFilterDropdown();
        const relative = isRelativeTemporalValue(condition.value) ? condition.value : undefined;
        const rolling = relative && ['past_days', 'next_days'].includes(relative.relative);
        return (
            <div className="flex min-w-0 flex-wrap items-start gap-1.5" aria-label="日期筛选值">
                <GateSelect
                    size="sm"
                    className={`${FILTER_CONTROL_CLASS_NAME} min-w-[104px] flex-1`}
                    {...FILTER_VALUE_DROPDOWN_PROPS}
                    {...dropdown.gateProps}
                    aria-label="日期快捷选择"
                    value={relative?.relative ?? 'custom'}
                    data={TEMPORAL_PRESET_OPTIONS}
                    allowDeselect={false}
                    onChange={(preset: string | null) => { if (preset) onChange(changeTemporalPreset(condition, preset)); }}
                />
                {rolling ? (
                    <GateNumberInput
                        size="sm"
                        h={28}
                        className={`${FILTER_CONTROL_CLASS_NAME} min-w-[100px] flex-1`}
                        aria-label="天数"
                        min={1}
                        max={36500}
                        allowDecimal={false}
                        value={relative.days ?? ''}
                        suffix=" 天"
                        onChange={(days) => onChange({ ...condition, value: { ...relative, days: days === '' ? undefined : Number(days) } })}
                    />
                ) : relative ? null : condition.op === 'between' ? (
                    <div className="min-w-[180px] flex-[2]">
                        <FilterDateRangeValue
                            withTime={field.dateType === 'timestamptz'}
                            condition={condition}
                            onChange={onChange}
                            onOpenChange={onDatePickerOpenChange}
                        />
                    </div>
                ) : (
                    <div className={`${styles.dateControl} min-w-[140px] flex-1`}>
                        <FilterDateValue withTime={field.dateType === 'timestamptz'} condition={condition} onChange={onChange} onOpenChange={onDatePickerOpenChange} />
                    </div>
                )}
            </div>
        );
}

function FilterDateValue({ condition, onChange, onOpenChange, withTime = false }: {
    withTime?: boolean;
    condition: FilterCondition;
    onChange: (value: FilterCondition) => void;
    onOpenChange?: (open: boolean) => void;
}) {
    const picker = useRef<ElementRef<typeof ManagementDatePicker>>(null);
    const dropdown = useFilterDropdown(() => picker.current?.closeDropdown());
    return <ManagementDatePicker ref={picker} size="sm" h="28px" fz="13px" fw={400}
        footerSection={<span data-filter-calendar hidden />}
        value={toDate(condition.value, withTime)} withinPortal zIndex={FILTER_DATE_PICKER_Z_INDEX}
        onDropdownOpen={() => { dropdown.onDropdownOpen(); onOpenChange?.(true); }}
        onDropdownClose={() => { dropdown.onDropdownClose(); onOpenChange?.(false); }}
        onChange={(date) => onChange({ ...condition, value: date ? formatPickedTemporalCondition(date) : undefined })} />;
}

function FilterDateRangeValue({
    withTime = false,
    condition,
    onChange,
    onOpenChange,
}: {
    withTime?: boolean;
    condition: FilterCondition;
    onChange: (value: FilterCondition) => void;
    onOpenChange?: (open: boolean) => void;
}) {
    const picker = useRef<ElementRef<typeof ManagementDateRangePicker>>(null);
    const dropdown = useFilterDropdown(() => picker.current?.closeDropdown());
    const value = Array.isArray(condition.value) ? condition.value : [];
    const startValue = value.length === 2 ? value[0] : undefined;
    const endValue = value.length === 2 ? value[1] : undefined;
    const [draftValue, setDraftValue] = useState<[Date | null, Date | null]>(() => [
        toDate(startValue, withTime),
        toDate(endValue, withTime),
    ]);

    useEffect(() => {
        setDraftValue([toDate(startValue, withTime), toDate(endValue, withTime)]);
    }, [startValue, endValue, withTime]);

    return (
        <ManagementDateRangePicker
            ref={picker}
            footerSection={<span data-filter-calendar hidden />}
            size="sm"
            h="28px"
            fz="13px" fw={400}
            value={draftValue}
            withinPortal
            zIndex={FILTER_DATE_PICKER_Z_INDEX}
            onDropdownOpen={() => { dropdown.onDropdownOpen(); onOpenChange?.(true); }}
            onDropdownClose={() => { dropdown.onDropdownClose(); onOpenChange?.(false); }}
            onChange={(dates) => {
                const nextDates = dates ?? [null, null];
                setDraftValue(nextDates);

                    onChange({
                        ...condition,
                        value: nextDates.some(Boolean) ? nextDates.map((date, index) => date ? formatPickedFilterDate(date, withTime, index === 1 ? 'end' : 'start') : undefined) : undefined,
                    });
            }}
        />
    );
}

function normalizeSelectedValues(value: unknown): string[] {
    if (Array.isArray(value)) return value.filter((item): item is string => typeof item === 'string');
    return typeof value === 'string' ? [value] : [];
}

function toDate(value: unknown, withTime: boolean = false): Date | null {
    return parsePickedFilterDate(value, withTime);
}

function createFilterGroup(
    logic: FilterGroup['logic'],
    fields: EntityFieldDef[],
    withInitialCondition = true,
): FilterGroup {
    return {
        type: 'group',
        logic,
        children: withInitialCondition ? [createFilterCondition(fields)] : [],
    };
}

function createFilterCondition(fields: EntityFieldDef[]): FilterCondition {
    const field = fields.find(item => !item.groupOnly && !isReplacedPersonnelShortcut(item.key, fields));
    return { type: 'condition', field: field?.key ?? '', op: field?.operators[0] ?? 'eq', value: getDefaultConditionValue(field) };
}

function getDefaultConditionValue(field: EntityFieldDef | undefined) {
    if (field?.related) return createFilterGroup('and', field.related.fields);
    return field?.type === 'mine' ? true : undefined;
}
