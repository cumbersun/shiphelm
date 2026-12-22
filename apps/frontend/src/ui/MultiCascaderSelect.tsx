import { InlineLoading } from './InlineLoading';
import { useDropdownEscape } from '@/hooks/useDropdownEscape';
import { IconChevronRight } from '@/ui/icons';
import { Checkbox, Input, type SelectProps } from '@gate/gate-ui';
import { Popover, type FloatingPosition } from '@gate/popover';
import { Search } from 'lucide-react';
import {
    Fragment,
    useEffect,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
    type CSSProperties,
    type MouseEvent,
    type PointerEvent as ReactPointerEvent,
    type ReactNode,
} from 'react';
import type { CascaderOption, CascaderOptionRenderContext } from './CascaderSelect';
import { SelectChevronIcon } from './SelectChevronIcon';
import { SelectClearButton } from './SelectClearButton';
import { useCascaderSearch } from './useCascaderSearch';
import { EmptyState } from './EmptyState';
import { CascaderFlatList, CascaderOptionLabel, CascaderSearchLabel, collectCascaderEntries, searchCascaderEntries } from './CascaderOptionViews';
import { handleCascaderNavigation } from './cascaderNavigation';

function DefaultMultiCascaderTarget({
    placeholder,
    selectedOptions,
    value,
    disabled,
    opened,
    allowClear,
    onClick,
    onRemove,
    onClear,
}: {
    placeholder: string;
    selectedOptions: CascaderOption[];
    value: string[];
    disabled: boolean;
    opened: boolean;
    allowClear: boolean;
    onClick: () => void;
    onRemove: (value: string) => void;
    onClear: () => void;
}) {
    const selectedItems = selectedOptions.length > 0 ? selectedOptions : value.map((itemValue) => ({ value: itemValue, label: itemValue }));
    return (
        <div
            role="button"
            tabIndex={disabled ? -1 : 0}
            aria-expanded={opened}
            aria-label={selectedItems.length > 0 ? selectedItems.map((item) => String(item.label)).join(', ') : placeholder}
            aria-disabled={disabled || undefined}
            className={`box-border flex min-h-[28px] w-full min-w-0 items-center gap-1 rounded-[6px] border border-solid border-[var(--gui-input-border-c,var(--color-line-divider-subtle,var(--app-border)))] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-2 py-1 text-left text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))] hover:border-[var(--gui-input-hover-border-c,var(--gui-input-border-c,var(--color-line-divider-subtle,var(--app-border))))] ${disabled ? 'cursor-not-allowed opacity-50' : ''}`}
            onClick={(event) => { if (!disabled) { event.stopPropagation(); onClick(); } }}
            onKeyDown={(event) => { if (!disabled && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); event.stopPropagation(); onClick(); } }}
        >
            <span className="flex min-w-0 flex-1 flex-wrap gap-1">
                {selectedItems.length > 0 ? selectedItems.map((item) => (
                    <span key={item.value} className="inline-flex max-w-full items-center gap-0.5 rounded-[4px] bg-[var(--color-bg-primary,var(--app-surface))] px-1.5 py-0.5 font-normal">
                        <span className="break-all">{item.label}</span>
                        {allowClear ? <span role="button" tabIndex={0} aria-label={`清除${item.label}`} className="cursor-pointer text-[var(--color-icon-icon-secondary,var(--app-text-muted))] hover:text-[var(--color-text-text-primary,var(--app-text))]" onClick={(event) => { event.preventDefault(); event.stopPropagation(); onRemove(item.value); }} onKeyDown={(event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); event.stopPropagation(); onRemove(item.value); } }}>×</span> : null}
                    </span>
                )) : <span className="py-0.5 font-normal text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{placeholder}</span>}
            </span>
            {allowClear ? <SelectClearButton visible={selectedItems.length > 0} onClear={onClear} /> : null}
            <SelectChevronIcon opened={opened} />
        </div>
    );
}
export interface MultiCascaderSelectProps {
    options: CascaderOption[];
    footerSection?: ReactNode;
    showSelected?: boolean;
    value?: string[];
    defaultValue?: string[];
    onChange?: (value: string[], selectedOptions: CascaderOption[]) => void;
    selectParentChildren?: boolean;
    selectionCheckboxes?: boolean;
    selectParentAsValue?: boolean;
    placeholder?: string;
    disabled?: boolean;
    loading?: boolean;
    allowClear?: boolean;
    opened?: boolean;
    defaultOpened?: boolean;
    onOpenChange?: (opened: boolean) => void;
    /** New-form menus may consume Escape before their drawer; detail editors keep their own cancel/commit semantics. */
    captureEscape?: boolean;
    position?: FloatingPosition;
    columnWidth?: number;
    maxWidth?: number | string;
    matchTriggerWidth?: boolean;
    maxHeight?: number;
    zIndex?: number;
    withinPortal?: boolean;
    searchable?: boolean;
    searchPlaceholder?: string;
    flatSearch?: boolean;
    /** Preserve path search, auto-expand unique branches and restore navigation after clearing. */
    autoExpandSearch?: boolean;
    recentValues?: string[];
    searchInputHeight?: number;
    searchDivider?: boolean;
    optionHeight?: number;
    maxValues?: number;
    size?: SelectProps['size'];
    className?: string;
    dropdownClassName?: string;
    optionClassName?: string;
    selectProps?: Omit<SelectProps, 'data' | 'value' | 'defaultValue' | 'onChange' | 'dropdownOpened' | 'defaultDropdownOpened' | 'onDropdownOpen' | 'onDropdownClose' | 'disabled' | 'placeholder' | 'renderValue'>;
    targetComponent?: (props: {
        onClick: (event?: MouseEvent<HTMLElement>) => void;
        onRemove: (value: string) => void;
        dropdownOpened?: boolean;
        disabled?: boolean;
        value: string[];
        selectedOptions: CascaderOption[];
    }) => ReactNode;
    onBlur?: () => void;
    onDropdownClose?: () => void;
    renderOption?: (option: CascaderOption, context: CascaderOptionRenderContext) => ReactNode;
    renderValue?: (selectedOptions: CascaderOption[], value: string[]) => ReactNode;
    'data-testid'?: string;
}

interface MultiCascaderColumn {
    level: number;
    options: CascaderOption[];
    parentPath: CascaderOption[];
}

function findOption(options: readonly CascaderOption[], value: string): CascaderOption | undefined {
    for (const option of options) {
        if (option.value === value) return option;
        const child = findOption(option.children ?? [], value);
        if (child) return child;
    }
    return undefined;
}
function findOptionPath(
    options: readonly CascaderOption[],
    value: string,
    parentPath: CascaderOption[] = [],
): CascaderOption[] | undefined {
    for (const option of options) {
        const nextPath = [...parentPath, option];
        if (option.value === value) return nextPath;
        const childPath = findOptionPath(option.children ?? [], value, nextPath);
        if (childPath) return childPath;
    }
    return undefined;
}

function optionPathValue(path: readonly CascaderOption[]): string[] {
    return path.map((option) => option.value);
}

/** Figma 439:47597 CEX_circlefilled_success（叶子选中勾） */
function CascaderCheckIcon() {
    return (
        <svg viewBox="0 0 13.3333 13.3333" fill="none" xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" aria-hidden focusable="false">
            <path fillRule="evenodd" clipRule="evenodd" d="M6.66667 0C10.3486 0 13.3333 2.98477 13.3333 6.66667C13.3333 10.3486 10.3486 13.3333 6.66667 13.3333C2.98477 13.3333 0 10.3486 0 6.66667C0 2.98477 2.98477 0 6.66667 0ZM9.74935 4.11263C9.61125 3.99129 9.40091 4.00467 9.2793 4.14258L5.96549 7.90495L4.15104 6.11393C4.01999 5.98459 3.809 5.98611 3.67969 6.11719L3.21159 6.5918C3.08237 6.72283 3.08386 6.93387 3.21484 7.06315L5.73242 9.54818C5.89599 9.70962 6.16189 9.70044 6.3138 9.528L10.2799 5.02409C10.4015 4.88597 10.388 4.6757 10.25 4.55404L9.74935 4.11263Z" fill="currentColor" />
        </svg>
    );
}

export function MultiCascaderSelect({
    options,
    value,
    defaultValue,
    onChange,
    selectParentChildren = false,
    selectionCheckboxes = false,
    selectParentAsValue = false,
    placeholder = '请选择',
    disabled = false,
    loading = false,
    allowClear = true,
    opened,
    defaultOpened,
    onOpenChange,
    position = 'bottom-start',
    columnWidth = 128,
    maxWidth,
    matchTriggerWidth = true,
    maxHeight = 216,
    zIndex = 1200,
    withinPortal = true,
    searchable = false,
    captureEscape = false,
    searchPlaceholder = '搜索选项',
    flatSearch = false,
    autoExpandSearch = false,
    recentValues = [],
    searchInputHeight,
    searchDivider = true,
    optionHeight = 40,
    maxValues,
    size: _size = 'md',
    className,
    targetComponent,
    dropdownClassName,
    optionClassName,
    selectProps: _selectProps,
    footerSection,
    showSelected = false,
    onBlur,
    onDropdownClose,
    renderOption,
    renderValue: _renderValue,
    'data-testid': dataTestId,
}: MultiCascaderSelectProps) {
    const firstColumnWidth = 182;
    const [internalValue, setInternalValue] = useState<string[]>(() => defaultValue ?? []);
    const [internalOpened, setInternalOpened] = useState(defaultOpened ?? false);
    const currentValue = value ?? internalValue;
    const currentOpened = opened ?? internalOpened;
    const [activePath, setActivePath] = useState<CascaderOption[]>([]);
    const { searchKeyword, setSearchKeyword, changeSearchKeyword, displayedOptions, navigationPath } = useCascaderSearch(options, activePath, setActivePath, autoExpandSearch && !flatSearch, currentOpened);

    const [selectedOnly, setSelectedOnly] = useState(false);
    const [targetWidth, setTargetWidth] = useState<number>();
    const triggerRef = useRef<HTMLDivElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);

    const setOpen = (next: boolean) => {
        if (opened === undefined) setInternalOpened(next);
        onOpenChange?.(next);
        if (next) {
            const firstSelectedValue = currentValue[0];
            const selectedPath = firstSelectedValue ? findOptionPath(options, firstSelectedValue) : undefined;
            setActivePath(selectedPath?.slice(0, -1) ?? []);
            return;
        }
        setSearchKeyword('');
        setSelectedOnly(false);
        setActivePath([]);
        onBlur?.();
        onDropdownClose?.();
    };
    useEffect(() => {
        if (!currentOpened || searchKeyword || activePath.length > 0) return;
        const firstSelectedValue = currentValue[0];
        const selectedPath = firstSelectedValue ? findOptionPath(options, firstSelectedValue) : undefined;
        if (selectedPath) setActivePath(selectedPath.slice(0, -1));
    }, [activePath.length, currentOpened, currentValue, options, searchKeyword]);
    const emit = (next: string[]) => {
        if (disabled) return;
        if (value === undefined) setInternalValue(next);
        onChange?.(next, next.map((item) => findOption(options, item)).filter(Boolean) as CascaderOption[]);
    };
    const collectSelectableValues = (option: CascaderOption): string[] => (
        option.children?.length
            ? option.children.flatMap(collectSelectableValues)
            : option.disabled || option.nonSelectable ? [] : [option.value]
    );

    const selectedOptions = useMemo(
        () => currentValue.map((item) => findOption(options, item) ?? { value: item, label: item }),
        [currentValue, options],
    );
    const columns = useMemo<MultiCascaderColumn[]>(() => {
        const result: MultiCascaderColumn[] = [{ level: 0, options: displayedOptions, parentPath: [] }];
        navigationPath.forEach((option, index) => {
            if (option.children?.length) {
                result.push({ level: index + 1, options: option.children, parentPath: navigationPath.slice(0, index + 1) });
            }
        });
        return result;
    }, [navigationPath, displayedOptions]);
    // 面板被 maxWidth 限宽时，新展开的下级列可能在可视区外，滚到最右侧让它可见。
    const columnsRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const element = columnsRef.current;
        if (element && element.scrollWidth > element.clientWidth) element.scrollLeft = element.scrollWidth;
    }, [columns.length]);

    useDropdownEscape(currentOpened && captureEscape, () => {
        setOpen(false);
        (triggerRef.current?.querySelector<HTMLElement>('button, input') ?? triggerRef.current)?.focus();
    });
    useEffect(() => {
        if (!currentOpened) return undefined;
        const handlePointerDown = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (!triggerRef.current?.contains(target) && !panelRef.current?.contains(target)) setOpen(false);
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape' && !event.isComposing) { event.preventDefault(); event.stopPropagation(); setOpen(false); }
        };
        document.addEventListener('pointerdown', handlePointerDown, true);
        if (!captureEscape) document.addEventListener('keydown', handleKeyDown);
        return () => {
            document.removeEventListener('pointerdown', handlePointerDown, true);
            document.removeEventListener('keydown', handleKeyDown);
        };
    }, [currentOpened, captureEscape]);
    useLayoutEffect(() => {
        if (!currentOpened || maxWidth === undefined || !matchTriggerWidth) return undefined;
        const updateTargetWidth = () => {
            const nextWidth = triggerRef.current?.getBoundingClientRect().width;
            if (nextWidth) setTargetWidth(typeof maxWidth === 'number' ? Math.min(nextWidth, maxWidth) : nextWidth);
        };
        updateTargetWidth();
        window.addEventListener('resize', updateTargetWidth);
        return () => window.removeEventListener('resize', updateTargetWidth);
    }, [currentOpened, matchTriggerWidth, maxWidth]);

    const handleOptionClick = (option: CascaderOption, path: CascaderOption[], fromCheckbox = false) => {
        if (option.disabled) return;
        if (!fromCheckbox) setActivePath(path);
        if (option.nonSelectable) return;
        if (option.children?.length) {
            if (selectionCheckboxes && !fromCheckbox) return;
            if (selectParentChildren) {
                const sourceOption = selectionCheckboxes ? findOption(options, option.value) ?? option : option;
                const childValues = collectSelectableValues(sourceOption);
                const next = childValues.every((item) => currentValue.includes(item))
                    ? currentValue.filter((item) => !childValues.includes(item))
                    : [...currentValue, ...childValues.filter((item) => !currentValue.includes(item))];
                if (!selectionCheckboxes || maxValues === undefined || next.length <= maxValues) emit(next);
                return;
            }
            if (!selectParentAsValue) return;
            const nextValue = currentValue.includes(option.value)
                ? currentValue.filter((item) => item !== option.value)
                : [...currentValue, option.value];
            if (maxValues !== undefined && nextValue.length > maxValues) return;
            emit(nextValue);
            return;
        }
        if (maxValues !== undefined && !currentValue.includes(option.value) && currentValue.length >= maxValues) return;
        emit(currentValue.includes(option.value)
            ? currentValue.filter((item) => item !== option.value)
            : [...currentValue, option.value]);
    };
    const flatEntries = useMemo(() => collectCascaderEntries(options, selectParentAsValue), [options, selectParentAsValue]);
    const searchEntries = flatSearch && searchKeyword.trim() ? searchCascaderEntries(flatEntries, searchKeyword) : null;
    const visibleEntries = selectedOnly ? (searchEntries ?? flatEntries).filter(entry => currentValue.includes(entry.option.value)) : searchEntries;
    const recentEntries = recentValues.map(id => flatEntries.find(entry => entry.option.value === id && !entry.option.disabled)).filter((entry): entry is NonNullable<typeof entry> => Boolean(entry)).slice(0, 3);
    const clearSelection = () => {
        emit([]);
        setOpen(false);
    };
    const clearValue = (itemValue: string) => {
        emit(currentValue.filter((valueItem) => valueItem !== itemValue));
    };
    const optionRowStyle = useMemo<CSSProperties>(() => ({ height: optionHeight, minHeight: optionHeight }), [optionHeight]);
    const clearable = allowClear;

    const popoverContent = (
        <div ref={panelRef} onKeyDown={handleCascaderNavigation} className={`overflow-hidden rounded-lg border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] shadow-[0_8px_24px_rgba(0,0,0,0.12)] ${dropdownClassName ?? ''}`} style={{ maxWidth, minWidth: targetWidth } as CSSProperties} data-cascader-panel data-testid={dataTestId ? `${dataTestId}-panel` : undefined}>
            {searchable ? (
                <div className={`p-2 ${searchDivider ? 'border-0 border-b border-solid border-[var(--color-line-divider-strong,#f2f3f4)]' : ''}`}>
                    <Input autoFocus type="search" size="sm" h={searchInputHeight} value={searchKeyword} placeholder={searchPlaceholder} aria-label={searchPlaceholder} rightSection={autoExpandSearch ? <SelectClearButton visible={Boolean(searchKeyword)} ariaLabel="清空搜索" onClear={() => changeSearchKeyword('')} /> : undefined} leftSection={<Search size={14} strokeWidth={1.8} aria-hidden="true" />} data-testid={dataTestId ? `${dataTestId}-search` : undefined} onChange={(event) => { changeSearchKeyword(event.currentTarget.value); }} />
                </div>
            ) : null}
            {!searchKeyword.trim() && !selectedOnly && recentEntries.length ? <CascaderFlatList entries={recentEntries} selected={currentValue} onSelect={entry => handleOptionClick(entry.option, entry.path, true)} maxHeight={maxHeight} recent /> : null}
            {showSelected ? <div className="flex items-center gap-1 px-2 pb-1 text-[12px]" role="group" aria-label="查看业务线选项">
                {[false, true].map(selected => <button type="button" key={String(selected)} aria-pressed={selectedOnly === selected} onClick={() => { setSelectedOnly(selected); setSearchKeyword(''); }} className={`h-7 rounded-[6px] px-2 font-normal text-[var(--color-text-text-secondary)] hover:bg-[var(--color-cmpt-component-hover)] ${selectedOnly === selected ? 'bg-[var(--color-cmpt-input)] !text-[var(--color-text-text-primary)]' : ''}`}>{selected ? `已选 ${new Set(currentValue).size}` : '全部'}</button>)}
            </div> : null}
            {visibleEntries ? <CascaderFlatList entries={visibleEntries} selected={currentValue} onSelect={entry => handleOptionClick(entry.option, entry.path, true)} maxHeight={maxHeight} emptyText={selectedOnly ? '暂无已选业务线' : '未找到匹配业务线'} /> : <div ref={columnsRef} className="flex overflow-x-auto p-1">
                {columns.map((column, columnIndex) => {
                    const colWidth = column.level === 0 ? firstColumnWidth : columnWidth;
                    const fillsPanel = columns.length === 1;
                    const resolvedColWidth = fillsPanel && targetWidth ? Math.max(colWidth, targetWidth - 8) : colWidth;
                    return (
                        <Fragment key={`${column.level}-${optionPathValue(column.parentPath).join('/')}`}>
                            {columnIndex > 0 ? <div className="w-px shrink-0 self-stretch bg-[var(--color-line-divider-strong,#f2f3f4)]" aria-hidden /> : null}
                            <div className={`box-border min-w-0 overflow-y-auto p-1 ${fillsPanel ? 'flex-1' : 'shrink-0'}`} style={{ width: fillsPanel ? undefined : resolvedColWidth, minWidth: resolvedColWidth, maxHeight } as CSSProperties} data-cascader-column="" data-testid={dataTestId ? `${dataTestId}-column-${column.level}` : undefined}>
                                {autoExpandSearch && !column.options.length ? <EmptyState variant="compact" label={searchKeyword.trim() ? "未找到匹配业务线" : "暂无可用业务线"} /> : null}
                                {column.options.map((option) => {
                                    const path = [...column.parentPath, option];
                                    const active = activePath[column.level]?.value === option.value;
                                    const selected = currentValue.includes(option.value);
                                    const expandable = Boolean(option.children?.length);
                                    const checkboxValues = selectionCheckboxes && expandable && selectParentChildren
                                        ? collectSelectableValues(findOption(options, option.value) ?? option)
                                        : [option.value];
                                    const checkedCount = checkboxValues.filter((item) => currentValue.includes(item)).length;
                                    const row = (
                                        <button data-cascader-option="" data-expandable={expandable || undefined} key={option.value} type="button" disabled={option.disabled} aria-label={typeof option.label === 'string' || typeof option.label === 'number' ? String(option.label) : undefined} aria-expanded={expandable ? active : undefined} data-active={active ? 'true' : undefined} data-selected={selected ? 'true' : undefined} data-testid={dataTestId ? `${dataTestId}-option-${path.map((item) => item.value).join('-')}` : undefined} className={`${optionClassName ?? ''} flex w-full min-w-0 flex-1 items-center gap-2 rounded-[6px] px-2 py-0 text-left text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] transition-colors focus:outline-none focus-visible:outline focus-visible:outline-1 focus-visible:-outline-offset-1 focus-visible:outline-[var(--color-text-text-secondary)] disabled:cursor-not-allowed disabled:opacity-50 ${active ? 'bg-[var(--color-cmpt-component-hover,#f5f6f7)]' : 'bg-transparent hover:bg-[var(--color-cmpt-component-hover,#f5f6f7)]'}`} style={optionRowStyle} onKeyDown={event => { if (event.key === 'ArrowRight' && expandable && !event.nativeEvent.isComposing) setActivePath(path); }} onClick={() => handleOptionClick(option, path)}>
                                            <CascaderOptionLabel text={String(option.label ?? '')}>{(!selectionCheckboxes && renderOption?.(option, { level: column.level, active, selected, expandable, nonSelectable: Boolean(option.nonSelectable) })) || <CascaderSearchLabel label={option.label} keyword={autoExpandSearch ? searchKeyword : ''} />}</CascaderOptionLabel>
                                            {!selectionCheckboxes && selected && (!expandable || selectParentAsValue) && !renderOption ? <span className="inline-flex shrink-0 items-center justify-center text-[var(--color-text-text-primary,#84888c)]" aria-hidden><CascaderCheckIcon /></span> : null}
                                            {expandable ? <span className="inline-flex shrink-0 items-center justify-center text-[var(--color-text-text-secondary,#84888c)]" aria-hidden><IconChevronRight size={14} stroke={1.5} aria-hidden="true" /></span> : null}
                                        </button>
                                    );
                                    if (!selectionCheckboxes || option.nonSelectable || (expandable && !selectParentChildren && !selectParentAsValue)) return row;
                                    return (
                                        <div key={option.value} className="flex items-center gap-1 pl-2">
                                            <Checkbox size={16} className="shrink-0"
                                                aria-label={expandable ? `${selectParentChildren ? '全选' : '选择'}${option.label}` : String(option.label)}
                                                disabled={option.disabled || checkboxValues.length === 0}
                                                checked={checkboxValues.length > 0 && checkedCount === checkboxValues.length}
                                                indeterminate={checkedCount > 0 && checkedCount < checkboxValues.length}
                                                aria-checked={checkedCount > 0 && checkedCount < checkboxValues.length ? 'mixed' : undefined}
                                                onChange={() => handleOptionClick(option, path, true)}
                                            />
                                            {row}
                                        </div>
                                    );
                                })}
                            </div>
                        </Fragment>
                    );
                })}
            </div>}
            {footerSection}
            {loading ? <div className="px-3 py-2 text-[14px] font-medium text-[var(--color-text-text-secondary,#84888c)]"><InlineLoading className="mr-2" />加载中...</div> : null}
        </div>
    );

    return (
        <Popover mode="controlled" opened={currentOpened} onOpenChange={(next) => { if (!(disabled && next)) setOpen(next); }} disabled={disabled} content={popoverContent} position={position} offset={4} zIndex={zIndex} withinPortal={withinPortal}>
            <div
                ref={triggerRef}
                className={className}
                data-testid={dataTestId ? `${dataTestId}-trigger` : undefined}
                onPointerDown={(event: ReactPointerEvent<HTMLDivElement>) => {
                    if (!disabled) event.stopPropagation();
                }}
                onClick={targetComponent ? undefined : (event: MouseEvent<HTMLDivElement>) => {
                    if (disabled) return;
                    event.stopPropagation();
                    setOpen(!currentOpened);
                }}
            >
                {targetComponent ? targetComponent({
                    onClick: (event) => {
                        event?.stopPropagation();
                        if (!disabled) setOpen(!currentOpened);
                    },
                    onRemove: clearValue,
                    dropdownOpened: currentOpened,
                    disabled,
                    value: currentValue,
                    selectedOptions,
                }) : (
                    <DefaultMultiCascaderTarget
                        placeholder={placeholder}
                        selectedOptions={selectedOptions}
                        value={currentValue}
                        disabled={disabled}
                        opened={currentOpened}
                        allowClear={clearable}
                        onClick={() => setOpen(!currentOpened)}
                        onRemove={clearValue}
                        onClear={clearSelection}
                    />
                )}
            </div>
        </Popover>
    );
}

MultiCascaderSelect.displayName = 'MultiCascaderSelect';
