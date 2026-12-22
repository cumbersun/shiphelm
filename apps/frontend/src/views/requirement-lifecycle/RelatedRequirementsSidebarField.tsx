import { useContentOverflow } from '@/ui/useContentOverflow';
import { PropertyMultiSelect as GateSearchMultiSelect } from '@/ui/PropertySelect';
import { propertyMenuProps } from '@/ui/propertyPresentation';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { fitRequirementTags } from '@/components/advanced-entity/requirementMultiValueModel';
import { PropertyOverflowPopover } from '@/ui/PropertyOverflowPopover';
import { PropertyOptionCheck } from '@/ui/PropertyIcons';
import { PROPERTY_COUNT_CLASS } from '@/ui/propertyPresentation';
import { PROPERTY_TAG_CLASS } from '@/ui/PropertyTag';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { usePropertyEditFocus } from '@/ui/usePropertyEditFocus';
import { useSearchBoxAutoFocusClass } from '@/ui/SidebarUserSelect';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { useDebounce } from 'ahooks';
import { useLocation, useNavigate } from 'react-router-dom';
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react';
import {
    Checkbox as GateCheckbox,
    SearchSelect as GateSearchSelect,
} from '@gate/gate-ui';
import { PropertyMenuFeedback } from '@/ui/PropertyMenuFeedback';
import { useSearchRequirementsForRelatedQuery } from '@/api/requirementApi';
import {
    buildRelatedRequirementDetailPath,
    isRelatedRequirementSearchOptionVisible,
    mergeRelatedRequirementOptions,
    toRelatedRequirementOption,
} from './relatedRequirementSelectModel';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import {
    SIDEBAR_SELECT_OPTION_CLASS,
    SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
    SidebarFieldEditor,
    SidebarFieldTrigger,
} from './requirementDetailSidebarRowLayout';
import { InlineLoading } from '@/ui';
import { SelectInfiniteScroll } from '@/ui/SelectInfiniteScroll';

const SIDEBAR_FLAT_SELECT_DROPDOWN_PROPS = {
    popoverWidth: 240,
    dropdownPosition: 'bottom-start' as const,
};

const RELATED_REQUIREMENT_PILL_CLASS = `${PROPERTY_TAG_CLASS} property-neutral-tag bg-[var(--color-cmpt-button-soft)] text-[var(--detail-property-text)]`;

function CascaderCheckIcon() { return <PropertyOptionCheck />; }

export interface RelatedRequirementSelectionItem {
    id: string;
    title?: string | null;
    requirementNo?: string | null;
}

export interface RelatedRequirementsSidebarFieldProps {
    selectedRequirements: readonly RelatedRequirementSelectionItem[];
    readOnly?: boolean;
    multiple?: boolean;
    excludeId?: string;
    spaceId?: string;
    onChange?: (ids: string[]) => void | Promise<void>;
    onChangeItems?: (items: RelatedRequirementSelectionItem[]) => void;
    onOpenRequirement?: (requirementId: string) => void;
    /** 必填：行内标签前加红星（与表单其他必填字段一致），校验仍由调用方提交时兜底。 */
    required?: boolean;
    /** 不渲染行内「关联需求」标签（调用方在外层按自己的表单样式放标签） */
    hideLabel?: boolean;
    /** 浮层与字段同宽、左对齐：弹窗表单里字段铺满一行，默认的 1.5 倍宽右对齐会越过弹窗左边界 */
    fitDropdownToField?: boolean;
}

const SidebarSelectNothingFound = PropertyMenuFeedback;

function startSidebarFieldEdit(readOnly: boolean | undefined, start: () => void) {
    if (readOnly) return;
    notifyRequirementDetailEditStart();
    start();
}

export function RelatedRequirementsSidebarField({
    selectedRequirements,
    readOnly,
    multiple = true,
    excludeId,
    spaceId,
    onChange,
    onChangeItems,
    onOpenRequirement,
    required,
    hideLabel,
    fitDropdownToField,
}: RelatedRequirementsSidebarFieldProps) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const searchFocusClass = useSearchBoxAutoFocusClass(editing);
    const [localSaving, setLocalSaving] = useState(false);
    const [saveError, setSaveError] = useState('');
    const fieldLabel = hideLabel
        ? undefined
        : required
            ? <><span className="text-[var(--color-function-error,var(--app-danger))]">*</span> 关联需求</>
            : '关联需求';
    const [searchInput, setSearchInput] = useState('');
    const [optionCache, setOptionCache] = useState<Record<string, string>>({});
    const debouncedSearchInput = useDebounce(searchInput, { wait: 300 });
    const {
        data: searchedRequirements,
        isFetching,
        isError,
        refetch,
        isFetchingNextPage,
        isFetchNextPageError,
        hasNextPage,
        fetchNextPage,
    } = useSearchRequirementsForRelatedQuery(
        debouncedSearchInput,
        { enabled: editing, excludeId, spaceId },
    );
    const searchPending = searchInput.trim() !== debouncedSearchInput.trim();
    const searchedOptions = useMemo(
        () => (searchedRequirements ?? []).map(toRelatedRequirementOption),
        [searchedRequirements],
    );
    const selected = useMemo(
        () => selectedRequirements.map(toRelatedRequirementOption),
        [selectedRequirements],
    );
    const [draft, setDraft] = useState<string[]>([]);
    const draftRef = useRef<string[]>([]);
    const editorRef = useRef<HTMLDivElement>(null);
    const savingRef = useRef(false);

    // 弹窗表单里（fitDropdownToField）浮层与字段同宽、左对齐：按选择器本身量宽，默认的 480px 右对齐会越过弹窗左边界
    const [dropdownWidth, setDropdownWidth] = useState<number | undefined>(undefined);
    useLayoutEffect(() => {
        if (!editing || !fitDropdownToField) return undefined;
        const row = editorRef.current;
        if (!row) return undefined;
        const node = row.querySelector<HTMLElement>('[data-editing] > *') ?? row;
        const updateWidth = () => {
            const width = node.getBoundingClientRect().width;
            if (width > 0) setDropdownWidth(Math.round(width));
        };
        updateWidth();
        const observer = new ResizeObserver(updateWidth);
        observer.observe(node);
        return () => observer.disconnect();
    }, [editing, fitDropdownToField]);

    useEffect(() => {
        const nextEntries = [...selected, ...searchedOptions];
        if (nextEntries.length === 0) return;
        setOptionCache((previous) => {
            let changed = false;
            const next = { ...previous };
            for (const option of nextEntries) {
                if (next[option.value] !== option.label) {
                    next[option.value] = option.label;
                    changed = true;
                }
            }
            return changed ? next : previous;
        });
    }, [searchedOptions, selected]);

    const options = useMemo(
        () => mergeRelatedRequirementOptions(
            draft.map((id) => ({
                value: id,
                label: optionCache[id] ?? selected.find((item) => item.value === id)?.label ?? id,
            })),
            searchedOptions,
        ),
        [draft, optionCache, searchedOptions, selected],
    );

    const cancel = () => {
        if (savingRef.current) return;
        setEditing(false); setSearchInput(''); setSaveError('');
    };

    const commit = async (nextDraft = draftRef.current) => {
        if (readOnly || savingRef.current) return;
        const normalized = [...new Set(nextDraft.map((id) => String(id).trim()).filter(Boolean))];
        const next = multiple ? normalized : normalized.slice(-1);
        const current = selected.map((item) => item.value).sort();
        const nextSorted = [...next].sort();
        if (current.length === nextSorted.length && current.every((id, index) => id === nextSorted[index])) {
            setEditing(false);
            setSearchInput('');
            return;
        }
        savingRef.current = true;
        setLocalSaving(true); setSaveError('');
        setEditing(false); setSearchInput('');
        try {
            const selectedItems = next.map((id) => {
                const option = options.find((item) => item.value === id);
                return { id, title: option?.label ?? selected.find((item) => item.value === id)?.label ?? null };
            });
            await onChange?.(next);
            onChangeItems?.(selectedItems);
        } catch {
            setSaveError('保存失败，请重试');
        } finally {
            savingRef.current = false;
            setLocalSaving(false);
        }
    };

    const dismiss = () => { if (multiple) void commit(); else cancel(); };
    useRequirementDetailEditReset(() => { if (editing) dismiss(); });

    useEffect(() => {
        if (readOnly) setEditing(false);
    }, [readOnly]);

    useEffect(() => {
        if (!editing && !savingRef.current && !saveError) {
            const next = selected.map((item) => item.value);
            setDraft(next);
            draftRef.current = next;
        }
    }, [editing, selected, localSaving, saveError]);

    const renderTarget = ({ onClick, dropdownOpened }: { onClick: (event?: ReactMouseEvent<HTMLElement>) => void; dropdownOpened?: boolean }) => (
        <button
            type="button"
            className="flex h-[30px] w-full max-w-full min-w-0 cursor-pointer items-center overflow-hidden rounded-full bg-transparent px-1 text-left"
            aria-expanded={Boolean(dropdownOpened)}
            aria-label={draft.length > 0 ? '编辑关联需求' : '添加关联需求'}
            onClick={onClick}
        >
            {draft.length > 0 ? (
                <RelatedRequirementPillList
                    items={draft.map((id) => ({
                        value: id,
                        label: optionCache[id] ?? options.find((item) => item.value === id)?.label ?? id,
                    }))}
                    collapseOverflow={multiple}
                    previewDisabled
                    interactive={false}
                    onOpenRequirement={onOpenRequirement}
                />
            ) : (
                <RelatedRequirementEmptyHint readOnly={readOnly} />
            )}
        </button>
    );

    if (editing) {
        const editorClassNames = {
            dropdown: `${SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS} ${searchFocusClass}`,
            input: '!min-h-[30px] !rounded-full !border-0 !bg-transparent !px-1 !text-[13px]',
            option: SIDEBAR_SELECT_OPTION_CLASS,
        };
        const nothingFound = (
            <SidebarSelectNothingFound
                loading={isFetching}
                error={isError}
                onRetry={() => { void refetch(); }}
                label="无匹配结果"
            />
        );
        const sharedProps = {
            ...SIDEBAR_FLAT_SELECT_DROPDOWN_PROPS,
            ...propertyMenuProps('requirement'),
            ...(fitDropdownToField && dropdownWidth ? { popoverWidth: dropdownWidth } : {}),
            dropdownPosition: (fitDropdownToField ? 'bottom-start' : 'bottom-end') as 'bottom-start' | 'bottom-end',
            size: 'xs' as const,
            data: isError ? [] : options,
            dropdownOpened: editing,
            disabled: localSaving,
            withSearchBox: true,
            triggerSearchBoxFocus: true,
            searchPlaceholder: '搜索需求名称或编号',
            searchBoxLoading: (isFetching && !isFetchingNextPage) || searchPending,
            nothingFound,
            optionsInnerContent: (
                <SelectInfiniteScroll enabled={editing && !searchPending} hasMore={hasNextPage} loading={isFetching} onLoadMore={fetchNextPage}>
                    {isFetchingNextPage ? (
                        <div role="status" aria-label="正在加载更多需求" className="flex justify-center px-3 py-2"><InlineLoading /></div>
                    ) : isFetchNextPageError ? (
                        <button type="button" aria-label="重试加载更多需求" className="w-full border-0 bg-transparent px-3 py-2 text-[12px] text-[var(--color-text-text-secondary)]" onClick={() => { void fetchNextPage(); }}>加载失败，点击重试</button>
                    ) : null}
                </SelectInfiniteScroll>
            ),
            maxDropdownHeight: 260,
            withinPortal: true,
            zIndex: 1600,
            className: 'h-[30px] w-full min-w-0 max-w-full',
            classNames: editorClassNames,
            filter: (search: string, option: string | { value?: string; label?: string }) => isRelatedRequirementSearchOptionVisible(search, option),
            onSearchChange: setSearchInput,
            onDropdownClose: dismiss,
            targetComponent: renderTarget,
        };

        return (
            <SidebarFieldEditor onCancel={dismiss} ref={editorRef} label={fieldLabel} innerClassName="overflow-hidden [&>div]:!w-full [&>div]:!min-w-0 [&>div]:!max-w-full">
                {multiple ? (
                    <GateSearchMultiSelect
                        {...sharedProps}
                        value={draft}
                        noDefaultIcon
                        noDefaultCheckIcon
                        onChange={(ids: string[]) => {
                            const next = ids.map((id) => String(id).trim()).filter(Boolean);
                            draftRef.current = next;
                            setDraft(next);
                        }}
                        renderOption={({ option, checked }) => {
                            const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                            return (
                                <span className="flex w-full min-w-0 items-center gap-2">
                                    <CascaderOptionLabel lines={2} text={optionLabel} zIndex={1700}>{optionLabel}</CascaderOptionLabel>
                                    <GateCheckbox checked={Boolean(checked)} readOnly tabIndex={-1} size={16} className="pointer-events-none ml-auto shrink-0" />
                                </span>
                            );
                        }}
                    />
                ) : (
                    <GateSearchSelect
                        {...sharedProps}
                        value={draft[0] ?? null}
                        allowDeselect
                        noDefaultIcon
                        noDefaultCheckIcon
                        onChange={(id: string | null) => {
                            const next = id ? [String(id).trim()] : [];
                            draftRef.current = next;
                            setDraft(next);
                            void commit(next);
                        }}
                        renderOption={({ option, checked }) => {
                            const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                            return (
                                <span className="flex w-full min-w-0 items-center gap-2">
                                    <CascaderOptionLabel lines={2} text={optionLabel} zIndex={1700}>{optionLabel}</CascaderOptionLabel>
                                    {checked ? <span className="inline-flex shrink-0 items-center text-[var(--color-text-text-primary,#303236)]" aria-hidden><CascaderCheckIcon /></span> : null}
                                </span>
                            );
                        }}
                    />
                )}
            </SidebarFieldEditor>
        );
    }

    return (
        <>
            <SidebarFieldTrigger buttonRef={triggerRef}
                label={fieldLabel}
                readOnly={readOnly || localSaving}
                innerClassName="overflow-hidden"
                aria-label={selected.length > 0 ? '编辑关联需求' : '添加关联需求'}
                onClick={() => {
                    startSidebarFieldEdit(readOnly || savingRef.current, () => {
                        if (!saveError) {
                            const next = selected.map((item) => item.value);
                            draftRef.current = next;
                            setDraft(next);
                        }
                        setEditing(true);
                    });
                }}
            >
                {selected.length > 0 ? (
                    <RelatedRequirementPillList items={selected} collapseOverflow={multiple} interactive={false} onOpenRequirement={onOpenRequirement} />
                ) : (
                    <RelatedRequirementEmptyHint readOnly={readOnly} />
                )}
            </SidebarFieldTrigger>
            <PropertySelectionFeedback saving={localSaving} error={saveError} onRetry={() => void commit()} />
        </>
    );
}

function RelatedRequirementEmptyHint({ readOnly }: { readOnly?: boolean }) {
    return <PropertyEmptyValue field="关联需求" readOnly={readOnly} />;
}

function RelatedRequirementPillList({
    items,
    interactive = true,
    collapseOverflow,
    previewDisabled = false,
    onOpenRequirement,
}: {
    items: Array<{ value: string; label: string }>;
    interactive?: boolean;
    collapseOverflow?: boolean;
    previewDisabled?: boolean;
    onOpenRequirement?: (requirementId: string) => void;
}) {
    const navigate = useNavigate();
    const location = useLocation();
    const containerRef = useRef<HTMLSpanElement>(null);
    const measureRef = useRef<HTMLSpanElement>(null);
    const [visibleCount, setVisibleCount] = useState(items.length ? 1 : 0);

    const openRelatedRequirement = (requirementId: string) => {
        if (onOpenRequirement) {
            onOpenRequirement(requirementId);
            return;
        }
        navigate(buildRelatedRequirementDetailPath(requirementId, location.pathname, location.search));
    };

    useLayoutEffect(() => {
        if (!collapseOverflow) {
            setVisibleCount(items.length);
            return undefined;
        }
        if (items.length === 0) {
            setVisibleCount(0);
            return undefined;
        }

        const container = containerRef.current;
        const measure = measureRef.current;
        if (!container || !measure) return undefined;

        const calculate = () => {
            const containerWidth = container.clientWidth;
            const pills = Array.from(measure.querySelectorAll<HTMLElement>('[data-measure-related-pill]'));
            const plus = measure.querySelector<HTMLElement>('[data-measure-related-plus]');
            setVisibleCount(fitRequirementTags(
                pills.map(pill => pill.offsetWidth),
                containerWidth,
                () => plus?.offsetWidth ?? 28,
            ));
        };

        calculate();
        const observer = new ResizeObserver(calculate);
        observer.observe(container);
        return () => observer.disconnect();
    }, [collapseOverflow, items]);

    const visibleItems = items.slice(0, visibleCount);
    const hiddenCount = items.length - visibleCount;
    const textOverflow = useContentOverflow(containerRef, visibleItems);

    return (
        <PropertyOverflowPopover disabled={previewDisabled || (!hiddenCount && !textOverflow)} passive label={`关联需求 · ${items.length}`} className="w-full" content={
                    <div role="list" aria-label="全部关联需求" className="flex max-h-[240px] flex-col gap-2 overflow-y-auto px-3 pb-3 pt-1">
                        {items.map(item => <span role="listitem" key={item.value}>
                            <button type="button" className="w-full cursor-pointer rounded-md border-0 bg-transparent px-2 py-1 text-left text-[12px] leading-5 hover:bg-[var(--color-cmpt-button-soft)]" onClick={event => { event.stopPropagation(); openRelatedRequirement(item.value); }}>
                                <span className="break-words [overflow-wrap:anywhere]">{item.label}</span>
                            </button>
                        </span>)}
                    </div>
        }>
        <span ref={containerRef} className="relative flex w-full max-w-full min-w-0 flex-1 flex-nowrap items-center gap-1 overflow-hidden">
            {visibleItems.map((item) => (
                <RelatedRequirementDisplayPill
                    key={item.value}
                    item={item}
                    interactive={interactive}
                    onOpen={openRelatedRequirement}
                />
            ))}
            {hiddenCount > 0 ? (
                <span className={`${RELATED_REQUIREMENT_PILL_CLASS} ${PROPERTY_COUNT_CLASS} shrink-0 whitespace-nowrap`}>+{hiddenCount}</span>
            ) : null}
            {collapseOverflow && <span
                ref={measureRef}
                className="pointer-events-none invisible absolute left-0 top-0 flex h-0 flex-nowrap items-center gap-1 overflow-hidden"
                aria-hidden
            >
                {items.map((item) => (
                    <span
                        key={item.value}
                        data-measure-related-pill
                        className={`${RELATED_REQUIREMENT_PILL_CLASS} max-w-[176px] whitespace-nowrap`}
                    >
                        {item.label}
                    </span>
                ))}
                <span data-measure-related-plus className={`${RELATED_REQUIREMENT_PILL_CLASS} ${PROPERTY_COUNT_CLASS} whitespace-nowrap`}>
                    +{items.length}
                </span>
            </span>}
        </span>
        </PropertyOverflowPopover>
    );
}

function RelatedRequirementDisplayPill({
    item,
    interactive,
    onOpen,
}: {
    item: { value: string; label: string };
    interactive?: boolean;
    onOpen: (requirementId: string) => void;
}) {
    return (
        <span
            role={interactive ? 'link' : undefined}
            tabIndex={interactive ? 0 : undefined}
            className={`${RELATED_REQUIREMENT_PILL_CLASS} min-w-0 max-w-[176px] shrink ${interactive ? 'cursor-pointer hover:text-[var(--color-text-text-primary,#070808)]' : ''}`}
            onMouseDown={interactive ? (event) => {
                event.preventDefault();
                event.stopPropagation();
                onOpen(item.value);
            } : undefined}
            onClick={interactive ? (event) => {
                event.preventDefault();
                event.stopPropagation();
            } : undefined}
            onKeyDown={interactive ? (event) => {
                if (event.key !== 'Enter' && event.key !== ' ') return;
                event.preventDefault();
                event.stopPropagation();
                onOpen(item.value);
            } : undefined}
        >
            <span className="min-w-0 truncate">{item.label}</span>
        </span>
    );
}
