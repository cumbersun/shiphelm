import { propertyMenuProps } from '@/ui/propertyPresentation';
import { PropertyTag } from '@/ui/PropertyTag';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { usePropertyEditFocus } from '@/ui/usePropertyEditFocus';
import { useSearchBoxAutoFocusClass } from '@/ui/SidebarUserSelect';
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { ProjectAddIcon } from '@/views/project-space/detail-sidebar/icons';
import {
    SearchMultiSelect as GateSearchMultiSelect,
    Tooltip,
} from '@gate/gate-ui';
import { useReplaceWorkItemTagsMutation, useVisibleTagsQuery, type WorkItemTagEntity } from '@/api/tagApi';
import { Tag } from '@/ui';
import type { WorkItemTag } from '@/types/tag';
import {
    MAX_CUSTOM_TAGS_PER_ITEM,
    countCustomTags,
    findTagByName,
    getTagNameValidationError,
    normalizeTagDisplayName,
    shouldShowTagAddButton,
} from './workItemTagModel';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { PropertyOptionCheck } from '@/ui/PropertyIcons';
import { PROPERTY_SEARCH_CLASS, PROPERTY_OPTION_CLASS } from '@/ui/propertyPresentation';
import { IconPlus } from '@/ui/icons';
import './workItemTagField.css';
import { EmptyState } from '@/ui/EmptyState';

interface TagPickerTargetProps {
    onClick: (event?: unknown) => void;
    dropdownOpened?: boolean;
    disabled?: boolean;
}

function TagPickerTarget({ onClick, dropdownOpened, disabled, compact }: TagPickerTargetProps & { compact?: boolean }) {
    return (
        <Tooltip label="添加标签">
            <button
                type="button"
                aria-label="添加标签"
                aria-expanded={Boolean(dropdownOpened)}
                disabled={disabled}
                onClick={onClick}
                className={`${compact ? 'size-6' : 'size-4'} inline-flex shrink-0 items-center justify-center rounded-full border-0 bg-[var(--color-cmpt-button-soft,#f5f6f7)] p-0 text-[14px] text-[var(--color-icon-icon-secondary,#484b51)] transition-colors hover:bg-[var(--color-cmpt-button-soft-hover,#ebecef)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-brand-brand,#2354e6)] disabled:cursor-not-allowed disabled:opacity-50 cursor-pointer`}
            >
                <span className="inline-flex size-3 items-center justify-center [&>svg]:size-3" aria-hidden><ProjectAddIcon /></span>
            </button>
        </Tooltip>
    );
}

const CREATE_TAG_OPTION = '__create_work_item_tag__';

export function WorkItemTagField({
    entity,
    id,
    spaceId,
    tags,
    readOnly = false,
    disabledTagCodes = [],
    compact = false,
    onSuccess,
    onSaveNames,
    disabled = false,
    onDraftSaveStateChange,
}: {
    entity: WorkItemTagEntity;
    id: string;
    spaceId: string;
    tags?: WorkItemTag[];
    readOnly?: boolean;
    disabledTagCodes?: string[];
    compact?: boolean;
    onSuccess?: () => void;
    /** Project and create adapters retain their existing persistence/local-form callback. */
    onSaveNames?: (names: string[]) => void | Promise<void>;
    disabled?: boolean;
    onDraftSaveStateChange?: (state: { saving: boolean; error: boolean }) => void;
}) {
    const [localTags, setLocalTags] = useState<WorkItemTag[]>(tags ?? []);
    const [searchValue, setSearchValue] = useState('');
    const [dropdownOpened, setDropdownOpened] = useState(false);
    const [openingTags, setOpeningTags] = useState<WorkItemTag[]>([]);
    const triggerRef = usePropertyEditFocus<HTMLDivElement>(dropdownOpened);
    const optionsRef = useRef<HTMLDivElement>(null);
    const fieldRef = useRef<HTMLDivElement>(null);
    const [multiline, setMultiline] = useState(false);
    useEffect(() => {
        if (!compact || !fieldRef.current) return;
        const field = fieldRef.current;
        const update = () => setMultiline(field.getBoundingClientRect().height > 32);
        update();
        const observer = new ResizeObserver(update);
        observer.observe(field);
        return () => observer.disconnect();
    }, [compact]);
    const searchFocusClass = useSearchBoxAutoFocusClass(dropdownOpened);
    const [saveError, setSaveError] = useState('');
    const savingRef = useRef(false);
    const failedSaveRef = useRef<{ tags: WorkItemTag[]; names?: string[] } | null>(null);
    const [searchSessionKey, setSearchSessionKey] = useState(0);
    const dropdownOpenedRef = useRef(false);
    const draftTagsRef = useRef<WorkItemTag[]>(tags ?? []);
    const baselineTagsRef = useRef<WorkItemTag[]>(tags ?? []);
    const candidatesQuery = useVisibleTagsQuery(spaceId);
    const replaceTags = useReplaceWorkItemTagsMutation({ entity, id, spaceId });

    const [callbackSaving, setCallbackSaving] = useState(false);
    const busy = replaceTags.isPending || callbackSaving || disabled;
    useEffect(() => {
        onDraftSaveStateChange?.({ saving: replaceTags.isPending || callbackSaving, error: Boolean(saveError) });
    }, [replaceTags.isPending, callbackSaving, saveError, onDraftSaveStateChange]);

    useEffect(() => {
        if (dropdownOpenedRef.current || savingRef.current || saveError) return;
        const nextTags = tags ?? [];
        setLocalTags(nextTags);
        draftTagsRef.current = nextTags;
        baselineTagsRef.current = nextTags;
    }, [tags]);

    const candidates = useMemo(() => {
        const byId = new Map<string, WorkItemTag>();
        for (const tag of candidatesQuery.data ?? []) byId.set(tag.id, tag);
        if (dropdownOpened) {
            for (const tag of openingTags) byId.set(tag.id, tag);
        }
        for (const tag of localTags) byId.set(tag.id, tag);
        return [...byId.values()].sort((left, right) => {
            if (left.kind !== right.kind) return left.kind === 'SYSTEM' ? -1 : 1;
            return left.name.localeCompare(right.name, 'zh-CN');
        });
    }, [candidatesQuery.data, localTags, dropdownOpened, openingTags]);

    const candidateById = useMemo(
        () => new Map(candidates.map((tag) => [tag.id, tag])),
        [candidates],
    );
    const selectedIds = useMemo(() => localTags.map((tag) => tag.id), [localTags]);
    const selectedIdSet = useMemo(() => new Set(selectedIds), [selectedIds]);
    // Keep section membership stable until the next opening; checked state remains live.
    const openingSelectedIdSet = useMemo(() => new Set(openingTags.map(tag => tag.id)), [openingTags]);
    const customCount = countCustomTags(localTags);
    const normalizedSearchValue = normalizeTagDisplayName(searchValue);
    const exactMatch = findTagByName(candidates, normalizedSearchValue);
    const validationError = normalizedSearchValue ? getTagNameValidationError(normalizedSearchValue) : null;
    const customLimitReached = customCount >= MAX_CUSTOM_TAGS_PER_ITEM;
    const canCreateFromSearch = Boolean(normalizedSearchValue)
        && !validationError
        && !exactMatch
        && !customLimitReached
        && !busy;
    const showAddButton = !readOnly
        && Boolean(spaceId.trim())
        && (localTags.length > 0 || shouldShowTagAddButton({
            tags: localTags,
            candidates,
            candidatesLoading: candidatesQuery.isLoading || candidatesQuery.isError,
        }));

    const persist = async (
        nextTags: WorkItemTag[],
        namesOverride?: string[],
    ) => {
        if (busy || savingRef.current) return false;
        savingRef.current = true;
        setSaveError('');
        setCallbackSaving(Boolean(onSaveNames));
        failedSaveRef.current = null;
        setLocalTags(nextTags);
        draftTagsRef.current = nextTags;
        try {
            const names = namesOverride ?? nextTags.map((tag) => tag.name);
            let savedTags = nextTags;
            if (onSaveNames) await onSaveNames(names);
            else savedTags = (await replaceTags.mutateAsync(names)).tags ?? [];
            setLocalTags(savedTags);
            draftTagsRef.current = savedTags;
            baselineTagsRef.current = savedTags;
            onSuccess?.();
            return true;
        } catch {
            failedSaveRef.current = { tags: nextTags, names: namesOverride };
            setSaveError('保存失败，请重试');
            return false;
        } finally { savingRef.current = false; setCallbackSaving(false); }
    };

    const handleSelectionChange = (nextIds: string[]) => {
        if (savingRef.current || busy || readOnly) return;
        if (nextIds.includes(CREATE_TAG_OPTION)) {
            if (!canCreateFromSearch) return;
            const pendingTag = { id: `draft:${normalizedSearchValue}`, name: normalizedSearchValue, kind: 'CUSTOM' } as WorkItemTag;
            const next = [...draftTagsRef.current, pendingTag];
            draftTagsRef.current = next;
            setLocalTags(next);
            setSearchValue('');
            setSearchSessionKey(current => current + 1);
            return;
        }
        const nextTags = nextIds
            .map((tagId) => candidateById.get(tagId))
            .filter((tag): tag is WorkItemTag => Boolean(tag));
        setLocalTags(nextTags);
        draftTagsRef.current = nextTags;
    };

    const commitDraft = async (createName?: string) => {
        if (savingRef.current || busy || readOnly) return;
        const nextTags = draftTagsRef.current;
        const names = nextTags.map((tag) => tag.name);
        if (createName) names.push(createName);

        const baselineNames = baselineTagsRef.current.map((tag) => tag.name).sort();
        const nextNames = [...names].sort();
        const changed = baselineNames.length !== nextNames.length
            || baselineNames.some((name, index) => name !== nextNames[index]);
        if (!changed) { closePicker(); return; }

        setLocalTags(nextTags);
        draftTagsRef.current = nextTags;
        closePicker();
        await persist(nextTags, names);
    };

    const openPicker = () => {
        if (dropdownOpenedRef.current || savingRef.current || busy || readOnly) return;
        setOpeningTags(localTags);
        if (!saveError) { baselineTagsRef.current = localTags; draftTagsRef.current = localTags; }
        dropdownOpenedRef.current = true;
        setDropdownOpened(true);
        setSearchValue('');
    };

    const closePicker = () => {
        setDropdownOpened(false); dropdownOpenedRef.current = false;
        setSearchValue(''); setSaveError('');
        setSearchSessionKey(current => current + 1);
    };
    const handleDropdownClose = () => {
        if (savingRef.current) return;
        if (dropdownOpenedRef.current) void commitDraft();
    };

    const handleSearchChange = (value: string) => {
        setSearchValue(value);
    };

    const handleSearchKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (!dropdownOpened || event.nativeEvent.isComposing || event.keyCode === 229) return;
        if (event.key === 'Escape') {
            event.preventDefault(); event.stopPropagation(); handleDropdownClose(); return;
        }
        const target = event.target as HTMLElement;
        const isSearch = target instanceof HTMLInputElement;
        const option = target.closest<HTMLElement>('[role="option"]');
        if (!isSearch && (!option || !optionsRef.current?.contains(option))) return;
        const options = Array.from(optionsRef.current?.querySelectorAll<HTMLElement>('[role="option"]') ?? [])
            .filter(item => !item.hasAttribute('data-combobox-disabled') && item.getAttribute('aria-disabled') !== 'true' && !item.hasAttribute('disabled'));
        const index = option ? options.indexOf(option) : -1;
        if (event.key === 'ArrowDown' || event.key === 'ArrowUp' || (!isSearch && (event.key === 'Home' || event.key === 'End'))) {
            event.preventDefault(); event.stopPropagation();
            const nextIndex = event.key === 'Home' ? 0 : event.key === 'End' ? options.length - 1
                : index < 0 ? (event.key === 'ArrowDown' ? 0 : options.length - 1)
                : Math.max(0, Math.min(options.length - 1, index + (event.key === 'ArrowDown' ? 1 : -1)));
            const next = options[nextIndex];
            if (next) { next.tabIndex = -1; next.focus(); next.scrollIntoView?.({ block: 'nearest' }); }
        } else if (event.key === 'Enter' || (!isSearch && event.key === ' ')) {
            event.preventDefault(); event.stopPropagation();
            // Enter in the search box never creates a tag or submits the outer form.
            if (option && options.includes(option)) {
                option.click();
                requestAnimationFrame(() => { if (option.isConnected) option.focus(); });
            }
        }
    };

    const tagValues = useMemo(() => localTags.map(tag => ({ id: tag.id, label: tag.name })), [localTags]);
    const renderValueTag = (value: { id: string; label: string }, full: boolean) => (
        <PropertyTag key={value.id} variant="category" tone={candidateById.get(value.id)?.kind === 'SYSTEM' ? 'cyan' : 'slate'}
            className={`requirement-multi-tag${full ? ' requirement-multi-tag-full' : ''}`}>
            {full ? value.label : <CascaderOptionLabel disabled={dropdownOpened} zIndex={1700} text={value.label}>{value.label}</CascaderOptionLabel>}
        </PropertyTag>
    );

    const matchingCandidates = candidates.filter(tag => tag.name.toLowerCase().includes(searchValue.trim().toLowerCase()));
    const selectedCandidates = matchingCandidates.filter(tag => openingSelectedIdSet.has(tag.id));
    const unselectedCandidates = matchingCandidates.filter(tag => !openingSelectedIdSet.has(tag.id));
    const sectionStart = selectedCandidates.length > 0
        ? unselectedCandidates[0]?.id ?? (canCreateFromSearch ? CREATE_TAG_OPTION : undefined)
        : undefined;

    const emptyLabel = candidatesQuery.isError
        ? '标签加载失败'
        : validationError
            ? validationError
            : customLimitReached && normalizedSearchValue
                ? `自定义标签最多 ${MAX_CUSTOM_TAGS_PER_ITEM} 个`
                : normalizedSearchValue
                    ? '未找到匹配标签'
                    : '暂无标签';

    return (
        <div ref={fieldRef} data-multiline={multiline || undefined} className={`work-item-tag-field flex w-full flex-wrap items-center gap-1 px-0 ${compact ? 'min-h-[28px] py-0.5' : 'min-h-7 py-1'}`}>
            {!compact && localTags.map((tag) => (
                <Tag
                    key={tag.id}
                    variant="category"
                    tone={tag.kind === 'SYSTEM' ? 'cyan' : 'slate'}
                    className={`!max-w-full !gap-1 !rounded-full !py-0 ${compact ? '!h-6 !px-2 !text-[12px]' : '!h-7 !px-2.5 !text-[13px]'}`}
                >
                    <span className="block max-w-[176px] truncate" title={tag.name}>{tag.name}</span>
                </Tag>
            ))}

            {(showAddButton || (compact && !readOnly && Boolean(spaceId.trim()))) ? (
                <div className={compact ? "work-item-tag-picker flex min-w-0 w-full flex-1" : "inline-flex"} onKeyDownCapture={handleSearchKeyDown}>
                    <GateSearchMultiSelect
                        key={searchSessionKey}
                        optionsRef={optionsRef}
                        value={selectedIds}
                        disabled={busy}
                        data={[...[...candidates.filter(tag => openingSelectedIdSet.has(tag.id)), ...candidates.filter(tag => !openingSelectedIdSet.has(tag.id))].map((tag) => ({
                            value: tag.id,
                            label: tag.name,
                            disabled: busy || (
                                tag.kind === 'SYSTEM'
                                && Boolean(tag.code)
                                && disabledTagCodes.includes(tag.code ?? '')
                            ) || (
                                tag.kind === 'CUSTOM'
                                && !selectedIdSet.has(tag.id)
                                && customLimitReached
                            ),
                        })), ...(canCreateFromSearch ? [{ value: CREATE_TAG_OPTION, label: `创建「${normalizedSearchValue}」` }] : [])]}
                        filter={(query, option) => typeof option === 'string' ? option.toLowerCase().includes(query.trim().toLowerCase()) : option.value === CREATE_TAG_OPTION || Boolean(option.label?.toLowerCase().includes(query.trim().toLowerCase()))}
                        targetComponent={(props: TagPickerTargetProps) => compact ? (
                            <div ref={triggerRef} role="button" tabIndex={readOnly || busy ? -1 : 0} aria-label="编辑标签" aria-expanded={dropdownOpened} aria-disabled={readOnly || busy}
                                onKeyDown={event => { if (event.target !== event.currentTarget || event.nativeEvent.isComposing) return; if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); event.currentTarget.click(); } }}
                                onClickCapture={event => { if (!event.currentTarget.contains(event.target as Node) || readOnly || busy || savingRef.current) return; if (dropdownOpened) handleDropdownClose(); else openPicker(); }}
                                className="work-item-tag-value-trigger flex min-h-6 h-auto w-full min-w-0 cursor-pointer items-center gap-1 overflow-hidden rounded-full border-0 bg-transparent px-2 text-left hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-secondary)]">
                                <RequirementMultiValueCell compact preview rows="all" previewDisabled={dropdownOpened} label="标签" values={tagValues} renderTag={renderValueTag} />
                            </div>
                        ) : <TagPickerTarget {...props} compact={compact} />}
                        dropdownOpened={dropdownOpened}
                        onDropdownOpen={openPicker}
                        onDropdownClose={handleDropdownClose}
                        onChange={handleSelectionChange}
                        withSearchBox
                        withCloseButton={false}
                        searchPlaceholder="搜索/添加标签"
                        triggerSearchBoxFocus
                        onSearchChange={handleSearchChange}
                        searchBoxLoading={candidatesQuery.isFetching}
                        dropdownSize="sm"
                        noDefaultIcon
                        noDefaultCheckIcon
                        maxDropdownHeight={254}
                        {...propertyMenuProps('tag')}
                        dropdownPosition="bottom-end"
                        withinPortal
                        zIndex={1600}
                        nothingFound={(
                            <EmptyState variant="compact" label={emptyLabel} className="justify-center px-2 py-3" />
                        )}
                        renderOption={({ option, checked }) => {
                            const value = typeof option === 'string' ? option : option.value;
                            if (value === CREATE_TAG_OPTION) return <span data-tag-section-start={value === sectionStart || undefined} className="flex w-full min-w-0 items-center gap-2">
                                <IconPlus size={14} stroke={1.5} aria-hidden className="shrink-0" />
                                <CascaderOptionLabel zIndex={1700} text={`创建「${normalizedSearchValue}」`}>创建「{normalizedSearchValue}」</CascaderOptionLabel>
                            </span>;
                            const tag = candidateById.get(value);
                            if (!tag) return null;
                            return (
                                <span data-tag-section-start={value === sectionStart || undefined} className="flex w-full min-w-0 items-center gap-2">
                                    <CascaderOptionLabel zIndex={1700} text={tag.name} className="text-[13px] font-normal leading-[18px]">{tag.name}</CascaderOptionLabel>
                                    <PropertyOptionCheck checked={checked} />
                                </span>
                            );
                        }}
                        classNames={{
                            dropdown: `work-item-tag-dropdown ${PROPERTY_SEARCH_CLASS} ${searchFocusClass} [--gui-select-dropdown-mah:254px] [--gui-select-dropdown-pt:7px] [--gui-select-dropdown-pb:7px] [--gui-select-dropdown-r:8px] [--gui-select-dropdown-shadow:0px_4px_14px_0px_rgba(0,0,0,0.08)] [--gui-select-dropdown-border:1px_solid_var(--color-line-divider-strong,#f2f3f4)] [--gui-select-dropdown-px:7px] [--gui-select-item-fz:12px] [--gui-select-item-mih:24px] [--gui-select-item-px:8px] [--gui-select-item-py:4px]`,
                            option: `${PROPERTY_OPTION_CLASS} !h-8 !rounded-[6px]`,
                        }}
                    />
                </div>
            ) : compact && readOnly ? <span className="flex min-w-0 w-full px-2"><RequirementMultiValueCell compact rows="all" label="标签" emptyLabel="未设置标签" values={tagValues} renderTag={renderValueTag} /></span> : null}
            {!dropdownOpened && <PropertySelectionFeedback saving={busy} error={saveError} onRetry={() => { const failed = failedSaveRef.current; if (failed && !readOnly) void persist(failed.tags, failed.names); }} />}
        </div>
    );
}
