import * as RadixPopover from '@radix-ui/react-popover';
import {
    useCallback,
    useEffect,
    useId,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
    type ComponentType,
    type CSSProperties,
    type FormEvent,
    type KeyboardEvent,
    type MouseEvent,
    type ReactNode,
    type Ref,
    type UIEvent,
} from 'react';
import { ChevronDown, Search, X } from 'lucide-react';
import { InlineLoading } from '../InlineLoading';
import { parseFloatingPosition, type FloatingPosition } from '../popoverPosition';
import { APP_OVERLAY_Z_INDEX } from '../overlayZIndex';
import { SelectItemCheckIcon } from './SelectItemCheckIcon';
import {
    createAsyncSearchController,
    filterSelectOptions,
    findNextEnabledOptionIndex,
    groupNormalizedOptions,
    mergeSelectOptions,
    normalizeMultiSelectValue,
    normalizeSelectData,
    toggleMultiSelectValue,
    type NormalizedSelectOption,
    type SelectData,
    type SelectDataItem,
    type SelectFilterFn,
    type SelectOptionItem,
} from './selectLogic';
import {
    cx,
    extractStyleShorthands,
    FOCUS_RING_CLASS,
    mergeStyles,
    toCssSize,
    type CompatStyleShorthandProps,
    type CssLength,
} from './styleProps';

export type SelectSize = 'xs' | 'sm' | 'md' | 'lg' | 'xl';

export interface SelectSlotClassNames {
    root?: string;
    wrapper?: string;
    input?: string;
    section?: string;
    dropdown?: string;
    options?: string;
    option?: string;
    group?: string;
    groupLabel?: string;
    empty?: string;
    pill?: string;
    pillsList?: string;
    searchInput?: string;
}

export interface SelectSlotStyles {
    root?: CSSProperties;
    wrapper?: CSSProperties;
    input?: CSSProperties;
    section?: CSSProperties;
    dropdown?: CSSProperties;
    options?: CSSProperties;
    option?: CSSProperties;
    group?: CSSProperties;
    groupLabel?: CSSProperties;
    empty?: CSSProperties;
    pill?: CSSProperties;
    pillsList?: CSSProperties;
    searchInput?: CSSProperties;
}

export interface SelectRenderOptionContext {
    option: NormalizedSelectOption;
    checked?: boolean;
}

export interface SelectTargetComponentProps {
    onClick: (event?: any) => void;
    dropdownOpened: boolean;
    disabled?: boolean;
    invalid?: boolean;
    value?: any;
    placeholder?: string;
}

export type SelectTargetComponent = (props: SelectTargetComponentProps) => ReactNode;

export interface SelectBaseProps extends CompatStyleShorthandProps {
    id?: string;
    data?: SelectData;
    placeholder?: string;
    disabled?: boolean;
    readOnly?: boolean;
    loading?: boolean;
    size?: SelectSize;
    dropdownSize?: SelectSize;
    type?: 'primary' | 'secondary' | 'default' | string;
    variant?: string;
    label?: ReactNode;
    error?: ReactNode;
    invalid?: boolean;
    clearable?: boolean;
    persistentClear?: boolean;
    onClear?: () => void;
    isShowClearButton?: boolean;
    searchable?: boolean;
    inlineSearchable?: boolean;
    withSearchBox?: boolean;
    searchPlaceholder?: string;
    searchValue?: string;
    onSearchChange?: (value: string) => void;
    disableInternalSearch?: boolean;
    searchBoxLoading?: boolean;
    triggerSearchBoxFocus?: boolean;
    filter?: SelectFilterFn;
    nothingFound?: ReactNode;
    emptyLabel?: ReactNode;
    leftSection?: ReactNode;
    rightSection?: ReactNode;
    noDefaultIcon?: boolean;
    noDefaultCheckIcon?: boolean;
    defaultArrowType?: 'line' | 'solid' | string;
    renderOption?: (context: SelectRenderOptionContext) => ReactNode;
    renderGroup?: (group: { group?: string }) => ReactNode;
    renderValue?: (option: NormalizedSelectOption | null) => ReactNode;
    targetComponent?: SelectTargetComponent;
    dropdownTitle?: ReactNode;
    topSection?: ReactNode;
    bottomSection?: ReactNode;
    footerSection?: ReactNode;
    optionsInnerContent?: ReactNode;
    optionsRef?: Ref<HTMLDivElement>;
    optionDisabled?: (option: NormalizedSelectOption) => boolean;
    dropdownOpened?: boolean;
    defaultDropdownOpened?: boolean;
    onDropdownOpen?: () => void;
    onDropdownClose?: () => void;
    dropdownPosition?: FloatingPosition;
    dropdownStyle?: CSSProperties;
    popoverWidth?: 'target' | CssLength;
    popoverMaxWidth?: CssLength;
    popoverOffset?: number;
    middlewares?: {
        flip?: boolean | Record<string, unknown>;
        shift?: boolean | Record<string, unknown>;
        size?:
            | boolean
            | {
                  apply?: (args: {
                      availableWidth: number;
                      availableHeight: number;
                      elements: { floating: HTMLElement; reference: Element };
                      rects: { reference: { width: number; height: number } };
                      [key: string]: unknown;
                  }) => void;
                  [key: string]: unknown;
              };
        [key: string]: unknown;
    };
    minDropdownHeight?: CssLength;
    maxDropdownHeight?: CssLength;
    h5DropdownHeight?: CssLength;
    withinPortal?: boolean;
    zIndex?: number;
    withCloseButton?: boolean;
    keepMounted?: boolean;
    className?: string;
    classNames?: SelectSlotClassNames;
    style?: CSSProperties;
    styles?: SelectSlotStyles;
    title?: string;
    'aria-label'?: string;
    onInput?: (event: FormEvent<HTMLElement>) => void;
    onKeyDown?: (event: KeyboardEvent<HTMLElement>) => void;
    onKeyDownCapture?: (event: KeyboardEvent<HTMLElement>) => void;
}

export interface SelectProps extends SelectBaseProps {
    value?: string | null;
    defaultValue?: string | null;
    onChange?: (value: string | null, option?: NormalizedSelectOption | null) => void;
    allowDeselect?: boolean;
}

export interface MultiSelectProps extends SelectBaseProps {
    value?: string[];
    defaultValue?: string[];
    onChange?: (value: string[]) => void;
    allowDeselect?: boolean;
    enablePill?: boolean;
    maxValues?: number;
}

export type SearchSelectProps = SelectProps;
export type SearchMultiSelectProps = MultiSelectProps;

export interface AsyncSelectLoadResult {
    options?: SelectData;
    data?: SelectData;
    hasMore?: boolean;
    total?: number;
}

export type AsyncSelectLoadOptions = (
    page: number,
    keyword: string,
    signal?: AbortSignal,
) => Promise<AsyncSelectLoadResult | SelectDataItem[]>;

export interface AsyncSelectExtraProps {
    loadOptions: AsyncSelectLoadOptions;
    searchDebounce?: number;
    infiniteScroll?: boolean;
    cacheKey?: string;
    initFetchData?: SelectData;
    onDataLoaded?: (data: SelectOptionItem[]) => void;
}

export type AsyncSearchSelectProps = Omit<SearchSelectProps, 'data'> &
    AsyncSelectExtraProps & {
        data?: SelectData;
    };

export type AsyncSearchMultiSelectProps = Omit<SearchMultiSelectProps, 'data'> &
    AsyncSelectExtraProps & {
        data?: SelectData;
    };

const INPUT_SIZE_CLASSES: Record<SelectSize, string> = {
    xs: 'min-h-[28px] px-2 text-[12px]',
    sm: 'min-h-[32px] px-2.5 text-[13px]',
    md: 'min-h-[36px] px-3 text-[14px]',
    lg: 'min-h-[40px] px-3.5 text-[14px]',
    xl: 'min-h-[44px] px-4 text-[15px]',
};

const OPTION_SIZE_CLASSES: Record<SelectSize, string> = {
    xs: 'min-h-[28px] px-2 py-1 text-[12px]',
    sm: 'min-h-[32px] px-2.5 py-1.5 text-[13px]',
    md: 'min-h-[36px] px-3 py-1.5 text-[14px]',
    lg: 'min-h-[40px] px-3 py-2 text-[14px]',
    xl: 'min-h-[44px] px-3.5 py-2 text-[15px]',
};

function assignRef<T>(ref: Ref<T> | undefined, value: T | null) {
    if (!ref) return;
    if (typeof ref === 'function') {
        ref(value);
    } else {
        (ref as { current: T | null }).current = value;
    }
}

interface InternalSelectProps extends SelectBaseProps {
    multiple: boolean;
    selectedValues: string[];
    onSelectValue: (value: string) => void;
    onClearAll: () => void;
    enablePill?: boolean;
    onScrollOptions?: (event: UIEvent<HTMLDivElement>) => void;
}

function CompatSelectCore({
    multiple,
    selectedValues,
    onSelectValue,
    onClearAll,
    enablePill = true,
    onScrollOptions,
    id,
    data,
    placeholder = '请选择',
    disabled = false,
    loading = false,
    size = 'sm',
    dropdownSize,
    label,
    error,
    invalid,
    clearable = false,
    onClear,
    isShowClearButton,
    searchable = false,
    inlineSearchable = false,
    withSearchBox = false,
    searchPlaceholder = '搜索...',
    searchValue: controlledSearch,
    onSearchChange,
    disableInternalSearch = false,
    searchBoxLoading = false,
    triggerSearchBoxFocus = true,
    filter,
    nothingFound = '暂无选项',
    emptyLabel,
    leftSection,
    rightSection,
    noDefaultIcon = false,
    noDefaultCheckIcon = false,
    renderOption,
    renderGroup,
    renderValue,
    targetComponent,
    dropdownTitle,
    topSection,
    bottomSection,
    footerSection,
    optionsInnerContent,
    optionsRef,
    optionDisabled,
    dropdownOpened,
    defaultDropdownOpened = false,
    onDropdownOpen,
    onDropdownClose,
    dropdownPosition = 'bottom-start',
    dropdownStyle,
    popoverWidth,
    popoverMaxWidth,
    popoverOffset,
    middlewares,
    maxDropdownHeight = 260,
    withinPortal = true,
    zIndex = APP_OVERLAY_Z_INDEX.notification,
    keepMounted = false,
    className,
    classNames,
    style,
    styles,
    title,
    'aria-label': ariaLabel,
    onInput,
    onKeyDown,
    onKeyDownCapture,
    w,
    h,
    miw,
    mih,
    maw,
    mah,
    p,
    px,
    py,
    pt,
    pb,
    pl,
    pr,
    m,
    mx,
    my,
    mt,
    mb,
    ml,
    mr,
    fz,
    fw,
    radius,
    bg,
    c,
}: InternalSelectProps) {
    const listboxId = useId();
    const [uncontrolledOpen, setUncontrolledOpen] = useState(defaultDropdownOpened);
    const isControlledOpen = dropdownOpened !== undefined;
    const isOpen = disabled ? false : (isControlledOpen ? dropdownOpened : uncontrolledOpen);

    const [uncontrolledSearch, setUncontrolledSearch] = useState('');
    const search = controlledSearch !== undefined ? controlledSearch : uncontrolledSearch;
    const [activeIndex, setActiveIndex] = useState<number>(-1);

    const contentRef = useRef<HTMLDivElement | null>(null);
    const searchInputRef = useRef<HTMLInputElement | null>(null);
    const internalOptionsRef = useRef<HTMLDivElement | null>(null);

    const normalizedOptions = useMemo(() => normalizeSelectData(data), [data]);
    const optionMap = useMemo(() => {
        const map = new Map<string, NormalizedSelectOption>();
        for (const opt of normalizedOptions) {
            map.set(opt.value, opt);
        }
        return map;
    }, [normalizedOptions]);

    const visibleOptions = useMemo(() => {
        if (disableInternalSearch) return normalizedOptions;
        return filterSelectOptions(normalizedOptions, search, filter);
    }, [disableInternalSearch, filter, normalizedOptions, search]);

    const groupedOptions = useMemo(() => groupNormalizedOptions(visibleOptions), [visibleOptions]);

    const setOpen = useCallback(
        (next: boolean) => {
            if (disabled && next) return;
            if (next === isOpen) return;
            if (!isControlledOpen) setUncontrolledOpen(next);
            if (next) {
                onDropdownOpen?.();
            } else {
                onDropdownClose?.();
                if (controlledSearch === undefined) setUncontrolledSearch('');
            }
        },
        [controlledSearch, disabled, isControlledOpen, isOpen, onDropdownClose, onDropdownOpen],
    );

    const handleSearchInput = useCallback(
        (next: string) => {
            if (controlledSearch === undefined) setUncontrolledSearch(next);
            onSearchChange?.(next);
            setActiveIndex(0);
        },
        [controlledSearch, onSearchChange],
    );

    useLayoutEffect(() => {
        if (!isOpen) return;
        const wrapper = contentRef.current?.parentElement;
        if (wrapper?.hasAttribute('data-radix-popper-content-wrapper')) {
            wrapper.style.zIndex = String(zIndex);
        }
    }, [isOpen, zIndex]);

    const showSearchBox = withSearchBox || searchable || inlineSearchable;

    useEffect(() => {
        if (!isOpen) {
            setActiveIndex(-1);
            return;
        }
        if (showSearchBox && triggerSearchBoxFocus) {
            const frame = window.requestAnimationFrame(() => {
                searchInputRef.current?.focus({ preventScroll: true });
            });
            return () => window.cancelAnimationFrame(frame);
        }
        return undefined;
    }, [isOpen, showSearchBox, triggerSearchBoxFocus]);

    const handleKeyDown = (event: KeyboardEvent<HTMLElement>) => {
        onKeyDown?.(event);
        if (event.defaultPrevented || disabled) return;

        if (event.key === 'Escape' && isOpen) {
            event.preventDefault();
            event.stopPropagation();
            setOpen(false);
            return;
        }

        if (event.key === 'ArrowDown') {
            event.preventDefault();
            if (!isOpen) {
                setOpen(true);
                setActiveIndex(findNextEnabledOptionIndex(visibleOptions, -1, 1, optionDisabled));
            } else {
                setActiveIndex((prev) => findNextEnabledOptionIndex(visibleOptions, prev, 1, optionDisabled));
            }
            return;
        }

        if (event.key === 'ArrowUp' && isOpen) {
            event.preventDefault();
            setActiveIndex((prev) =>
                findNextEnabledOptionIndex(
                    visibleOptions,
                    prev < 0 ? 0 : prev,
                    -1,
                    optionDisabled,
                ),
            );
            return;
        }

        if (event.key === 'Enter' && isOpen && activeIndex >= 0 && activeIndex < visibleOptions.length) {
            const target = visibleOptions[activeIndex];
            if (target && !target.disabled && !optionDisabled?.(target)) {
                event.preventDefault();
                onSelectValue(target.value);
                if (!multiple) setOpen(false);
            }
        }
    };

    const shorthandStyles = extractStyleShorthands({
        w,
        h,
        miw,
        mih,
        maw,
        mah,
        p,
        px,
        py,
        pt,
        pb,
        pl,
        pr,
        m,
        mx,
        my,
        mt,
        mb,
        ml,
        mr,
        fz,
        fw,
        radius,
        bg,
        c,
    });

    const { side, align } = parseFloatingPosition(dropdownPosition);
    const hasSelection = selectedValues.length > 0;
    const isInvalid = Boolean(invalid || error);
    const resolvedOptionSize = dropdownSize ?? size;

    const handleTriggerClick = (event: MouseEvent | KeyboardEvent) => {
        event.stopPropagation();
        if (!disabled) setOpen(!isOpen);
    };

    const renderTriggerContent = () => {
        if (targetComponent) {
            const targetProps: SelectTargetComponentProps = {
                onClick: handleTriggerClick,
                dropdownOpened: isOpen,
                disabled,
                invalid: isInvalid,
                value: multiple ? selectedValues : (selectedValues[0] ?? null),
                placeholder,
            };
            const TargetComp = targetComponent as ComponentType<SelectTargetComponentProps>;
            return <TargetComp {...targetProps} />;
        }

        const singleOption = !multiple && selectedValues[0] ? optionMap.get(selectedValues[0]) ?? {
            value: selectedValues[0],
            label: selectedValues[0],
        } : null;

        return (
            <div
                id={id}
                role="combobox"
                aria-expanded={isOpen}
                aria-controls={listboxId}
                aria-haspopup="listbox"
                aria-disabled={disabled || undefined}
                aria-invalid={isInvalid || undefined}
                aria-label={ariaLabel}
                title={title}
                tabIndex={disabled ? -1 : 0}
                onClick={handleTriggerClick}
                onKeyDown={handleKeyDown}
                onInput={onInput}
                className={cx(
                    'flex w-full cursor-pointer items-center gap-1.5 rounded-[8px] border border-solid bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#101828))] transition-colors',
                    INPUT_SIZE_CLASSES[size],
                    isInvalid
                        ? 'border-[var(--color-text-text-error,#f04438)]'
                        : isOpen
                          ? 'border-[var(--color-line-border-focus,var(--app-accent,#0068ff))]'
                          : 'border-[var(--color-line-border,var(--app-border,#e4e7ec))] hover:border-[var(--color-line-border-strong,#d0d5dd)]',
                    disabled && 'cursor-not-allowed bg-[var(--color-bg-secondary,#f7f8fa)] opacity-60',
                    FOCUS_RING_CLASS,
                    classNames?.input,
                )}
                style={mergeStyles(shorthandStyles, styles?.input)}
            >
                {leftSection ? (
                    <span className={cx('inline-flex shrink-0 items-center', classNames?.section)} style={styles?.section}>
                        {leftSection}
                    </span>
                ) : null}

                <div className="min-w-0 flex-1 truncate">
                    {multiple ? (
                        hasSelection ? (
                            enablePill ? (
                                <div className={cx('flex flex-wrap items-center gap-1 py-0.5', classNames?.pillsList)} style={styles?.pillsList}>
                                    {selectedValues.map((val) => {
                                        const opt = optionMap.get(val);
                                        return (
                                            <span
                                                key={val}
                                                className={cx(
                                                    'inline-flex max-w-full items-center gap-1 rounded-[4px] bg-[var(--color-bg-tertiary,#f2f4f7)] px-1.5 py-0.5 text-[12px] text-[var(--color-text-text-primary,#101828)]',
                                                    classNames?.pill,
                                                )}
                                                style={styles?.pill}
                                            >
                                                <span className="truncate">{opt?.label ?? val}</span>
                                                {!disabled ? (
                                                    <button
                                                        type="button"
                                                        aria-label={`移除 ${opt?.label ?? val}`}
                                                        onClick={(event) => {
                                                            event.stopPropagation();
                                                            onSelectValue(val);
                                                        }}
                                                        className="inline-flex cursor-pointer items-center border-0 bg-transparent p-0 text-[var(--color-icon-icon-secondary,#667085)] hover:text-[var(--color-text-text-primary,#101828)]"
                                                    >
                                                        <X size={11} aria-hidden />
                                                    </button>
                                                ) : null}
                                            </span>
                                        );
                                    })}
                                </div>
                            ) : (
                                <span className="truncate">
                                    {selectedValues.map((val) => optionMap.get(val)?.label ?? val).join(', ')}
                                </span>
                            )
                        ) : (
                            <span className="text-[var(--color-text-text-tertiary,#98a2b3)]">{placeholder}</span>
                        )
                    ) : singleOption ? (
                        renderValue ? (
                            renderValue(singleOption)
                        ) : (
                            <span className="truncate">{singleOption.label}</span>
                        )
                    ) : (
                        <span className="text-[var(--color-text-text-tertiary,#98a2b3)]">{placeholder}</span>
                    )}
                </div>

                {(clearable || isShowClearButton) && hasSelection && !disabled ? (
                    <button
                        type="button"
                        aria-label="清空选择"
                        onClick={(event) => {
                            event.stopPropagation();
                            onClearAll();
                            onClear?.();
                        }}
                        className="inline-flex h-4 w-4 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent text-[var(--color-icon-icon-secondary,#667085)] hover:text-[var(--color-text-text-primary,#101828)]"
                    >
                        <X size={12} aria-hidden />
                    </button>
                ) : null}

                {loading ? (
                    <InlineLoading size={14} />
                ) : rightSection !== undefined ? (
                    <span className={cx('inline-flex shrink-0 items-center', classNames?.section)} style={styles?.section}>
                        {rightSection}
                    </span>
                ) : !noDefaultIcon ? (
                    <ChevronDown
                        size={14}
                        aria-hidden
                        className={cx(
                            'shrink-0 text-[var(--color-icon-icon-secondary,#667085)] transition-transform',
                            isOpen && 'rotate-180',
                        )}
                    />
                ) : null}
            </div>
        );
    };

    let flatOptionIndex = -1;

    const popoverWidthStyle: CSSProperties | undefined = mergeStyles(
        popoverWidth === 'target'
            ? { width: 'var(--radix-popover-trigger-width)' }
            : popoverWidth !== undefined
              ? { width: toCssSize(popoverWidth) }
              : undefined,
        popoverMaxWidth !== undefined ? { maxWidth: toCssSize(popoverMaxWidth) } : undefined,
    );
    const avoidCollisions =
        middlewares && typeof middlewares === 'object' && 'flip' in middlewares && middlewares.flip === false
            ? false
            : true;

    const dropdownBody = (
        <RadixPopover.Content
            ref={contentRef}
            side={side}
            align={align}
            sideOffset={popoverOffset ?? 4}
            avoidCollisions={avoidCollisions}
            collisionPadding={8}
            onOpenAutoFocus={(event) => event.preventDefault()}
            onEscapeKeyDown={(event) => {
                event.stopPropagation();
                setOpen(false);
            }}
            onPointerDownOutside={() => setOpen(false)}
            onKeyDown={handleKeyDown}
            onKeyDownCapture={onKeyDownCapture}
            className={cx(
                'min-w-[var(--radix-popover-trigger-width)] overflow-hidden rounded-[8px] border border-solid border-[var(--color-line-border,var(--app-border,#e4e7ec))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#101828))] shadow-lg outline-none',
                classNames?.dropdown,
            )}
            style={mergeStyles({ zIndex }, popoverWidthStyle, dropdownStyle, styles?.dropdown)}
        >
            {dropdownTitle}
            {topSection}

            {showSearchBox ? (
                <div className="border-b border-solid border-[var(--color-line-border-subtle,#f2f3f4)] p-2">
                    <div className="flex items-center gap-1.5 rounded-[6px] border border-solid border-[var(--color-line-border,var(--app-border,#e4e7ec))] bg-[var(--color-bg-secondary,var(--app-surface-subtle,#f7f8fa))] px-2 py-1">
                        <Search size={13} className="shrink-0 text-[var(--color-icon-icon-tertiary,#98a2b3)]" aria-hidden />
                        <input
                            ref={searchInputRef}
                            type="search"
                            value={search}
                            placeholder={searchPlaceholder}
                            aria-label={searchPlaceholder}
                            onChange={(event) => handleSearchInput(event.target.value)}
                            className={cx(
                                'w-full min-w-0 border-0 bg-transparent text-[13px] text-[var(--color-text-text-primary,#101828)] outline-none placeholder:text-[var(--color-text-text-tertiary,#98a2b3)]',
                                classNames?.searchInput,
                            )}
                            style={styles?.searchInput}
                        />
                        {searchBoxLoading ? (
                            <InlineLoading size={12} />
                        ) : search ? (
                            <button
                                type="button"
                                aria-label="清除搜索"
                                onClick={() => handleSearchInput('')}
                                className="inline-flex cursor-pointer items-center border-0 bg-transparent p-0 text-[var(--color-icon-icon-secondary,#667085)]"
                            >
                                <X size={12} aria-hidden />
                            </button>
                        ) : null}
                    </div>
                </div>
            ) : null}

            <div
                id={listboxId}
                role="listbox"
                aria-multiselectable={multiple || undefined}
                ref={(node) => {
                    internalOptionsRef.current = node;
                    assignRef(optionsRef, node);
                }}
                onScroll={onScrollOptions}
                className={cx('overflow-y-auto p-1', classNames?.options)}
                style={mergeStyles(
                    { maxHeight: toCssSize(maxDropdownHeight) ?? '260px' },
                    styles?.options,
                )}
            >
                {loading && visibleOptions.length === 0 ? (
                    <div className="flex items-center justify-center py-6">
                        <InlineLoading size={16} />
                    </div>
                ) : visibleOptions.length === 0 ? (
                    <div
                        className={cx(
                            'px-3 py-4 text-center text-[13px] text-[var(--color-text-text-tertiary,#98a2b3)]',
                            classNames?.empty,
                        )}
                        style={styles?.empty}
                    >
                        {emptyLabel ?? nothingFound}
                    </div>
                ) : (
                    groupedOptions.map((grp, groupIdx) => (
                        <div
                            key={grp.group ?? `ungrouped-${groupIdx}`}
                            className={classNames?.group}
                            style={styles?.group}
                        >
                            {grp.group !== undefined ? (
                                <div
                                    className={cx(
                                        'px-2.5 pt-2 pb-1 text-[11px] font-medium text-[var(--color-text-text-tertiary,#98a2b3)]',
                                        classNames?.groupLabel,
                                    )}
                                    style={styles?.groupLabel}
                                >
                                    {renderGroup ? renderGroup({ group: grp.group }) : grp.group}
                                </div>
                            ) : null}

                            {grp.items.map((opt) => {
                                flatOptionIndex += 1;
                                const currentFlatIdx = flatOptionIndex;
                                const isChecked = selectedValues.includes(opt.value);
                                const isOptDisabled = Boolean(opt.disabled || optionDisabled?.(opt));
                                const isActive = currentFlatIdx === activeIndex;

                                return (
                                    <div
                                        key={opt.value}
                                        role="option"
                                        aria-selected={isChecked}
                                        aria-disabled={isOptDisabled || undefined}
                                        data-selected={isChecked ? 'true' : undefined}
                                        data-active={isActive ? 'true' : undefined}
                                        onMouseEnter={() => {
                                            if (!isOptDisabled) setActiveIndex(currentFlatIdx);
                                        }}
                                        onClick={() => {
                                            if (isOptDisabled) return;
                                            onSelectValue(opt.value);
                                            if (!multiple) setOpen(false);
                                        }}
                                        className={cx(
                                            'flex cursor-pointer items-center justify-between gap-2 rounded-[6px] transition-colors',
                                            OPTION_SIZE_CLASSES[resolvedOptionSize],
                                            isActive && 'bg-[var(--color-bg-secondary,#f7f8fa)]',
                                            isChecked &&
                                                'bg-[var(--color-layer-active,#ebf6ff)] font-medium text-[var(--color-brand-primary,var(--app-accent,#0068ff))]',
                                            !isChecked &&
                                                !isOptDisabled &&
                                                'hover:bg-[var(--color-bg-secondary,#f7f8fa)]',
                                            isOptDisabled && 'cursor-not-allowed opacity-45',
                                            classNames?.option,
                                        )}
                                        style={styles?.option}
                                    >
                                        {renderOption ? (
                                            <div className="min-w-0 flex-1">
                                                {renderOption({ option: opt, checked: isChecked })}
                                            </div>
                                        ) : (
                                            <>
                                                <span className="min-w-0 flex-1 truncate">{opt.label}</span>
                                                {!noDefaultCheckIcon ? (
                                                    <SelectItemCheckIcon checked={isChecked} />
                                                ) : null}
                                            </>
                                        )}
                                    </div>
                                );
                            })}
                        </div>
                    ))
                )}
                {optionsInnerContent}
            </div>

            {bottomSection}
            {footerSection}
        </RadixPopover.Content>
    );

    return (
        <div
            className={cx('inline-flex w-full flex-col gap-1', classNames?.root, className)}
            style={mergeStyles(styles?.root, style)}
            onKeyDownCapture={onKeyDownCapture}
        >
            {label ? (
                <label
                    htmlFor={id}
                    className="text-[13px] font-medium text-[var(--color-text-text-primary,#101828)]"
                >
                    {label}
                </label>
            ) : null}

            <RadixPopover.Root open={isOpen} onOpenChange={setOpen}>
                <RadixPopover.Anchor asChild>
                    <div className={cx('w-full', classNames?.wrapper)} style={styles?.wrapper}>
                        {renderTriggerContent()}
                    </div>
                </RadixPopover.Anchor>
                {isOpen || keepMounted ? (
                    withinPortal ? (
                        <RadixPopover.Portal>{dropdownBody}</RadixPopover.Portal>
                    ) : (
                        dropdownBody
                    )
                ) : null}
            </RadixPopover.Root>

            {error && typeof error !== 'boolean' ? (
                <div className="text-[12px] text-[var(--color-text-text-error,#f04438)]">{error}</div>
            ) : null}
        </div>
    );
}

/**
 * Public single-value Select primitive compatible with the legacy UI Select API.
 */
export function Select({
    value,
    defaultValue = null,
    onChange,
    allowDeselect = true,
    data,
    ...rest
}: SelectProps) {
    const [uncontrolled, setUncontrolled] = useState<string | null>(defaultValue);
    const isControlled = value !== undefined;
    const currentValue = isControlled ? value : uncontrolled;
    const normalized = useMemo(() => normalizeSelectData(data), [data]);

    const handleSelect = useCallback(
        (next: string) => {
            const resolved = currentValue === next && allowDeselect ? null : next;
            if (!isControlled) setUncontrolled(resolved);
            const matched = resolved ? normalized.find((o) => o.value === resolved) ?? null : null;
            onChange?.(resolved, matched);
        },
        [allowDeselect, currentValue, isControlled, normalized, onChange],
    );

    const handleClear = useCallback(() => {
        if (!isControlled) setUncontrolled(null);
        onChange?.(null, null);
    }, [isControlled, onChange]);

    return (
        <CompatSelectCore
            {...rest}
            data={data}
            multiple={false}
            selectedValues={currentValue ? [currentValue] : []}
            onSelectValue={handleSelect}
            onClearAll={handleClear}
        />
    );
}

/**
 * Public multi-value Select primitive compatible with the legacy UI MultiSelect API.
 */
export function MultiSelect({
    value,
    defaultValue = [],
    onChange,
    maxValues,
    enablePill = true,
    ...rest
}: MultiSelectProps) {
    const [uncontrolled, setUncontrolled] = useState<string[]>(() =>
        normalizeMultiSelectValue(defaultValue),
    );
    const isControlled = value !== undefined;
    const currentValues = useMemo(
        () => normalizeMultiSelectValue(isControlled ? value : uncontrolled),
        [isControlled, uncontrolled, value],
    );

    const handleSelect = useCallback(
        (target: string) => {
            const next = toggleMultiSelectValue(currentValues, target, maxValues);
            if (!isControlled) setUncontrolled(next);
            onChange?.(next);
        },
        [currentValues, isControlled, maxValues, onChange],
    );

    const handleClear = useCallback(() => {
        if (!isControlled) setUncontrolled([]);
        onChange?.([]);
    }, [isControlled, onChange]);

    return (
        <CompatSelectCore
            {...rest}
            multiple
            enablePill={enablePill}
            selectedValues={currentValues}
            onSelectValue={handleSelect}
            onClearAll={handleClear}
        />
    );
}

/**
 * Searchable single-select primitive compatible with the legacy UI SearchSelect API.
 */
export function SearchSelect(props: SearchSelectProps) {
    return <Select withSearchBox searchable {...props} />;
}

/**
 * Searchable multi-select primitive compatible with the legacy UI SearchMultiSelect API.
 */
export function SearchMultiSelect(props: SearchMultiSelectProps) {
    return <MultiSelect withSearchBox searchable {...props} />;
}

function useAsyncSelectOptions({
    loadOptions,
    searchDebounce = 300,
    infiniteScroll = false,
    cacheKey,
    initFetchData,
    data,
    onDataLoaded,
    opened,
    search,
}: {
    loadOptions: AsyncSelectLoadOptions;
    searchDebounce?: number;
    infiniteScroll?: boolean;
    cacheKey?: string;
    initFetchData?: SelectData;
    data?: SelectData;
    onDataLoaded?: (data: SelectOptionItem[]) => void;
    opened: boolean;
    search: string;
}) {
    const controllerRef = useRef(createAsyncSearchController());
    const [fetchedOptions, setFetchedOptions] = useState<NormalizedSelectOption[]>([]);
    const [loading, setLoading] = useState(false);
    const [page, setPage] = useState(1);
    const [hasMore, setHasMore] = useState(false);
    const loadOptionsRef = useRef(loadOptions);
    loadOptionsRef.current = loadOptions;
    const onDataLoadedRef = useRef(onDataLoaded);
    onDataLoadedRef.current = onDataLoaded;

    const runFetch = useCallback(async (targetPage: number, keyword: string, append: boolean) => {
        const token = controllerRef.current.begin();
        setLoading(true);
        try {
            const raw = await loadOptionsRef.current(targetPage, keyword, token.signal);
            if (!token.isCurrent()) return;
            const list = Array.isArray(raw)
                ? normalizeSelectData(raw)
                : normalizeSelectData(raw?.options ?? raw?.data ?? []);
            const nextHasMore = Array.isArray(raw) ? false : Boolean(raw?.hasMore);

            setPage(targetPage);
            setHasMore(nextHasMore);
            setFetchedOptions((prev) => (append ? mergeSelectOptions(prev, list) : list));
            onDataLoadedRef.current?.(list);
        } catch {
            // Ignore aborted or failed async searches; caller can retry by re-typing.
        } finally {
            if (token.isCurrent()) {
                setLoading(false);
            }
        }
    }, []);

    useEffect(() => {
        if (!opened) {
            controllerRef.current.cancel();
            return undefined;
        }
        const delay = searchDebounce > 0 ? searchDebounce : 0;
        const timer = window.setTimeout(() => {
            void runFetch(1, search, false);
        }, delay);
        return () => {
            window.clearTimeout(timer);
        };
    }, [opened, search, searchDebounce, cacheKey, runFetch]);

    useEffect(() => {
        const ctrl = controllerRef.current;
        return () => ctrl.cancel();
    }, []);

    const mergedOptions = useMemo(() => {
        const initial = normalizeSelectData(initFetchData);
        const explicit = normalizeSelectData(data);
        return mergeSelectOptions(mergeSelectOptions(initial, explicit), fetchedOptions);
    }, [data, fetchedOptions, initFetchData]);

    const handleScroll = useCallback(
        (event: UIEvent<HTMLDivElement>) => {
            if (!infiniteScroll || loading || !hasMore) return;
            const target = event.currentTarget;
            const remaining = target.scrollHeight - target.scrollTop - target.clientHeight;
            if (remaining <= 24) {
                void runFetch(page + 1, search, true);
            }
        },
        [hasMore, infiniteScroll, loading, page, runFetch, search],
    );

    return {
        options: mergedOptions,
        loading,
        handleScroll,
    };
}

/**
 * Async searchable single-select with debounce, stale-response dropping, and infinite scroll.
 */
export function AsyncSearchSelect({
    loadOptions,
    searchDebounce = 300,
    infiniteScroll = false,
    cacheKey,
    initFetchData,
    onDataLoaded,
    data,
    dropdownOpened,
    defaultDropdownOpened = false,
    onDropdownOpen,
    onDropdownClose,
    searchValue,
    onSearchChange,
    ...rest
}: AsyncSearchSelectProps) {
    const [internalOpen, setInternalOpen] = useState(defaultDropdownOpened);
    const isOpen = dropdownOpened !== undefined ? dropdownOpened : internalOpen;
    const [internalSearch, setInternalSearch] = useState('');
    const currentSearch = searchValue !== undefined ? searchValue : internalSearch;

    const { options, loading, handleScroll } = useAsyncSelectOptions({
        loadOptions,
        searchDebounce,
        infiniteScroll,
        cacheKey,
        initFetchData,
        data,
        onDataLoaded,
        opened: isOpen,
        search: currentSearch,
    });

    const [uncontrolledValue, setUncontrolledValue] = useState<string | null>(rest.defaultValue ?? null);
    const isControlledValue = rest.value !== undefined;
    const currentValue = isControlledValue ? rest.value ?? null : uncontrolledValue;

    const handleSelect = useCallback(
        (next: string) => {
            const resolved = currentValue === next && (rest.allowDeselect ?? true) ? null : next;
            if (!isControlledValue) setUncontrolledValue(resolved);
            const matched = resolved ? options.find((o) => o.value === resolved) ?? null : null;
            rest.onChange?.(resolved, matched);
        },
        [currentValue, isControlledValue, options, rest],
    );

    const handleClear = useCallback(() => {
        if (!isControlledValue) setUncontrolledValue(null);
        rest.onChange?.(null, null);
    }, [isControlledValue, rest]);

    return (
        <CompatSelectCore
            {...rest}
            data={options}
            multiple={false}
            withSearchBox={rest.withSearchBox ?? true}
            disableInternalSearch
            loading={rest.loading || loading}
            searchBoxLoading={rest.searchBoxLoading || loading}
            searchValue={currentSearch}
            onSearchChange={(next) => {
                if (searchValue === undefined) setInternalSearch(next);
                onSearchChange?.(next);
            }}
            dropdownOpened={isOpen}
            onDropdownOpen={() => {
                if (dropdownOpened === undefined) setInternalOpen(true);
                onDropdownOpen?.();
            }}
            onDropdownClose={() => {
                if (dropdownOpened === undefined) setInternalOpen(false);
                if (searchValue === undefined) setInternalSearch('');
                onDropdownClose?.();
            }}
            selectedValues={currentValue ? [currentValue] : []}
            onSelectValue={handleSelect}
            onClearAll={handleClear}
            onScrollOptions={handleScroll}
        />
    );
}

/**
 * Async searchable multi-select with debounce, stale-response dropping, and infinite scroll.
 */
export function AsyncSearchMultiSelect({
    loadOptions,
    searchDebounce = 300,
    infiniteScroll = false,
    cacheKey,
    initFetchData,
    onDataLoaded,
    data,
    dropdownOpened,
    defaultDropdownOpened = false,
    onDropdownOpen,
    onDropdownClose,
    searchValue,
    onSearchChange,
    maxValues,
    enablePill = true,
    ...rest
}: AsyncSearchMultiSelectProps) {
    const [internalOpen, setInternalOpen] = useState(defaultDropdownOpened);
    const isOpen = dropdownOpened !== undefined ? dropdownOpened : internalOpen;
    const [internalSearch, setInternalSearch] = useState('');
    const currentSearch = searchValue !== undefined ? searchValue : internalSearch;

    const { options, loading, handleScroll } = useAsyncSelectOptions({
        loadOptions,
        searchDebounce,
        infiniteScroll,
        cacheKey,
        initFetchData,
        data,
        onDataLoaded,
        opened: isOpen,
        search: currentSearch,
    });

    const [uncontrolledValues, setUncontrolledValues] = useState<string[]>(() =>
        normalizeMultiSelectValue(rest.defaultValue),
    );
    const isControlledValue = rest.value !== undefined;
    const currentValues = useMemo(
        () => normalizeMultiSelectValue(isControlledValue ? rest.value : uncontrolledValues),
        [isControlledValue, rest.value, uncontrolledValues],
    );

    const handleSelect = useCallback(
        (target: string) => {
            const next = toggleMultiSelectValue(currentValues, target, maxValues);
            if (!isControlledValue) setUncontrolledValues(next);
            rest.onChange?.(next);
        },
        [currentValues, isControlledValue, maxValues, rest],
    );

    const handleClear = useCallback(() => {
        if (!isControlledValue) setUncontrolledValues([]);
        rest.onChange?.([]);
    }, [isControlledValue, rest]);

    return (
        <CompatSelectCore
            {...rest}
            data={options}
            multiple
            enablePill={enablePill}
            withSearchBox={rest.withSearchBox ?? true}
            disableInternalSearch
            loading={rest.loading || loading}
            searchBoxLoading={rest.searchBoxLoading || loading}
            searchValue={currentSearch}
            onSearchChange={(next) => {
                if (searchValue === undefined) setInternalSearch(next);
                onSearchChange?.(next);
            }}
            dropdownOpened={isOpen}
            onDropdownOpen={() => {
                if (dropdownOpened === undefined) setInternalOpen(true);
                onDropdownOpen?.();
            }}
            onDropdownClose={() => {
                if (dropdownOpened === undefined) setInternalOpen(false);
                if (searchValue === undefined) setInternalSearch('');
                onDropdownClose?.();
            }}
            selectedValues={currentValues}
            onSelectValue={handleSelect}
            onClearAll={handleClear}
            onScrollOptions={handleScroll}
        />
    );
}
