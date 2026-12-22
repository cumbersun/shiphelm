import { InlineLoading } from './InlineLoading';
import { IconChevronRight } from '@/ui/icons';
import { Input, Select, type SelectProps } from '@gate/gate-ui';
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
import { SelectChevronIcon } from './SelectChevronIcon';
import { SelectClearButton } from './SelectClearButton';
import { useCascaderSearch } from './useCascaderSearch';
import { EmptyState } from './EmptyState';
import { CascaderFlatList, CascaderOptionLabel, CascaderSearchLabel, collectCascaderEntries, searchCascaderEntries } from './CascaderOptionViews';
import { handleCascaderNavigation } from './cascaderNavigation';

const PATH_SEPARATOR = '\u001f';

export interface CascaderOption {
    value: string;
    label: ReactNode;
    disabled?: boolean;
    nonSelectable?: boolean;
    children?: CascaderOption[];
    /** Set true to commit immediately even when loadChildren is provided. */
    isLeaf?: boolean;
}

export interface CascaderOptionRenderContext {
    level: number;
    active: boolean;
    selected: boolean;
    expandable: boolean;
    nonSelectable: boolean;
}

export type CascaderValue = string[];

export interface CascaderSelectProps {
    options: CascaderOption[];
    value?: CascaderValue;
    defaultValue?: CascaderValue;
    onChange?: (value: CascaderValue, selectedOptions: CascaderOption[]) => void;
    loadChildren?: (option: CascaderOption, selectedOptions: CascaderOption[]) => Promise<CascaderOption[]>;
    placeholder?: string;
    disabled?: boolean;
    changeOnSelect?: boolean;
    opened?: boolean;
    defaultOpened?: boolean;
    onOpenChange?: (opened: boolean) => void;
    position?: FloatingPosition;
    columnWidth?: number;
    maxWidth?: number | string;
    matchTriggerWidth?: boolean;
    maxHeight?: number;
    zIndex?: number;
    withinPortal?: boolean;
    emptyText?: ReactNode;
    loadingText?: ReactNode;
    errorText?: ReactNode;
    searchable?: boolean;
    searchPlaceholder?: string;
    flatSearch?: boolean;
    /** Preserve path search, auto-expand unique branches and restore navigation after clearing. */
    autoExpandSearch?: boolean;
    recentValues?: string[];
    searchInputHeight?: number;
    searchDivider?: boolean;
    optionHeight?: number;
    className?: string;
    panelClassName?: string;
    selectProps?: Omit<
        SelectProps,
        | 'data'
        | 'value'
        | 'defaultValue'
        | 'onChange'
        | 'dropdownOpened'
        | 'defaultDropdownOpened'
        | 'onDropdownOpen'
        | 'onDropdownClose'
        | 'disabled'
        | 'placeholder'
        | 'renderValue'
    >;
    renderOption?: (option: CascaderOption, context: CascaderOptionRenderContext) => ReactNode;
    renderValue?: (selectedOptions: CascaderOption[], value: CascaderValue) => ReactNode;
    targetComponent?: (props: { opened: boolean; disabled: boolean; onClick: () => void }) => ReactNode;
    'data-testid'?: string;
}

interface CascaderColumn {
    level: number;
    options: CascaderOption[];
    parentPath: CascaderOption[];
    loading?: boolean;
    error?: boolean;
}

function valuePathKey(value: readonly string[]): string {
    return value.join(PATH_SEPARATOR);
}

function optionPathValue(path: readonly CascaderOption[]): CascaderValue {
    return path.map((option) => option.value);
}

function labelToString(label: ReactNode): string {
    if (typeof label === 'string') return label;
    if (typeof label === 'number') return String(label);
    return '';
}

function sameValuePath(left: readonly string[], right: readonly string[]): boolean {
    return left.length === right.length && left.every((value, index) => value === right[index]);
}

/** 当前行是否落在面板导航路径上（仅用 activePath，不用已提交 value） */
function isActiveOption(
    activePath: readonly CascaderOption[],
    level: number,
    optionValuePath: readonly string[],
): boolean {
    if (activePath.length <= level) return false;
    if (activePath[level]?.value !== optionValuePath[level]) return false;
    return optionValuePath.every((value, index) => activePath[index]?.value === value);
}

function findOptionPath(
    options: readonly CascaderOption[],
    value: readonly string[],
    loadedChildren: ReadonlyMap<string, CascaderOption[]>,
): CascaderOption[] {
    const path: CascaderOption[] = [];
    let levelOptions = options;

    for (const itemValue of value) {
        const matched = levelOptions.find((option) => option.value === itemValue);
        if (!matched) break;
        path.push(matched);
        levelOptions = loadedChildren.get(valuePathKey(optionPathValue(path))) ?? matched.children ?? [];
    }

    return path;
}

function useUncontrolledArrayValue(
    value: CascaderValue | undefined,
    defaultValue: CascaderValue | undefined,
): [CascaderValue, (next: CascaderValue) => void] {
    const [internalValue, setInternalValue] = useState<CascaderValue>(() => defaultValue ?? []);
    return [value ?? internalValue, setInternalValue];
}

function useUncontrolledBoolean(
    value: boolean | undefined,
    defaultValue: boolean | undefined,
    onChange: ((next: boolean) => void) | undefined,
): [boolean, (next: boolean) => void] {
    const [internalValue, setInternalValue] = useState(defaultValue ?? false);
    const current = value ?? internalValue;

    return [current, (next: boolean) => {
        if (value === undefined) setInternalValue(next);
        onChange?.(next);
    }];
}

/** Figma 439:47597 CEX_circlefilled_success（叶子选中勾） */
function CascaderCheckIcon() {
    return (
        <svg viewBox="0 0 13.3333 13.3333" fill="none" xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" aria-hidden focusable="false">
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M6.66667 0C10.3486 0 13.3333 2.98477 13.3333 6.66667C13.3333 10.3486 10.3486 13.3333 6.66667 13.3333C2.98477 13.3333 0 10.3486 0 6.66667C0 2.98477 2.98477 0 6.66667 0ZM9.74935 4.11263C9.61125 3.99129 9.40091 4.00467 9.2793 4.14258L5.96549 7.90495L4.15104 6.11393C4.01999 5.98459 3.809 5.98611 3.67969 6.11719L3.21159 6.5918C3.08237 6.72283 3.08386 6.93387 3.21484 7.06315L5.73242 9.54818C5.89599 9.70962 6.16189 9.70044 6.3138 9.528L10.2799 5.02409C10.4015 4.88597 10.388 4.6757 10.25 4.55404L9.74935 4.11263Z"
                fill="currentColor"
            />
        </svg>
    );
}

export function CascaderSelect({
    options,
    value,
    defaultValue,
    onChange,
    loadChildren,
    placeholder = '请选择',
    disabled = false,
    changeOnSelect = false,
    opened,
    defaultOpened,
    onOpenChange,
    position = 'bottom-start',
    /** Figma 439:47597 首列 182 */
    columnWidth = 128,
    maxWidth,
    matchTriggerWidth = true,
    maxHeight = 216,
    zIndex = 1200,
    withinPortal = true,
    emptyText = '暂无数据',
    loadingText = '加载中...',
    errorText = '加载失败，点击重试',
    searchable = false,
    searchPlaceholder = '搜索选项',
    flatSearch = false,
    autoExpandSearch = false,
    recentValues = [],
    searchInputHeight,
    searchDivider = true,
    optionHeight = 40,
    className,
    panelClassName,
    selectProps,
    renderOption,
    renderValue,
    targetComponent,
    'data-testid': dataTestId,
}: CascaderSelectProps) {
    // Figma 439:47597：首列 182，后续列 128
    const firstColumnWidth = 182;
    const [currentValue, setInternalValue] = useUncontrolledArrayValue(value, defaultValue);
    const [popoverOpened, setPopoverOpened] = useUncontrolledBoolean(opened, defaultOpened, onOpenChange);
    const [activePath, setActivePath] = useState<CascaderOption[]>([]);
    const { searchKeyword, changeSearchKeyword, displayedOptions, navigationPath } = useCascaderSearch(options, activePath, setActivePath, autoExpandSearch && !flatSearch, popoverOpened);
    const [loadedChildren, setLoadedChildren] = useState<Map<string, CascaderOption[]>>(() => new Map());
    const [loadingKeys, setLoadingKeys] = useState<Set<string>>(() => new Set());
    const [errorKeys, setErrorKeys] = useState<Set<string>>(() => new Set());

    const [targetWidth, setTargetWidth] = useState<number>();
    const triggerRef = useRef<HTMLDivElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!popoverOpened) return undefined;

        const handlePointerDown = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (triggerRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            setPopoverOpened(false);
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape' && !event.isComposing) { event.preventDefault(); event.stopPropagation(); setPopoverOpened(false); }
        };

        document.addEventListener('pointerdown', handlePointerDown, true);
        document.addEventListener('keydown', handleKeyDown);
        return () => {
            document.removeEventListener('pointerdown', handlePointerDown, true);
            document.removeEventListener('keydown', handleKeyDown);
        };
    }, [popoverOpened, setPopoverOpened]);
    const selectedPath = useMemo(
        () => findOptionPath(options, currentValue, loadedChildren),
        [currentValue, loadedChildren, options],
    );



    // 仅在「关闭 → 打开」时把导航路径同步为已选值。
    // 若依赖 selectedPath：面板打开期间 options/loadedChildren 引用变化会重建 selectedPath，
    // 从而把用户刚点的 B 重置回 A，出现「右侧列已变、左侧 A 仍高亮」或导航被打回。
    const wasPopoverOpenedRef = useRef(false);
    useEffect(() => {
        if (popoverOpened && !wasPopoverOpenedRef.current) {
            setActivePath(selectedPath);
        }
        wasPopoverOpenedRef.current = popoverOpened;
    }, [popoverOpened, selectedPath]);

    useLayoutEffect(() => {
        if (!popoverOpened || maxWidth === undefined || !matchTriggerWidth) return undefined;

        const updateTargetWidth = () => {
            const nextWidth = triggerRef.current?.getBoundingClientRect().width;
            if (!nextWidth) return;
            setTargetWidth(typeof maxWidth === 'number' ? Math.min(nextWidth, maxWidth) : nextWidth);
        };

        updateTargetWidth();
        window.addEventListener('resize', updateTargetWidth);
        return () => window.removeEventListener('resize', updateTargetWidth);
    }, [matchTriggerWidth, maxWidth, popoverOpened]);

    const emitChange = (nextPath: CascaderOption[]) => {
        const nextValue = optionPathValue(nextPath);
        if (!sameValuePath(currentValue, nextValue)) {
            setInternalValue(nextValue);
            onChange?.(nextValue, nextPath);
        }
    };

    const getChildren = (option: CascaderOption, path: CascaderOption[]): CascaderOption[] => {
        return loadedChildren.get(valuePathKey(optionPathValue(path))) ?? option.children ?? [];
    };

    const canLoadChildren = (option: CascaderOption) => {
        return Boolean(loadChildren) && option.isLeaf !== true;
    };

    const isExpandable = (option: CascaderOption, path: CascaderOption[]) => {
        return getChildren(option, path).length > 0 || canLoadChildren(option);
    };

    const loadOptionChildren = async (option: CascaderOption, path: CascaderOption[]) => {
        if (!loadChildren || option.isLeaf === true) return option.children ?? [];

        const key = valuePathKey(optionPathValue(path));
        const cached = loadedChildren.get(key);
        if (cached) return cached;

        setLoadingKeys((current) => new Set(current).add(key));
        setErrorKeys((current) => {
            const next = new Set(current);
            next.delete(key);
            return next;
        });

        try {
            const children = await loadChildren(option, path);
            setLoadedChildren((current) => {
                const next = new Map(current);
                next.set(key, children);
                return next;
            });
            return children;
        } catch {
            setErrorKeys((current) => new Set(current).add(key));
            return null;
        } finally {
            setLoadingKeys((current) => {
                const next = new Set(current);
                next.delete(key);
                return next;
            });
        }
    };

    const commitPath = (nextPath: CascaderOption[]) => {
        if (disabled) return;
        emitChange(nextPath);
        setPopoverOpened(false);
    };
    const handleOptionClick = async (option: CascaderOption, level: number) => {
        if (option.disabled) return;

        const nextPath = [...activePath.slice(0, level), option];
        setActivePath(nextPath);

        const knownChildren = getChildren(option, nextPath);
        if (option.nonSelectable) {
            if (knownChildren.length > 0) return;
            if (canLoadChildren(option)) {
                await loadOptionChildren(option, nextPath);
            }
            return;
        }

        if (changeOnSelect) {
            emitChange(nextPath);
        }

        if (option.isLeaf === true) {
            commitPath(nextPath);
            return;
        }

        if (knownChildren.length > 0) return;

        if (canLoadChildren(option)) {
            const loaded = await loadOptionChildren(option, nextPath);
            if (loaded === null) return;
            if (loaded.length === 0) commitPath(nextPath);
            return;
        }

        commitPath(nextPath);
    };

    const columns = useMemo<CascaderColumn[]>(() => {
        const result: CascaderColumn[] = [{ level: 0, options: displayedOptions, parentPath: [] }];

        navigationPath.forEach((option, index) => {
            const parentPath = navigationPath.slice(0, index + 1);
            const key = valuePathKey(optionPathValue(parentPath));
            const children = loadedChildren.get(key) ?? option.children ?? [];
            if (children.length > 0 || loadingKeys.has(key) || errorKeys.has(key)) {
                result.push({
                    level: index + 1,
                    options: children,
                    parentPath,
                    loading: loadingKeys.has(key),
                    error: errorKeys.has(key),
                });
            }
        });

        return result;
    }, [navigationPath, displayedOptions, errorKeys, loadedChildren, loadingKeys]);

    const columnsRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const element = columnsRef.current;
        if (autoExpandSearch && element && element.scrollWidth > element.clientWidth) element.scrollLeft = element.scrollWidth;
    }, [autoExpandSearch, columns.length]);

    const terminalValue = currentValue[currentValue.length - 1] ?? null;
    const clearable = Boolean(selectProps?.clearable);
    const defaultSelectedValueNode = selectedPath.length > 0 ? (
        <span className="flex min-w-0 items-center gap-1 truncate">
            {selectedPath.map((option, index) => (
                <Fragment key={`${index}-${option.value}`}>
                    {index > 0 ? <span className="text-[var(--color-text-text-tertiary,#a0a7b0)]">/</span> : null}
                    <span className="truncate">{labelToString(option.label) || String(option.value)}</span>
                </Fragment>
            ))}
        </span>
    ) : null;
    const selectedValueNode = renderValue !== undefined
        ? renderValue(selectedPath, currentValue)
        : defaultSelectedValueNode;
    const optionRowStyle = useMemo<CSSProperties>(() => ({
        height: optionHeight,
        minHeight: optionHeight,
    }), [optionHeight]);
    const {
        onClear: selectOnClear,
        persistentClear: _persistentClear,
        rightSection: selectRightSection,
        styles: selectStyles,
        ...restSelectProps
    } = selectProps ?? {};

    const flatEntries = useMemo(() => collectCascaderEntries(options), [options]);
    const searchEntries = flatSearch && searchKeyword.trim() ? searchCascaderEntries(flatEntries, searchKeyword) : null;
    const recentEntries = recentValues.map(id => flatEntries.find(entry => entry.option.value === id && !entry.option.disabled)).filter((entry): entry is NonNullable<typeof entry> => Boolean(entry)).slice(0, 3);
    const clearSelection = () => {
        setActivePath([]);
        emitChange([]);
        selectOnClear?.();
        setPopoverOpened(false);
    };

    const popoverContent = (
        <div
            ref={panelRef}
            onKeyDown={handleCascaderNavigation}
            className={`overflow-hidden rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] shadow-[0_4px_14px_rgba(0,0,0,0.08)] ${panelClassName ?? ""}`.trim()}
            style={{ maxWidth, minWidth: targetWidth } as CSSProperties}
            data-cascader-panel
            data-testid={dataTestId ? `${dataTestId}-panel` : undefined}
        >
            {searchable ? (
                <div className={`p-2 ${searchDivider ? 'border-0 border-b border-solid border-[var(--color-line-divider-strong,#f2f3f4)]' : ''}`}>
                    <Input
                        type="search"
                        size="sm"
                        h={searchInputHeight}
                        value={searchKeyword}
                        placeholder={searchPlaceholder}
                        aria-label={searchPlaceholder}
                        rightSection={autoExpandSearch ? <SelectClearButton visible={Boolean(searchKeyword)} ariaLabel="清空搜索" onClear={() => changeSearchKeyword('')} /> : undefined}
                        leftSection={<Search size={14} strokeWidth={1.8} aria-hidden="true" />}
                        data-testid={dataTestId ? `${dataTestId}-search` : undefined}
                        onChange={(event) => {
                            changeSearchKeyword(event.currentTarget.value);
                        }}
                    />
                </div>
            ) : null}
            {!searchKeyword.trim() && recentEntries.length ? <CascaderFlatList entries={recentEntries} selected={currentValue.slice(-1)} onSelect={entry => commitPath(entry.path)} maxHeight={maxHeight} recent /> : null}
            {searchEntries ? <CascaderFlatList entries={searchEntries} selected={currentValue.slice(-1)} onSelect={entry => commitPath(entry.path)} maxHeight={maxHeight} /> : <div ref={columnsRef} className="flex overflow-x-auto p-1">
                {columns.map((column, columnIndex) => {
                    const colWidth = column.level === 0 ? firstColumnWidth : columnWidth;
                    // 只有一列时让它撑满面板，避免面板被 trigger 宽度拉宽后右侧留白。
                    const fillsPanel = columns.length === 1;
                    const resolvedColWidth = fillsPanel && targetWidth
                        ? Math.max(colWidth, targetWidth - 8)
                        : colWidth;
                    return (
                    <Fragment key={`${column.level}-${optionPathValue(column.parentPath).join('/')}`}>
                        {columnIndex > 0 ? (
                            <div className="w-px shrink-0 self-stretch bg-[var(--color-line-divider-strong,#f2f3f4)]" aria-hidden />
                        ) : null}
                    <div
                        className={`box-border min-w-0 overflow-y-auto p-1 ${fillsPanel ? 'flex-1' : 'shrink-0'}`}
                        style={{
                            width: fillsPanel ? undefined : resolvedColWidth,
                            minWidth: resolvedColWidth,
                            maxHeight,
                        } as CSSProperties}
                        data-cascader-column="" data-testid={dataTestId ? `${dataTestId}-column-${column.level}` : undefined}
                    >
                    {column.loading ? (
                        <div className="flex items-center px-2 py-0 text-[14px] font-medium text-[var(--color-text-text-secondary,#84888c)]" style={optionRowStyle}><InlineLoading className="mr-2" />{loadingText}</div>
                    ) : null}
                    {column.error ? (
                        <button
                            type="button"
                            className="flex w-full items-center rounded-[6px] px-2 py-0 text-left text-[14px] font-medium text-[var(--color-function-red,#de2910)] hover:bg-[var(--color-cmpt-component-hover,#f5f6f7)]"
                            style={optionRowStyle}
                            onClick={() => {
                                const parent = column.parentPath[column.parentPath.length - 1];
                                if (parent) void loadOptionChildren(parent, column.parentPath);
                            }}
                        >
                            {errorText}
                        </button>
                    ) : null}
                    {!column.loading && !column.error && column.options.length === 0 ? (
                        <div className="flex items-center px-2 py-0 text-[14px] font-medium text-[var(--color-text-text-secondary,#84888c)]" style={optionRowStyle}>{autoExpandSearch && searchKeyword.trim() ? <EmptyState variant="compact" label="未找到匹配业务线" /> : emptyText}</div>
                    ) : null}
                    {column.options.map((option) => {
                        const optionPath = [...column.parentPath, option];
                        const optionValuePath = optionPathValue(optionPath);
                        // active = 面板内当前导航路径；高亮只跟 active，不跟已提交 selected
                        const active = isActiveOption(activePath, column.level, optionValuePath);
                        const selected = currentValue[column.level] === option.value
                            && currentValue.slice(0, column.level + 1).every((itemValue, index) => itemValue === optionValuePath[index]);
                        const expandable = isExpandable(option, optionPath);
                        // 勾选：已提交叶子，且当前导航仍落在该叶子路径上
                        const showCheck = selected && !expandable && isActiveOption(activePath, column.level, optionValuePath);

                        return (
                            <button
                                key={option.value}
                                type="button"
                                disabled={option.disabled}
                                aria-label={labelToString(option.label) || undefined}
                                aria-expanded={expandable ? active : undefined}
                                data-cascader-option="" data-expandable={expandable || undefined}
                                data-active={active ? 'true' : undefined}
                                data-selected={selected ? 'true' : undefined}
                                className={`flex w-full min-w-0 items-center gap-2 rounded-[6px] px-2 py-0 text-left text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] transition-colors focus:outline-none focus-visible:outline focus-visible:outline-1 focus-visible:-outline-offset-1 focus-visible:outline-[var(--color-text-text-secondary)] disabled:cursor-not-allowed disabled:opacity-50 ${
                                    active
                                        ? 'bg-[var(--color-cmpt-component-hover,#f5f6f7)]'
                                        : 'bg-transparent hover:bg-[var(--color-cmpt-component-hover,#f5f6f7)]'
                                }`}
                                style={optionRowStyle}
                                data-testid={dataTestId ? `${dataTestId}-option-${optionValuePath.join('-')}` : undefined}
                                onKeyDown={event => { if (event.key === 'ArrowRight' && expandable && !event.nativeEvent.isComposing) void handleOptionClick(option, column.level); }}
                                onClick={() => void handleOptionClick(option, column.level)}
                            >
                                <CascaderOptionLabel text={labelToString(option.label)}>
                                    {renderOption?.(option, {
                                        level: column.level,
                                        active,
                                        selected,
                                        expandable,
                                        nonSelectable: Boolean(option.nonSelectable),
                                    }) ?? <CascaderSearchLabel label={option.label} keyword={autoExpandSearch ? searchKeyword : ''} />}
                                </CascaderOptionLabel>
                                {expandable ? (
                                    <span className="inline-flex shrink-0 items-center justify-center text-[var(--color-text-text-secondary,#84888c)]" aria-hidden>
                                        <IconChevronRight size={14} stroke={1.5} aria-hidden="true" />
                                    </span>
                                ) : showCheck ? (
                                    <span className="inline-flex shrink-0 items-center justify-center text-[var(--color-text-text-primary,#303236)]" aria-hidden>
                                        <CascaderCheckIcon />
                                    </span>
                                ) : null}
                            </button>
                        );
                    })}
                    </div>
                    </Fragment>
                    );
                })}
            </div>}
        </div>
    );
    return (
        <Popover
            mode="controlled"
            opened={popoverOpened}
            onOpenChange={(next) => {
                if (disabled && next) return;
                setPopoverOpened(next);
            }}
            disabled={disabled}
            content={popoverContent}
            position={position}
            offset={4}
            // Portal 浮层使用 fixed，避免绝对定位层受页面 flex/滚动容器尺寸变化影响。
            // 非 portal 场景保留 absolute，继续相对当前文档布局定位。
            floatingStrategy={withinPortal ? 'fixed' : 'absolute'}
            zIndex={zIndex}
            withinPortal={withinPortal}
        >
            <div
                ref={triggerRef}
                className={className}
                data-testid={dataTestId ? `${dataTestId}-trigger` : undefined}
                onPointerDown={(event: ReactPointerEvent<HTMLDivElement>) => {
                    if (disabled) return;
                    event.stopPropagation();
                }}
                onClick={targetComponent ? undefined : (event: MouseEvent<HTMLDivElement>) => {
                    if (disabled) return;
                    event.stopPropagation();
                    setPopoverOpened(!popoverOpened);
                }}
            >
                {targetComponent ? targetComponent({ opened: popoverOpened, disabled, onClick: () => { if (!disabled) setPopoverOpened(!popoverOpened); } }) : <Select
                    {...restSelectProps}
                    clearable={false}
                    // Gate Select renders its input value underneath renderValue. Keep the
                    // backing label empty so the cascader path is the only visible value.
                    data={terminalValue ? [{ value: terminalValue, label: '' }] : []}
                    value={terminalValue}
                    onChange={(nextValue: string | null) => {
                        if (nextValue) return;
                        clearSelection();
                    }}
                    dropdownOpened={false}
                    placeholder={terminalValue ? '' : placeholder}
                    disabled={disabled}
                    readOnly
                    rightSection={selectRightSection ?? (
                        <span className="inline-flex items-center gap-1 pr-1 text-[var(--color-icon-icon-secondary,var(--color-text-text-tertiary,#a0a7b0))]">
                            {clearable ? (
                                <SelectClearButton
                                    visible={Boolean(terminalValue)}
                                    testId={dataTestId ? `${dataTestId}-clear` : undefined}
                                    onClear={clearSelection}
                                />
                            ) : null}
                            <SelectChevronIcon
                                opened={popoverOpened}
                                data-testid={dataTestId ? `${dataTestId}-arrow` : undefined}
                            />
                        </span>
                    )}
                    renderValue={() => selectedValueNode ? (
                        <span
                            className={`flex w-full min-w-0 items-center pl-2 ${clearable ? 'pr-14' : 'pr-8'}`}
                            data-testid={dataTestId ? `${dataTestId}-value` : undefined}
                        >
                            {selectedValueNode}
                        </span>
                    ) : null}
                    classNames={{
                        ...selectProps?.classNames,
                        input: [
                            selectProps?.classNames && 'input' in selectProps.classNames
                                ? (selectProps.classNames as { input?: string }).input
                                : undefined,
                            // 只读触发器：隐藏文字光标，点开面板后不再像还能输入（侧栏变体同样处理）
                            '!overflow-hidden !text-ellipsis !whitespace-nowrap !caret-transparent',
                        ].filter(Boolean).join(' '),
                        wrapper: [
                            selectProps?.classNames && 'wrapper' in selectProps.classNames
                                ? (selectProps.classNames as { wrapper?: string }).wrapper
                                : undefined,
                            '!min-w-0 !overflow-hidden',
                        ].filter(Boolean).join(' '),
                    }}
                    styles={{
                        ...(selectStyles ?? {}),
                        section: {
                            ...(typeof selectStyles === 'object' && selectStyles && 'section' in selectStyles
                                ? (selectStyles as { section?: CSSProperties }).section
                                : undefined),
                            width: clearable ? 52 : 32,
                        },
                        input: {
                            ...(typeof selectStyles === 'object' && selectStyles && 'input' in selectStyles
                                ? (selectStyles as { input?: CSSProperties }).input
                                : undefined),
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                        },
                    }}
                />}
            </div>
        </Popover>
    );
}

CascaderSelect.displayName = 'CascaderSelect';
