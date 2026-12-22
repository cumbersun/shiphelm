import { ProjectStakeholderActions } from './ProjectStakeholderActions';
import { RequirementReviewAiIcon } from '@/views/requirement-lifecycle/RequirementReviewAiIcon';
/**
 * @file src/views/project-space/project-manage/detail/tabs/ProjectMembersPanel.tsx
 * @module project-space/project-manage/detail
 * @description 项目对接人及关注人管理。
 * @owner miquel-fe
 */
import {
    useCallback,
    useEffect,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
} from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { Avatar as GateAvatar, Button as GateButton, Checkbox as GateCheckbox, Input as GateInput, HoverCard, Tooltip as GateTooltip, showNotification } from '@gate/gate-ui';
import { IconPlus } from '@/ui/icons';
import { collectProjectMemberRoleUserIds } from '@/api/projectMemberModel';
import {
    usePatchProjectMemberMutation,
    useProjectMembersQuery,
} from '@/api/requirementApi';
import { getBusinessTreeCascaderOptions, useBusinessTreeQuery } from '@/api/parentBusinessApi';
import type { CollaborationCandidates, ProjectCollaborationRole } from '@/api/projectCollaborationApi';
import { applyProjectStakeholders, collaborationRoleIdentity, getAvailableCollaborationBusinesses, getCollaborationRolePeople, sortCollaborationBusinessOptions, sortCollaborationRoles, useCollaborationCandidates, useProjectCollaboration, useProjectCollaborationMutation } from '@/api/projectCollaborationApi';
import {
    buildProjectManagerAddableRoles,
    buildProjectManagerParticipantRoles,
    getProjectDetailParticipantRoleLabel,
    isProjectDetailParticipantRoleRemovable,
} from '../../projectRoleCatalog';
import {
    PopupMenu,
    Dialog,
    SectionCollapseChevron,
    PROJECT_MEMBER_PICKER_CLASS_NAMES,
    PROJECT_MEMBER_PICKER_POPOVER_WIDTH,
    SidebarUserMultiSelect,
    SidebarUserOptionCheck,
    SidebarUserOptionRow,
    SidebarUserSelect,
} from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { DeleteConfirm } from '@/ui/DeleteConfirm';
import { pickAddedUserIds, useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { normalizeProjectMemberType } from '../ProjectDetailDrawerModel';
import { DetailSectionTitle } from '../components/detailUi';
import { ProjectCoreMemberEditor } from '../sidebar/ProjectCoreMemberEditor';
import type { ProjectDetailMemberRole } from '@/api/requirementApi';
import { useProjectUserOptions } from '../hooks/useProjectUserOptions';

type UserOption = { value: string; label: string; avatarUrl?: string; aiSuggested?: boolean };
const MEMBER_PILL_GAP = 4;

export function buildProjectMemberPickerOptions({
    selectedIds,
    options,
    searchOptions,
}: {
    selectedIds: string[];
    options: UserOption[];
    searchOptions?: UserOption[];
}) {
    const selectedSet = new Set(selectedIds);
    const optionById = new Map(options.map((option) => [option.value, option]));
    const selectedOptions = [...selectedSet].map(
        (userId) => optionById.get(userId) ?? { value: userId, label: userId },
    );
    if (searchOptions !== undefined) {
        const searchResultIds = new Set(searchOptions.map((option) => option.value));
        return {
            dataOptions: [
                ...searchOptions,
                ...selectedOptions.filter((option) => !searchResultIds.has(option.value)),
            ],
            visibleOptionIds: searchOptions.map((option) => option.value),
        };
    }
    const unselectedOptions = options.filter((option) => !selectedSet.has(option.value));

    return {
        dataOptions: [...selectedOptions, ...unselectedOptions],
        visibleOptionIds: [...selectedOptions, ...unselectedOptions].map((option) => option.value),
    };
}

function RoleDeleteIcon() {
    return (
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
            <path d="M8.59831 10.6667H7.39779V6.66667H8.59831V10.6667Z" fill="currentColor" />
            <path fillRule="evenodd" clipRule="evenodd" d="M13.998 4.06641V5.26693H12.265V13.3333C12.265 13.6647 11.9961 13.9336 11.6647 13.9336H4.33138C4.00001 13.9336 3.73112 13.6647 3.73112 13.3333V5.26693H1.99805V4.06641H13.998ZM4.93164 12.7331H11.0645V5.26693H4.93164V12.7331Z" fill="currentColor" />
            <path d="M10.6647 3.26693H5.33138V2.06641H10.6647V3.26693Z" fill="currentColor" />
        </svg>
    );
}

function memberDisplayName(user: { userId: string; username?: string; userKey?: string }) {
    return user.username || user.userKey || user.userId;
}

function MemberRemoveIcon({ size = 14 }: { size?: number }) {
    return (
        <svg width={size} height={size} viewBox="0 0 12 12" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
            <path d="M6.00391 5.36621L9.396 1.97412L10.0327 2.61084L6.64063 6.00293L10.0327 9.39502L9.396 10.0317L6.00391 6.63965L2.6084 10.0352L1.97168 9.39893L5.36719 6.00293L1.97168 2.60742L2.6084 1.9707L6.00391 5.36621Z" fill="currentColor" />
        </svg>
    );
}

export function CollaborationRoleLabel({ label, onRemove }: { label: string; onRemove?: () => void }) {
    const [confirmOpen, setConfirmOpen] = useState(false);
    const removeButton = onRemove ? (
        <GateButton type="text" size="xs" className="!h-4 !w-4 !min-w-4 shrink-0 !p-0 !text-inherit hover:!text-[var(--color-text-text-primary,var(--app-text))]" aria-label={`删除角色 ${label}`} onClick={collaborationRoleIdentity(label) === 'PMO' ? () => setConfirmOpen(true) : onRemove}>
            <MemberRemoveIcon size={10} />
        </GateButton>
    ) : null;
    return (
        <span className="ml-2 inline-flex h-4 shrink-0 items-center rounded bg-white pl-1 text-[10px] font-medium leading-none text-[var(--app-text-muted)]">
            {label}
            {removeButton ?? <span className="w-1" />}
            {onRemove && collaborationRoleIdentity(label) === 'PMO' ? <DeleteConfirm open={confirmOpen} onOpenChange={setConfirmOpen}><DeleteConfirm.Content title="删除 PMO 角色" description="手动删除 PMO 后，当前协作业务线的角色需要由项目 PMO 或超管配置。" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} onConfirm={() => { setConfirmOpen(false); onRemove(); }} /></DeleteConfirm> : null}
        </span>
    );
}

function CollaborationAddButtonContent({ label }: { label: string }) {
    return <>＋ {label} <SectionCollapseChevron up={false} /></>;
}

export const collaborationRoleMenuContentStyle = {
    maxHeight: 'min(320px, var(--radix-popover-content-available-height))',
    overflowY: 'auto',
    overscrollBehavior: 'contain',
} as const;

export function CollaborationBusinessConfirmButton({ onConfirm }: { onConfirm: () => Promise<void> }) {
    const [submitting, setSubmitting] = useState(false);
    const submittingRef = useRef(false);
    const submit = async () => {
        if (submittingRef.current) return;
        submittingRef.current = true;
        setSubmitting(true);
        try {
            await onConfirm();
        } catch {
            // The save operation displays its own error message.
        } finally {
            submittingRef.current = false;
            setSubmitting(false);
        }
    };
    return <GateButton type="secondary" loading={submitting} disabled={submitting} onClick={() => void submit()} styles={{ root: { background: '#2f3b52', color: '#fff', borderColor: '#2f3b52' } }}>确认</GateButton>;
}

function SuggestedMemberIcon() {
    return <span role="img" aria-label="AI 建议" title="AI 建议" className="inline-flex shrink-0"><RequirementReviewAiIcon /></span>;
}

function MemberPill({ option, onRemove, readOnly = false, allowNameTruncate = false }: { option: UserOption; onRemove?: () => void; readOnly?: boolean; allowNameTruncate?: boolean }) {
    return (
        <span className={`inline-flex h-6 ${allowNameTruncate ? 'min-w-0 shrink max-w-full' : 'max-w-[208px] shrink-0'} items-center gap-1 rounded-full border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] py-0.5 pl-1 pr-2 text-[13px] text-[var(--color-text-text-primary,var(--app-text))]`}>
            <GateAvatar size={16} src={option.avatarUrl || null} name={option.label} rounded autoContrast className="shrink-0" />
            <span title={option.label} className="min-w-0 truncate max-w-[208px]">{option.label}</span>
            {option.aiSuggested && <SuggestedMemberIcon />}
            {!readOnly && onRemove ? (
                <button
                    type="button"
                    className="inline-flex size-5 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[20px] leading-none text-[var(--color-text-text-tertiary,var(--app-text-muted))] hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
                    aria-label={`移除 ${option.label}`}
                    onMouseDown={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                    }}
                    onClick={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                        onRemove();
                    }}
                >
                    <MemberRemoveIcon />
                </button>
            ) : null}
        </span>
    );
}

export function OverflowMemberPills({
    selectedIds,
    optionById,
    onChange,
    readOnly = false,
    hoverCardDisabled = false,
    allowNameTruncate = false,
}: {
    selectedIds: string[];
    optionById: Map<string, UserOption>;
    onChange?: (ids: string[]) => void;
    readOnly?: boolean;
    hoverCardDisabled?: boolean;
    allowNameTruncate?: boolean;
}) {
    const viewportRef = useRef<HTMLSpanElement>(null);
    const measureRef = useRef<HTMLSpanElement>(null);
    const [visibleCount, setVisibleCount] = useState(selectedIds.length);

    const getOption = useCallback(
        (userId: string) => optionById.get(userId) ?? { value: userId, label: userId },
        [optionById],
    );

    const recalculate = useCallback(() => {
        if (allowNameTruncate) {
            setVisibleCount(Math.min(selectedIds.length, 1));
            return;
        }
        const viewport = viewportRef.current;
        const measure = measureRef.current;
        if (!viewport || !measure) return;

        const availableWidth = viewport.clientWidth;
        const pillWidths = Array.from(measure.children).map((child) => (child as HTMLElement).offsetWidth);
        const totalWidth = pillWidths.reduce((sum, width) => sum + width, 0)
            + Math.max(0, pillWidths.length - 1) * MEMBER_PILL_GAP;
        if (totalWidth <= availableWidth) {
            setVisibleCount(selectedIds.length);
            return;
        }

        let nextVisibleCount = 0;
        for (let count = selectedIds.length - 1; count >= 0; count -= 1) {
            const hiddenCount = selectedIds.length - count;
            const counterWidth = 24 + String(hiddenCount).length * 7;
            const visibleWidth = pillWidths.slice(0, count).reduce((sum, width) => sum + width, 0);
            const gapsWidth = count > 0 ? count * MEMBER_PILL_GAP : 0;
            if (visibleWidth + gapsWidth + counterWidth <= availableWidth) {
                nextVisibleCount = count;
                break;
            }
        }
        setVisibleCount(nextVisibleCount);
    }, [allowNameTruncate, optionById, selectedIds]);

    useLayoutEffect(() => {
        recalculate();
        const viewport = viewportRef.current;
        if (!viewport) return undefined;
        const observer = new ResizeObserver(recalculate);
        observer.observe(viewport);
        return () => observer.disconnect();
    }, [recalculate]);

    const safeVisibleCount = Math.min(visibleCount, selectedIds.length);
    const hiddenCount = selectedIds.length - safeVisibleCount;
    const hiddenOptions = selectedIds.slice(safeVisibleCount).map(getOption);

    return (
        <span ref={viewportRef} className="relative flex min-w-0 flex-1 items-center gap-1 overflow-hidden">
            {selectedIds.slice(0, visibleCount).map((userId) => (
                <MemberPill
                    key={userId}
                    option={getOption(userId)}
                    allowNameTruncate={allowNameTruncate}
                    readOnly={readOnly}
                    onRemove={readOnly || !onChange ? undefined : () => onChange(selectedIds.filter((id) => id !== userId))}
                />
            ))}
            {hiddenCount > 0 ? (
                <HoverCard
                    position="bottom-start"
                    withinPortal
                    zIndex={1600}
                    disabled={hoverCardDisabled}
                    enterDelay={100}
                    leaveDelay={100}
                    multiline
                    label={(
                        <span className="flex min-w-[160px] flex-col gap-1.5 py-1">
                            {hiddenOptions.map((option) => (
                                <span key={option.value} className="flex h-6 items-center gap-1.5 px-1">
                                    <GateAvatar size={18} src={option.avatarUrl || null} name={option.label} rounded autoContrast className="shrink-0" />
                                    <span className="min-w-0 truncate text-[12px]">{option.label}</span>
                                    {option.aiSuggested && <SuggestedMemberIcon />}
                                </span>
                            ))}
                        </span>
                    )}
                    styles={{
                        tooltip: {
                            background: 'var(--color-bg-primary, var(--app-surface))',
                            color: 'var(--color-text-text-primary, var(--app-text))',
                            border: '1px solid var(--color-line-border-subtle, var(--app-border))',
                            borderRadius: 8,
                            boxShadow: '0 8px 24px rgb(0 0 0 / 12%)',
                            padding: 8,
                        },
                    }}
                >
                    <span
                        className="inline-flex h-6 min-w-6 shrink-0 items-center justify-center rounded-full border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-2 text-[12px] font-medium text-[var(--color-text-text-primary,var(--app-text))]"
                        aria-label={`查看其余 ${hiddenCount} 位成员`}
                    >
                        +{hiddenCount}
                    </span>
                </HoverCard>
            ) : null}
            <span ref={measureRef} aria-hidden className="invisible absolute left-0 top-0 flex w-max items-center gap-1 pointer-events-none">
                {selectedIds.map((userId) => {
                    const option = getOption(userId);
                    return (
                        <span key={userId} className="inline-flex h-6 max-w-[208px] items-center gap-1 rounded-full border border-solid px-1.5 text-[13px]">
                            <span className="size-5 shrink-0" />
                            <span className="min-w-0 truncate">{option.label}</span>
                            {option.aiSuggested && <RequirementReviewAiIcon />}
                            <span className="size-4 shrink-0" />
                        </span>
                    );
                })}
            </span>
        </span>
    );
}

export function PeoplePicker({
    ariaLabel,
    selectedIds: savedSelectedIds,
    options,
    searchOptions,
    loading,
    onSearch,
    onChange,
    addActionLabel,
    targetPrefix,
    targetClassName,
    placeholder = '请选择',
    readOnly = false,
    selectionMode = 'multi',
    commitOnClose = false,
    singleSelection = false,
    standardPresentation = false,
}: {
    ariaLabel: string;
    selectedIds: string[];
    options: UserOption[];
    searchOptions?: UserOption[];
    loading: boolean;
    onSearch: (keyword: string) => void;
    onChange: (ids: string[]) => void;
    addActionLabel?: string;
    targetPrefix?: ReactNode;
    targetClassName?: string;
    placeholder?: string;
    readOnly?: boolean;
    selectionMode?: 'multi' | 'toggle';
    commitOnClose?: boolean;
    singleSelection?: boolean;
    standardPresentation?: boolean;
}) {
    const [draftIds, setDraftIds] = useState(savedSelectedIds);
    const draftIdsRef = useRef(savedSelectedIds);
    const draftBaselineRef = useRef(savedSelectedIds);
    const draftOpenRef = useRef(false);
    const savedIdsKey = savedSelectedIds.join('\u0000');
    useLayoutEffect(() => {
        if (!commitOnClose || draftOpenRef.current) return;
        setDraftIds(savedSelectedIds);
        draftIdsRef.current = savedSelectedIds;
    }, [savedIdsKey, commitOnClose]);
    const selectedIds = commitOnClose ? draftIds : savedSelectedIds;
    const selectContainerRef = useRef<HTMLDivElement>(null);
    const previousSelectedCountRef = useRef(selectedIds.length);
    const [dropdownOpened, setDropdownOpened] = useState(false);
    const [searchResetToken, setSearchResetToken] = useState(0);
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const pickerOptions = useMemo(() => {
        const built = buildProjectMemberPickerOptions({ selectedIds, options, searchOptions });
        const searching = searchOptions !== undefined;
        const ordered = orderOptions(built.dataOptions, { selectedIds, searching });
        const visibleIds = new Set(built.visibleOptionIds);
        return {
            dataOptions: ordered,
            visibleOptionIds: ordered
                .filter((option) => !searching || visibleIds.has(option.value))
                .map((option) => option.value),
        };
    }, [options, orderOptions, searchOptions, selectedIds]);
    const visibleOptionIds = useMemo(
        () => new Set(pickerOptions.visibleOptionIds),
        [pickerOptions.visibleOptionIds],
    );
    const optionById = useMemo(
        () => new Map([...options, ...pickerOptions.dataOptions].map((option) => [option.value, option])),
        [options, pickerOptions.dataOptions],
    );
    const [toggleDraft, setToggleDraft] = useState<string[]>(selectedIds);
    const [toggleDropdownOpened, setToggleDropdownOpened] = useState(false);
    const toggleDraftRef = useRef<string[]>(selectedIds);
    const keepToggleDropdownOpenRef = useRef(false);
    const selectedIdsKey = selectedIds.join('\u0000');

    useLayoutEffect(() => {
        if (selectionMode !== 'toggle') return;
        setToggleDraft(selectedIds);
        toggleDraftRef.current = selectedIds;
    }, [selectedIdsKey, selectionMode]);

    useEffect(() => {
        previousSelectedCountRef.current = selectedIds.length;
    }, [selectedIds]);

    useEffect(() => {
        if (searchResetToken === 0) return;
        const searchInput = selectContainerRef.current?.querySelector<HTMLInputElement>('input');
        searchInput?.focus();
    }, [searchResetToken]);

    const handleChange = useCallback((ids: string[]) => {
        if (singleSelection && ids.length > 1) {
            ids = [ids.find((id) => !selectedIds.includes(id)) ?? ids[ids.length - 1]];
        }
        if (commitOnClose && draftOpenRef.current) {
            draftIdsRef.current = ids;
            setDraftIds(ids);
            return;
        }
        const addedMember = ids.length > previousSelectedCountRef.current;
        previousSelectedCountRef.current = ids.length;
        rememberPicks(pickAddedUserIds(selectedIds, ids), [...optionById.values()]);
        onChange(ids);
        if (addedMember) {
            onSearch('');
            setSearchResetToken((token) => token + 1);
            setDropdownOpened(true);
        }
    }, [commitOnClose, onChange, onSearch, optionById, rememberPicks, selectedIds, singleSelection]);

    const handleDropdownClose = useCallback(() => {
        if (commitOnClose && draftOpenRef.current) {
            draftOpenRef.current = false;
            const before = new Set(draftBaselineRef.current);
            const after = new Set(draftIdsRef.current);
            if (before.size !== after.size || [...before].some((id) => !after.has(id))) {
                rememberPicks(pickAddedUserIds(draftBaselineRef.current, draftIdsRef.current), [...optionById.values()]);
                onChange(draftIdsRef.current);
            }
        }
        setDropdownOpened(false);
        onSearch('');
    }, [commitOnClose, onChange, onSearch, optionById, rememberPicks]);

    if (readOnly) {
        return (
            <div className={`${addActionLabel ? 'inline-flex h-8 w-auto px-4' : `flex h-8 w-full min-w-0 px-2 ${targetClassName ?? ''}`} items-center`}>
                {selectedIds.length > 0 ? (
                    <>
                        {targetPrefix}
                        <OverflowMemberPills selectedIds={selectedIds} optionById={optionById} readOnly allowNameTruncate={commitOnClose && !standardPresentation} />
                    </>
                ) : (
                    <>
                        {targetPrefix}
                        <span className="min-w-0 truncate whitespace-nowrap text-[13px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{placeholder}</span>
                    </>
                )}
            </div>
        );
    }
    if (selectionMode === 'toggle') {
        const commitToggleDraft = () => {
            const current = [...toggleDraftRef.current].sort();
            const baseline = [...selectedIds].sort();
            const changed = current.length !== baseline.length
                || current.some((id, index) => id !== baseline[index]);
            if (changed) {
                rememberPicks(pickAddedUserIds(selectedIds, toggleDraftRef.current), [...optionById.values()]);
                onChange(toggleDraftRef.current);
            }
            onSearch('');
        };

        return (
            <SidebarUserSelect
                key={selectedIdsKey}
                appearance="mirror"
                value={null}
                data={pickerOptions.dataOptions.map(({ value, label }) => ({ value, label }))}
                searchPlaceholder="搜索关注人"
                emptyLabel="暂无匹配关注人"
                dropdownOpened={toggleDropdownOpened}
                popoverWidth={300}
                dropdownPosition="bottom-start"
                loading={loading}
                searchBoxLoading={loading}
                placeholder=""
                className="h-full w-full cursor-pointer [&_*]:cursor-pointer"
                noDefaultCheckIcon
                filter={(_, option) => visibleOptionIds.has(typeof option === 'string' ? option : option.value)}
                classNames={PROJECT_MEMBER_PICKER_CLASS_NAMES}
                onSearchChange={onSearch}
                onChange={(value: string | null) => {
                    const userId = String(value ?? '').trim();
                    if (!userId) return;
                    keepToggleDropdownOpenRef.current = true;
                    const currentDraft = toggleDraftRef.current;
                    const nextDraft = currentDraft.includes(userId)
                        ? currentDraft.filter((id) => id !== userId)
                        : [...currentDraft, userId];
                    setToggleDraft(nextDraft);
                    toggleDraftRef.current = nextDraft;
                    setToggleDropdownOpened(true);
                }}
                onDropdownOpen={() => setToggleDropdownOpened(true)}
                onDropdownClose={() => {
                    if (keepToggleDropdownOpenRef.current) {
                        keepToggleDropdownOpenRef.current = false;
                        window.setTimeout(() => setToggleDropdownOpened(true), 0);
                        return;
                    }
                    setToggleDropdownOpened(false);
                    commitToggleDraft();
                }}
                renderOption={({ option }) => {
                    const value = typeof option === 'string' ? option : option.value;
                    const matched = optionById.get(value);
                    const label = matched?.label ?? (typeof option === 'string' ? option : option.label) ?? value;
                    const selected = toggleDraft.includes(value);
                    return (
                        <SidebarUserOptionRow
                            avatarUrl={matched?.avatarUrl}
                            label={label}
                            trailing={(
                                <GateCheckbox
                                    size={16}
                                    checked={selected}
                                    readOnly
                                    className="pointer-events-none ml-auto shrink-0"
                                />
                            )}
                        />
                    );
                }}
                targetComponent={({ onClick, dropdownOpened }) => (
                    <button
                        type="button"
                        aria-label={ariaLabel}
                        aria-expanded={Boolean(dropdownOpened)}
                        className={`${addActionLabel ? 'inline-flex h-8 w-auto rounded-full px-4' : `flex h-8 w-full min-w-0 rounded-[4px] px-2 ${targetClassName ?? ''}`} flex-nowrap items-center gap-1 overflow-hidden border-0 text-left transition-colors ${
                            dropdownOpened
                                ? 'bg-[var(--color-cmpt-button-soft,#f5f6f7)]'
                                : addActionLabel
                                    ? 'bg-[var(--color-cmpt-button-soft,#f5f6f7)] hover:bg-[var(--color-cmpt-button-soft-active,#dfe0e2)]'
                                    : 'bg-transparent hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]'
                        }`}
                        onClick={onClick}
                    >
                        {addActionLabel ? (
                            <span className="inline-flex items-center gap-2 text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                                <IconPlus size={14} stroke={1.5} aria-hidden /> {addActionLabel} <SectionCollapseChevron up={false} />
                            </span>
                    ) : selectedIds.length > 0 ? (
                        <>
                            {targetPrefix}
                            <OverflowMemberPills selectedIds={selectedIds} optionById={optionById} onChange={onChange} hoverCardDisabled={Boolean(dropdownOpened)} />
                        </>
                        ) : (
                            <>
                                {targetPrefix}
                                <span className="min-w-0 truncate whitespace-nowrap text-[13px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{placeholder}</span>
                            </>
                        )}
                    </button>
                )}
            />
        );
    }
    return (
        <div ref={selectContainerRef} className="min-w-0 flex-1">
        <SidebarUserMultiSelect
            key={searchResetToken}
            value={selectedIds}
            data={pickerOptions.dataOptions.map(({ value, label }) => ({ value, label }))}
            withSearchBox
            searchPlaceholder="搜索人员"
            disableInternalSearch={false}
            filter={(_, option) => visibleOptionIds.has(typeof option === 'string' ? option : option.value)}
            emptyLabel="暂无匹配人员"
            searchBoxLoading={loading}
            popoverWidth={PROJECT_MEMBER_PICKER_POPOVER_WIDTH}
            popoverMaxWidth="calc(100vw - 32px)"
            dropdownPosition="bottom-start"
            classNames={PROJECT_MEMBER_PICKER_CLASS_NAMES}
            dropdownOpened={dropdownOpened}
            onDropdownOpen={() => {
                if (commitOnClose && !draftOpenRef.current) {
                    draftBaselineRef.current = savedSelectedIds;
                    draftIdsRef.current = savedSelectedIds;
                    setDraftIds(savedSelectedIds);
                    draftOpenRef.current = true;
                }
                setDropdownOpened(true);
            }}
            onDropdownClose={handleDropdownClose}
            onSearchChange={onSearch}
            onChange={handleChange}
            renderOption={({ option, checked }) => {
                const value = typeof option === 'string' ? option : option.value;
                const matched = optionById.get(value);
                const label = matched?.label ?? (typeof option === 'string' ? option : option.label) ?? value;
                return (
                    <SidebarUserOptionRow
                        avatarUrl={matched?.avatarUrl}
                        label={label}
                        trailing={commitOnClose && !standardPresentation ? <GateCheckbox size={16} checked={checked} readOnly tabIndex={-1} className="pointer-events-none ml-auto shrink-0" /> : <SidebarUserOptionCheck checked={checked} />}
                    />
                );
            }}
            targetComponent={({ onClick, dropdownOpened }) => (
                <button
                    type="button"
                    aria-label={ariaLabel}
                    aria-expanded={Boolean(dropdownOpened)}
                        className={`${addActionLabel ? 'inline-flex h-8 w-auto rounded-full px-4' : `flex h-8 w-full min-w-0 rounded-[4px] px-2 ${targetClassName ?? ''}`} flex-nowrap items-center gap-1 overflow-hidden border-0 text-left transition-colors ${
                            dropdownOpened
                                ? 'bg-[var(--color-cmpt-button-soft,#f5f6f7)]'
                                : addActionLabel
                                    ? 'bg-[var(--color-cmpt-button-soft,#f5f6f7)] hover:bg-[var(--color-cmpt-button-soft-active,#dfe0e2)]'
                                    : 'bg-transparent hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]'
                        }`}
                    onClick={onClick}
                >
                    {addActionLabel ? (
                        <span className="inline-flex items-center gap-2 text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                            <IconPlus size={14} stroke={1.5} aria-hidden /> {addActionLabel} <SectionCollapseChevron up={false} />
                        </span>
                    ) : selectedIds.length > 0 ? (
                        <>
                            {targetPrefix}
                            <OverflowMemberPills selectedIds={selectedIds} optionById={optionById} onChange={commitOnClose && draftOpenRef.current ? handleChange : onChange} hoverCardDisabled={Boolean(dropdownOpened)} allowNameTruncate={commitOnClose && !standardPresentation} />
                        </>
                    ) : (
                        <>
                            {targetPrefix}
                            <span className="min-w-0 truncate whitespace-nowrap text-[13px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{placeholder}</span>
                        </>
                    )}
                </button>
            )}
        />
        </div>
    );
}

export function ProjectMembersPanel({
    projectId,
    spaceId,
    active,
    canEditMembers = false,
    canManageRoles = false,
    canEditCoreMembers = false,
    detailMembers,
}: {
    projectId: string;
    spaceId?: string;
    active: boolean;
    canEditMembers?: boolean;
    canManageRoles?: boolean;
    canEditCoreMembers?: boolean;
    detailMembers?: ProjectDetailMemberRole[];
}) {
    const { data } = useProjectMembersQuery(projectId, undefined, { enabled: active });
    const patchMember = usePatchProjectMemberMutation(projectId);
    const collaboration = useProjectCollaboration(projectId, active);
    const changeCollaboration = useProjectCollaborationMutation(projectId);
    const collaborationLines = collaboration.data?.businesses ?? [];
    const collaborationCandidates = useCollaborationCandidates(projectId, collaborationLines, active);
    const collaborationBusinessIds = collaborationLines.map((line) => line.businessId);
    const users = useProjectUserOptions(active);
    const businesses = useBusinessTreeQuery(spaceId, { enabled: active && Boolean(spaceId) });
    const businessOptions = useMemo(
        () => getBusinessTreeCascaderOptions(businesses.data?.list ?? []),
        [businesses.data?.list],
    );
    // members 接口会返回人员已清空但角色实例仍存在的空分组。
    const memberRoles = useMemo(
        () => data?.members ?? [],
        [data?.members],
    );
    const visibleRoles = useMemo(
        () => buildProjectManagerParticipantRoles(
            memberRoles
                .filter((member) => normalizeProjectMemberType(member.memberType) === 'PARTICIPANT')
                .map((member) => member.roleKey),
        ),
        [memberRoles],
    );
    const [contactsCollapsed, setContactsCollapsed] = useState(false);
    const [watchersCollapsed, setWatchersCollapsed] = useState(false);
    const [reviewFooter, setReviewFooter] = useState<HTMLDivElement | null>(null);
    const [rolePreview, setRolePreview] = useState<{ projectId: string; additions: Record<string, ProjectCollaborationRole[]> }>();
    const pendingAdditions: Record<string, ProjectCollaborationRole[]> = {};
    if (rolePreview?.projectId === projectId) {
        for (const { businessId, canEdit, roles } of collaborationLines) {
            if (!canEdit) continue;
            for (const role of rolePreview.additions[businessId] ?? []) {
                const saved = roles.find((item) => collaborationRoleIdentity(item.roleKey) === collaborationRoleIdentity(role.roleKey));
                const users = role.users.filter((id) => !saved?.users.includes(id));
                if (!saved || users.length > 0) (pendingAdditions[businessId] ??= []).push({ ...role, users });
            }
        }
    }
    const queryCache = useQueryClient();
    const acceptRoles = useMutation({
        mutationFn: ({ id, businessId, role }: { id: string; businessId: string; role: ProjectCollaborationRole }) =>
            applyProjectStakeholders(id, [{ businessId, name: '', existingOnly: true, roles: [{ roleKey: role.roleKey, users: role.users }] }]),
        onSuccess: async (_, { id, businessId, role }) => {
            setRolePreview((current) => current?.projectId === id ? {
                ...current,
                additions: { ...current.additions, [businessId]: (current.additions[businessId] ?? []).filter((item) => item.roleKey !== role.roleKey) },
            } : current);
            await queryCache.invalidateQueries({ queryKey: ['project-collaboration', id] });
        },
        onError: () => showNotification({ type: 'error', message: '采纳协作角色失败，请刷新后重试' }),
    });
    const [businessDialogOpen, setBusinessDialogOpen] = useState(false);
    const [businessDraft, setBusinessDraft] = useState<string[]>(collaborationBusinessIds);
    const [businessKeyword, setBusinessKeyword] = useState('');
    const [collaborationKeyword, setCollaborationKeyword] = useState('');

    const fetchedMemberOptions = useMemo<UserOption[]>(
        () => users.options.map((option) => ({
            value: String(option.value),
            label: String(option.label),
            avatarUrl: option.avatarUrl || undefined,
        })),
        [users.options],
    );
    const memberOptions = useMemo(() => {
        const options = new Map<string, UserOption>();
        fetchedMemberOptions.forEach((option) => options.set(option.value, option));
        for (const group of memberRoles) {
            const memberType = normalizeProjectMemberType(group.memberType);
            if (memberType !== 'PARTICIPANT' && memberType !== 'WATCHER') continue;
            const groupUsers = group.user ? [group.user] : group.users ?? [];
            for (const user of groupUsers) {
                const userId = String(user.userId ?? '').trim();
                if (!userId) continue;
                options.set(userId, {
                    value: userId,
                    label: memberDisplayName(user),
                    avatarUrl: user.avatarUrl || undefined,
                });
            }
        }
        for (const line of collaborationLines) {
            for (const role of line.roles) {
                for (const user of role.userDetails ?? []) {
                    options.set(user.userId, { value: user.userId, label: user.name || user.userId, avatarUrl: user.avatarUrl });
                }
            }
        }
        return [...options.values()];
    }, [fetchedMemberOptions, memberRoles, collaborationLines]);

    const participantIds = (roleKey: string) => collectProjectMemberRoleUserIds(memberRoles, 'PARTICIPANT', roleKey);
    const watcherIds = collectProjectMemberRoleUserIds(memberRoles, 'WATCHER');
    const memberOptionById = useMemo(
        () => new Map(memberOptions.map((option) => [option.value, option])),
        [memberOptions],
    );

    const saveMembers = async (memberType: 'PARTICIPANT' | 'WATCHER', ids: string[], roleKey?: string) => {
        try {
            await patchMember.mutateAsync({ memberType, roleKey, users: ids, action: 'replace' });
        } catch {
            showNotification({ type: 'error', message: '成员更新失败，请重试' });
        }
    };

    const addRole = async (roleKey: string) => {
        try {
            await patchMember.mutateAsync({ memberType: 'PARTICIPANT', roleKey, users: [], action: 'replace' });
        } catch {
            showNotification({ type: 'error', message: '角色新增失败，请重试' });
        }
    };

    const removeRole = async (roleKey: string) => {
        try {
            await patchMember.mutateAsync({ memberType: 'PARTICIPANT', roleKey, users: [], action: 'delete' });
            showNotification({ type: 'success', message: '角色已删除' });
        } catch {
            showNotification({ type: 'error', message: '角色删除失败，请重试' });
        }
    };

    const addableRoles = buildProjectManagerAddableRoles(visibleRoles);

    const collaborationBusinessLabel = (businessId: string) => {
        const currentName = collaboration.data?.availableBusinesses?.find((option) => option.id === businessId)?.name
            ?? businessOptions.flatMap((space) => space.children ?? []).find((option) => option.value === businessId)?.label;
        if (currentName) return currentName;
        const snapshot = collaborationLines.find((line) => line.businessId === businessId)?.businessNameSnapshot;
        return snapshot ? `${snapshot}（已停用）` : businessId;
    };


    const saveCollaborationBusinesses = async (ids?: string[]) => {
        if (!collaboration.data?.canManageBusinesses) return;
        try {
            const next = ids ?? [];
            for (const businessId of next.filter((id) => !collaborationBusinessIds.includes(id))) await changeCollaboration.mutateAsync({ action: 'add', businessId });
        } catch {
            showNotification({ type: 'error', message: '协作业务线更新失败，请重试' });
            throw new Error('collaboration update failed');
        }
    };

    const changeCollaborationRole = async (businessId: string, roleKey: string, users: string[], remove = false) => {
        try {
            await changeCollaboration.mutateAsync({ action: remove ? 'delete-role' : 'role', businessId, roleKey, users });
        } catch {
            showNotification({ type: 'error', message: '协作成员更新失败，请重试' });
        }
    };

    const renderCollaborationLine = ({
        businessId, label, roles, canEdit, query, onRemove, onRoleChange, draftCandidates, isSuggestion = false,
    }: {
        businessId: string;
        label: string;
        roles: ProjectCollaborationRole[];
        canEdit: boolean;
        query?: typeof collaborationCandidates[number];
        draftCandidates?: CollaborationCandidates;
        onRemove?: () => void;
        onRoleChange: (roleKey: string, users: string[], remove?: boolean) => void;
        isSuggestion?: boolean;
    }) => {
        const additions = isSuggestion ? [] : pendingAdditions[businessId] ?? [];
        const byRole = new Map(additions.map((role) => [collaborationRoleIdentity(role.roleKey), role]));
        const savedKeys = new Set(roles.map((role) => collaborationRoleIdentity(role.roleKey)));
        const displayedRoles = [...roles, ...additions.filter((role) => !savedKeys.has(collaborationRoleIdentity(role.roleKey)))
            .map(({ roleKey }) => ({ roleKey, users: [], userDetails: [] }))];
        return (
            <div key={businessId} className="grid grid-cols-[152px_minmax(0,1fr)] items-start gap-x-6">
                <span className="flex min-h-8 min-w-0 items-center gap-2 text-[13px] font-medium">
                    <span className="min-w-0 break-all">{label}</span>
                    {onRemove ? <GateButton type="text" size="xs" className="ml-auto !h-5 !w-5 !min-w-5 shrink-0 !p-0 text-[var(--color-text-text-tertiary,var(--app-text-muted))]" aria-label={`移除协作业务线 ${label}`} onClick={onRemove}><MemberRemoveIcon /></GateButton> : null}
                </span>
                <div className="flex min-w-0 flex-wrap items-center gap-2">
                    {displayedRoles.length === 0 ? <span className="inline-flex min-h-8 items-center text-[13px] text-[var(--app-text-muted)]">暂无端配置</span> : null}
                    {sortCollaborationRoles(displayedRoles).map(({ roleKey, users: ids, userDetails }) => {
                        const key = collaborationRoleIdentity(roleKey);
                        const saved = savedKeys.has(key);
                        const addition = byRole.get(key);
                        const missing = addition?.users.filter((id) => !ids.includes(id)) ?? [];
                        const pending = addition && (!saved || missing.length > 0);
                        const suggestedPeople = missing.map((id) => {
                            const person = addition?.userDetails?.find((item) => item.userId === id);
                            return { value: id, label: person?.name ?? id, avatarUrl: person?.avatarUrl, aiSuggested: true };
                        });
                        const acceptLabel = `采纳 AI 建议：${[roleKey, ...suggestedPeople.map(({ label }) => label)].join(' · ')}`;
                        const candidates = draftCandidates ?? query?.data;
                        const suggested = new Set(isSuggestion ? userDetails?.map(({ userId }) => userId) : []);
                        const people = getCollaborationRolePeople(candidates, roleKey, '');
                        const options = people.map(({ userId, name, avatarUrl }) => ({
                            value: userId, label: name, avatarUrl, aiSuggested: suggested.has(userId),
                        }));
                        const knownMembers = (userDetails ?? []).map(({ userId, name, avatarUrl }) => ({
                            value: userId, label: name, avatarUrl, aiSuggested: isSuggestion,
                        }));
                        const eligible = [...new Map([...knownMembers, ...options].map((option) => [option.value, option])).values()];
                        const keyword = collaborationKeyword.trim().toLowerCase();
                        const matches = eligible.filter(({ label }) => label.toLowerCase().includes(keyword));
                        return (
                            <div key={roleKey} className={`group flex min-w-0 items-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] min-h-8 pr-1 transition-colors hover:bg-[var(--color-cmpt-button-soft-active,#dfe0e2)] ${ids.length > 0 || pending ? 'w-max max-w-full' : 'w-full max-w-[200px]'}`}>
                                <CollaborationRoleLabel label={getProjectDetailParticipantRoleLabel(roleKey)} onRemove={canEdit && saved ? () => onRoleChange(roleKey, [], true) : undefined} />
                                {saved && <PeoplePicker
                                    commitOnClose
                                    targetClassName="!h-[30px] !px-1 rounded-full !bg-transparent"
                                    placeholder={pending && !ids.length ? '' : '待补充人员/Owner'}
                                    targetPrefix={pending && !ids.length ? <IconPlus size={14} aria-hidden /> : undefined}
                                    ariaLabel={`选择 ${label} ${getProjectDetailParticipantRoleLabel(roleKey)}`}
                                    selectedIds={ids}
                                    options={[...memberOptions.filter((option) => ids.includes(option.value)), ...eligible]}
                                    searchOptions={matches}
                                    loading={query?.isFetching ?? false}
                                    readOnly={!canEdit}
                                    onSearch={setCollaborationKeyword}
                                    onChange={(next) => onRoleChange(roleKey, next)}
                                />}
                                {pending && <button type="button" aria-label={acceptLabel} title={acceptLabel} disabled={acceptRoles.isPending}
                                    className="ml-1 inline-flex min-w-0 max-w-full flex-wrap items-center gap-1 rounded-full border-0 bg-transparent p-0.5 text-left focus-visible:outline"
                                    onClick={() => acceptRoles.mutate({ id: projectId, businessId, role: { ...addition, users: missing } })}>
                                    {suggestedPeople.length ? suggestedPeople.map((person) => <MemberPill key={person.value} option={person} readOnly allowNameTruncate />)
                                        : <span className="inline-flex items-center gap-1 px-1 text-xs"><SuggestedMemberIcon />采纳角色</span>}
                                </button>}
                            </div>
                        );
                    })}
                    {canEdit ? (() => {
                        const candidates = draftCandidates ?? query?.data;
                        const candidateRoles = candidates?.roles ?? [];
                        const allRolesAdded = Boolean(candidates)
                            && candidateRoles.every((role) => roles.some((item) => collaborationRoleIdentity(item.roleKey) === collaborationRoleIdentity(role.key)));
                        return <GateTooltip label="所有角色均已添加" disabled={!allRolesAdded}><span className="inline-flex shrink-0"><PopupMenu><PopupMenu.Trigger><GateButton type="secondary" size="xs" radius={99} className="shrink-0 !px-2 text-[12px]" disabled={!candidates || allRolesAdded}><CollaborationAddButtonContent label="加角色" /></GateButton></PopupMenu.Trigger><PopupMenu.Content size="sm" styles={{ content: collaborationRoleMenuContentStyle }} menu={candidateRoles.filter((role) => !roles.some((item) => collaborationRoleIdentity(item.roleKey) === collaborationRoleIdentity(role.key))).map((role) => ({ key: role.key, label: role.label, onClick: () => onRoleChange(role.key, []) }))} /></PopupMenu></span></GateTooltip>;
                    })() : null}
                    {canEdit && query?.isError ? <span className="text-xs text-[var(--app-text-muted)]">资源池加载失败 <GateButton type="text" size="xs" onClick={() => void query?.refetch()}>重试</GateButton></span> : null}
                </div>
            </div>
        );
    };

    const selectableBusinessOptions = sortCollaborationBusinessOptions(getAvailableCollaborationBusinesses(collaboration.data?.availableBusinesses ?? [], collaborationBusinessIds, businessKeyword), businessDraft);

    return (
        <div className="flex flex-col gap-6">
            <section className="flex flex-col gap-4">
                <DetailSectionTitle
                    collapsed={contactsCollapsed}
                    onToggleCollapse={() => setContactsCollapsed((value) => !value)}
                    label="项目负责人"
                >
                    项目负责人
                </DetailSectionTitle>
                {!contactsCollapsed ? (
                    <div className="project-detail-members-content">
                        <div className="grid grid-cols-[112px_minmax(0,1fr)] items-start gap-x-6">
                            <span className="flex h-6 items-center text-[13px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">角色</span>
                            <span className="flex h-6 items-center text-[13px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">人员（可多选）</span>
                        </div>
                        <div className="mt-2 flex flex-col gap-2">
                            <ProjectCoreMemberEditor projectId={projectId} detailMembers={detailMembers} readOnly={!canEditCoreMembers} variant="participants" renderParticipantsPicker={({ roleKey, selectedIds, options, readOnly, onChange }) => (
                                <PeoplePicker ariaLabel={`选择${roleKey}人员`} selectedIds={selectedIds} options={[...new Map([...memberOptions, ...options].map((option) => [option.value, option])).values()]} searchOptions={users.hasKeyword ? fetchedMemberOptions : undefined} loading={users.loading} onSearch={users.setKeyword} onChange={onChange} readOnly={readOnly} commitOnClose standardPresentation singleSelection={roleKey === 'PMO'} />
                            )} />
                            {visibleRoles.map((roleKey) => (
                                <div key={roleKey} className="group grid h-8 grid-cols-[112px_minmax(0,1fr)] items-center gap-x-6">
                                    <span className="flex h-8 items-center text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                                        {getProjectDetailParticipantRoleLabel(roleKey)}
                                    </span>
                                    <div className="flex h-8 min-w-0 items-center gap-2">
                                        <div className="min-w-0 flex-1">
                                            <PeoplePicker
                                                ariaLabel={`选择 ${getProjectDetailParticipantRoleLabel(roleKey)} 对接人`}
                                                selectedIds={participantIds(roleKey)}
                                                options={memberOptions}
                                                searchOptions={users.hasKeyword ? fetchedMemberOptions : undefined}
                                                loading={users.loading}
                                                readOnly={!canEditMembers}
                                                onSearch={users.setKeyword}
                                                onChange={(ids) => void saveMembers('PARTICIPANT', ids, roleKey)}
                                            />
                                        </div>
                                        {canManageRoles && isProjectDetailParticipantRoleRemovable(roleKey) ? (
                                            <button
                                                type="button"
                                                className="pointer-events-none flex size-8 shrink-0 items-center justify-center rounded-[4px] border-0 bg-[var(--color-cmpt-button-soft,#f5f6f7)] opacity-0 transition-[background-color,opacity] hover:bg-[var(--color-cmpt-button-soft-active,#dfe0e2)] group-hover:pointer-events-auto group-hover:opacity-100 group-focus-within:pointer-events-auto group-focus-within:opacity-100"
                                                aria-label={`删除角色 ${getProjectDetailParticipantRoleLabel(roleKey)}`}
                                                onClick={() => void removeRole(roleKey)}
                                            >
                                                <RoleDeleteIcon />
                                            </button>
                                        ) : null}
                                    </div>
                                </div>
                            ))}
                        </div>
                        {canManageRoles && addableRoles.length > 0 ? (
                            <div className="mt-3">
                                <PopupMenu>
                                    <PopupMenu.Trigger>
                                        <button type="button" className="inline-flex h-8 items-center gap-2 rounded-full border-0 bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-4 text-[13px] font-medium">
                                            <IconPlus size={14} stroke={1.5} aria-hidden /> 添加角色 <SectionCollapseChevron up={false} />
                                        </button>
                                    </PopupMenu.Trigger>
                                    <PopupMenu.Content
                                        size="sm"
                                        menu={addableRoles.map((role) => ({
                                            key: role.value,
                                            label: role.label,
                                            onClick: () => void addRole(role.value),
                                        }))}
                                    />
                                </PopupMenu>
                            </div>
                        ) : null}
                    </div>
                ) : null}
            </section>

            <section className="flex flex-col gap-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <DetailSectionTitle label="协作业务线及成员" className="!w-auto">协作业务线及成员 <span className="ml-2 text-[13px] font-normal text-[var(--app-text-muted)]">资源池</span></DetailSectionTitle>
                    {active && collaboration.data?.canAnalyzeStakeholders && <ProjectStakeholderActions key={projectId} projectId={projectId} reviewFooter={reviewFooter} existingIds={collaborationBusinessIds}
                        existingAdditions={pendingAdditions}
                        onExistingAdditions={(additions) => setRolePreview({ projectId, additions })} renderDraftRow={({ business, disabled, onRemove, onRoleChange }) => renderCollaborationLine({
                        businessId: business.businessId,
                        label: business.name,
                        roles: business.roles,
                        canEdit: !disabled,
                        onRemove: disabled ? undefined : onRemove,
                        onRoleChange,
                        draftCandidates: business.candidates,
                        isSuggestion: true,
                    })} />}
                    <div className="order-2 box-border grid w-full grid-cols-[152px_minmax(0,1fr)] items-center gap-x-6 ps-[var(--detail-section-indent,0px)] text-[13px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                        <span>业务线</span><span>成员（角色 / 人员）</span>
                    </div>
                </div>
                <div className="project-detail-members-content">
                    {collaboration.isError ? <div className="mb-3 text-sm text-[var(--app-text-muted)]">协作名单加载失败，请稍后重试。 <GateButton type="text" size="xs" onClick={() => void collaboration.refetch()}>重试</GateButton></div> : null}
                    <div className="flex flex-col gap-4">
                        {collaborationLines.map(({ businessId, roles, canEdit }, lineIndex) => renderCollaborationLine({
                            businessId,
                            label: collaborationBusinessLabel(businessId),
                            roles,
                            canEdit,
                            query: collaborationCandidates[lineIndex],
                            onRemove: collaboration.data?.canManageBusinesses ? () => {
                                void changeCollaboration.mutateAsync({ action: 'delete', businessId })
                                    .catch(() => showNotification({ type: 'error', message: '协作业务线删除失败，请重试' }));
                            } : undefined,
                            onRoleChange: (roleKey, ids, remove) => void changeCollaborationRole(businessId, roleKey, ids, remove),
                        }))}
                    </div>
                    <div ref={setReviewFooter} />
                    {collaboration.data?.canManageBusinesses ? (
                        <Dialog open={businessDialogOpen} onOpenChange={(open) => { setBusinessDialogOpen(open); if (open) setBusinessDraft(collaborationBusinessIds); }}>
                            <Dialog.Trigger>
                                <GateButton type="secondary" size="sm" radius={99} className="mt-3 !h-8 !border-0 !bg-[var(--color-cmpt-button-soft,#f5f6f7)] !px-4 !text-[13px] !font-medium"><span className="inline-flex items-center gap-2"><IconPlus size={14} stroke={1.5} aria-hidden /> 添加业务线 <SectionCollapseChevron up={false} /></span></GateButton>
                            </Dialog.Trigger>
                            <Dialog.Content title="加业务线" type="sm" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} className="w-[520px] max-w-[calc(100vw-32px)]">
                                <p className="mb-4 text-[13px] text-[var(--app-text-muted)]">选择后自动带出该业务线全部端及 Owner</p>
                                <GateInput value={businessKeyword} onChange={(event) => setBusinessKeyword(event.currentTarget.value)} placeholder="搜索加业务线" className="mb-4" aria-label="搜索加业务线" />
                                <div className="max-h-64 overflow-y-auto">
                                    {selectableBusinessOptions.map((option) => {
                                        const checked = businessDraft.includes(option.value);
                                        const toggleBusiness = () => setBusinessDraft((current) => current.includes(option.value) ? current.filter((id) => id !== option.value) : [...current, option.value]);
                                        return <div key={option.value} role="button" tabIndex={0} className="flex min-h-11 cursor-pointer items-center gap-3 py-1 text-sm focus:outline-none focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--color-line-border-strong,#c8cbd0)]" onClick={toggleBusiness} onKeyDown={(event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); toggleBusiness(); } }}><span onClick={(event) => event.stopPropagation()}><GateCheckbox checked={checked} onChange={toggleBusiness} aria-label={option.label} /></span><span className="min-w-0 break-words">{option.label}</span><span className="ml-auto flex shrink-0 items-center gap-2">{option.spaceName ? <span className="rounded bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1.5 py-0.5 text-[11px] leading-4 text-[var(--app-text-muted)]">{option.spaceName}</span> : null}{option.level ? <span className="rounded bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1 py-0.5 text-[10px] leading-4 text-[var(--app-text-muted)]">{['', '一级', '二级', '三级'][option.level] ?? `${option.level}级`}</span> : null}</span></div>;
                                    })}
                                </div>
                                <Dialog.Footer className="mt-4 flex justify-end gap-3 border-t pt-4">
                                    <Dialog.Close><GateButton type="secondary">取消</GateButton></Dialog.Close>
                                    <CollaborationBusinessConfirmButton onConfirm={async () => { await saveCollaborationBusinesses(businessDraft); setBusinessDialogOpen(false); }} />
                                </Dialog.Footer>
                            </Dialog.Content>
                        </Dialog>
                    ) : null}
                </div>
            </section>

            <section className="flex flex-col gap-4">
                <DetailSectionTitle
                    collapsed={watchersCollapsed}
                    onToggleCollapse={() => setWatchersCollapsed((value) => !value)}
                    label="关注人"
                >
                    关注人
                </DetailSectionTitle>
                {!watchersCollapsed ? (
                    <div className="project-detail-members-content">
                        {watcherIds.length > 0 ? (
                            <div className="flex flex-wrap gap-2">
                                {watcherIds.map((userId) => (
                                    <MemberPill
                                        key={userId}
                                        option={memberOptionById.get(userId) ?? { value: userId, label: userId }}
                                        readOnly={!canEditMembers}
                                        onRemove={canEditMembers
                                            ? () => void saveMembers('WATCHER', watcherIds.filter((id) => id !== userId))
                                            : undefined}
                                    />
                                ))}
                            </div>
                        ) : null}
                        <div className={watcherIds.length > 0 ? 'mt-3' : undefined}>
                            <PeoplePicker
                                ariaLabel="添加关注人"
                                selectedIds={watcherIds}
                                options={memberOptions}
                                searchOptions={users.hasKeyword ? fetchedMemberOptions : undefined}
                                loading={users.loading}
                                readOnly={!canEditMembers}
                                onSearch={users.setKeyword}
                                onChange={(ids) => void saveMembers('WATCHER', ids)}
                                addActionLabel={canEditMembers ? '添加关注人' : undefined}
                                selectionMode="toggle"
                            />
                        </div>
                    </div>
                ) : null}
            </section>
        </div>
    );
}
