import { useCallback, useEffect, useId, useMemo, useRef, useState, type ReactNode, type ReactElement } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { FilterEditingContext } from './FilterEditingContext';
import { SaveViewPeoplePicker } from './SaveViewFields';
import './SaveEntityViewPopover.css';
import viewStyles from './ViewManagementPage.module.css';
/**
 * @file src/components/advanced-entity/SaveEntityViewModal.tsx
 * @module query-views
 * @description 共享视图表单，管理模式提供分区及归档配置。
 * @owner beckham-be, jecky
 */
import { defaultViewSettings, type QueryViewSettings } from '@/api/queryViewManagementApi';
import { EmptyState } from '@/ui/EmptyState';
import { ViewReadScopeSelect } from './ViewReadScopeSelect';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { viewMemberKey, viewMemberFromKey } from './viewMemberModel';
import { ViewFieldHelp } from './ViewFieldHelp';
import { ViewSourcePicker } from './ViewSourcePicker';
import { ViewManagementFields } from './ViewManagementFields';
import { useQuery } from '@tanstack/react-query';
import { Button, Input, Modal, Select } from '@gate/gate-ui';
import { InlineLoading, UserSelect, type UserPickerOption } from '@/ui';
import type {
    EntityKind,
    EntityViewPayload,
    SelectOption,
    ViewCollaborator,
} from './advancedEntityTypes';

type SaveEntityViewModalProps = {
    managementMode?: boolean;
    canCreateSpaceView?: boolean;
    creatorName?: string;
    dataConfiguration?: ReactNode;
    requiredSpaceId?: string;
    initialManagement?: QueryViewSettings;
    folderOptions?: Array<SelectOption & { scope?: 'space' | 'personal' }>;
    editing?: boolean;
    open: boolean;
    presentation?: 'modal' | 'popover' | 'management-modal';
    trigger?: ReactElement;
    onOpenChange?: (open: boolean) => void;
    error?: string;
    title?: string;
    submitText?: string;
    initialName?: string;
    initialVisibility?: EntityViewPayload['visibility'];
    initialCollaborators?: ViewCollaborator[];
    initialNavScope?: 'personal' | 'space';
    initialSpaceIds?: string[];
    entity?: EntityKind;
    entityOptions?: Array<{ label: string; value: EntityKind }>;
    entityDisabled?: boolean;
    readOnly?: boolean;
    submitting?: boolean;
    collaboratorOptions?: SelectOption[];
    searchCollaborators?: (keyword: string) => Promise<SelectOption[]>;
    showPinToNav?: boolean;
    showSpaceSelector?: boolean;
    spaceOptions?: SelectOption[];
    sourceOptionsLoading?: boolean;
    sourceOptionsError?: boolean;
    onEntityChange?: (entity: EntityKind) => void;
    onSourceSpaceChange?: (spaceId: string) => void;
    onSourceSpacesChange?: (spaceIds: string[]) => void;
    onCancel: () => void;
    onSubmit: (payload: Pick<EntityViewPayload, 'name' | 'visibility' | 'collaborators' | 'nav' | 'spaceIds' | 'management'>) => void | Promise<boolean | void>;
};

function ViewFieldLabel({ children, required = false, help }: { children: string; required?: boolean; help?: string }) {
    return (
        <div className="flex items-center gap-1 text-[13px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
            <span>{children}</span>
            {required ? <span className="text-[var(--color-function-error,var(--app-danger))]">*</span> : null}
            {help ? <ViewFieldHelp label={children}>{help}</ViewFieldHelp> : null}
        </div>
    );
}

function ViewUserSelect({
    label,
    value,
    options,
    loading,
    disabled,
    hint,
    help,
    fixedLabel,
    placeholder,
    onChange,
    compact = false,
}: {
    compact?: boolean;
    label: string;
    value: string[];
    options: UserPickerOption[];
    loading: boolean;
    disabled?: boolean;
    hint?: string;
    help?: string;
    fixedLabel?: string;
    placeholder?: string;
    onChange: (value: string[]) => void;
}) {
    return (
        <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-3">
                <ViewFieldLabel help={help}>{label}</ViewFieldLabel>
                {hint ? <span className="text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{hint}</span> : null}
            </div>
            {fixedLabel ? <span className="text-[12px] text-[var(--color-text-text-secondary)]">{fixedLabel}</span> : null}
            {compact ? <SaveViewPeoplePicker label={label} options={options} value={value} loading={loading} disabled={disabled} onChange={onChange} /> : <UserSelect
                options={options}
                dropdownPosition="top-start"
                withinPortal
                zIndex={1500}
                selectedIds={value}
                onSelectedIdsChange={onChange}
                placeholder={loading ? '加载中...' : placeholder ?? '搜索人员'}
                nothingFound={loading ? <span className="inline-flex items-center gap-2"><InlineLoading />正在加载用户...</span> : <div data-user-select-empty><EmptyState variant="compact" className="h-24 justify-center px-3 text-center" label="暂无匹配人员" /></div>}
                disabled={disabled}
            />}
        </div>
    );
}

function toUserPickerOptions(options: SelectOption[], cache?: ReadonlyMap<string, SelectOption>): UserPickerOption[] {
    return options.map((option) => ({
        value: option.value,
        label: option.label,
        avatarUrl: option.avatarUrl || cache?.get(option.value)?.avatarUrl,
    }));
}

export function SaveEntityViewModal({
    managementMode = false,
    canCreateSpaceView = false,
    creatorName,
    dataConfiguration,
    requiredSpaceId,
    initialManagement,
    folderOptions = [],
    editing = false,
    open,
    presentation = 'modal',
    trigger,
    onOpenChange,
    error,
    title = '存为视图',
    submitText = '保存',
    initialName = '',
    initialVisibility = 'space',
    initialCollaborators = EMPTY_COLLABORATORS,
    initialNavScope = managementMode ? 'space' : 'personal',
    initialSpaceIds = EMPTY_SPACE_IDS,
    entity,
    entityOptions,
    entityDisabled = false,
    readOnly = false,
    submitting = false,
    collaboratorOptions = [],
    searchCollaborators,
    showPinToNav = true,
    showSpaceSelector = false,
    spaceOptions = [],
    sourceOptionsLoading = false,
    sourceOptionsError = false,
    onEntityChange,
    onSourceSpaceChange,
    onSourceSpacesChange,
    onCancel,
    onSubmit,
}: SaveEntityViewModalProps) {
    const compact = presentation === 'popover';
    const managementDialog = presentation === 'management-modal';
    const titleId = useId();
    const helpId = useId();
    const nameRef = useRef<HTMLInputElement>(null);
    const nested = useRef(new Map<string, (() => void) | undefined>());
    const escapeFromNested = useRef(false);
    const initialized = useRef(false);
    const submitLock = useRef(false);
    const [localSubmitting, setLocalSubmitting] = useState(false);
    const busy = submitting || (compact && localSubmitting);
    const fieldDisabled = readOnly || busy;
    const setNestedOpen = useCallback((id: string, next: boolean, close?: () => void) => {
        if (next) nested.current.set(id, close); else nested.current.delete(id);
    }, []);
    useEffect(() => {
        if (!open) return;
        const capture = (event: KeyboardEvent) => {
            if (event.key !== 'Escape') return;
            escapeFromNested.current = event.isComposing || nested.current.size > 0;
            const closeNested = Array.from(nested.current.values())[nested.current.size - 1];
            if (!event.isComposing && closeNested) {
                event.preventDefault();
                event.stopPropagation();
                closeNested();
            }
            window.setTimeout(() => { escapeFromNested.current = false; }, 0);
        };
        document.addEventListener('keydown', capture, true);
        return () => document.removeEventListener('keydown', capture, true);
    }, [open]);
    const changeOpen = (next: boolean) => {
        if (busy || (!next && escapeFromNested.current)) return;
        onOpenChange?.(next);
    };
    const currentUser = useCurrentUserStore((state) => state.user);
    const [management, setManagement] = useState<QueryViewSettings>(() => initialManagement ?? defaultViewSettings());
    useEffect(() => {
        if (open) {
            const initial = initialManagement ?? { ...defaultViewSettings(), sourceSpaceId: editing ? '' : requiredSpaceId ?? '' };
            setManagement(!editing && !canCreateSpaceView ? { ...initial, ownership: 'personal' } : initial);
        }
    }, [open, initialManagement, editing, requiredSpaceId, canCreateSpaceView]);
    const ownership = management.ownership ?? 'space';
    const personalView = managementMode && ownership === 'personal';

    const creatingSpaceView = managementMode && ownership === 'space' && (!editing || initialManagement?.ownership === 'personal');
    const availableFolders = folderOptions.map(folder => ({ ...folder, disabled: folder.disabled || (creatingSpaceView && (folder.scope ?? 'space') !== 'space') }));
    const creationForbidden = creatingSpaceView && (!canCreateSpaceView || !availableFolders.some(folder => folder.value === management.folderId && !folder.disabled));

    const firstFolderId = (availableFolders.find(folder => !folder.disabled && (folder.scope ?? 'space') === ownership) ?? availableFolders.find(folder => !folder.disabled))?.value;
    useEffect(() => {
        if (open && managementMode && !editing && firstFolderId && !management.folderId) {
            setManagement((current) => ({ ...current, folderId: firstFolderId }));
        }
    }, [open, managementMode, editing, initialManagement, firstFolderId, management.folderId]);
    const [name, setName] = useState(initialName);
    const [visibility, setVisibility] = useState<EntityViewPayload['visibility']>('space');
    const [collaboratorIds, setCollaboratorIds] = useState<string[]>([]);
    const [memberIds, setMemberIds] = useState<string[]>([]);
    const visibilityGroup = useId();
    const navigationGroup = useId();
    const [navScope, setNavScope] = useState<'personal' | 'space'>('personal');
    const [spaceIds, setSpaceIds] = useState<string[]>(initialSpaceIds);
    const collaboratorOptionCacheRef = useRef<Map<string, SelectOption>>(new Map());
    const collaboratorDirectoryQuery = useQuery({
        queryKey: ['advanced-entity', 'view-collaborator-directory'],
        queryFn: () => searchCollaborators!(''),
        enabled: open && Boolean(searchCollaborators),
        staleTime: 5 * 60_000,
    });

    const resetDraft = () => {
        setName(initialName);
        setVisibility(initialVisibility);
        setCollaboratorIds(
            initialCollaborators
                .filter((collaborator) => collaborator.role === 'editor')
                .map(viewMemberKey),
        );
        setMemberIds(
            initialCollaborators
                .filter((collaborator) => collaborator.role !== 'editor')
                .map(viewMemberKey),
        );
        setNavScope(initialNavScope);
        setSpaceIds(initialSpaceIds);
        initialCollaborators.forEach((collaborator) => {
            const cachedOption = collaboratorOptionCacheRef.current.get(viewMemberKey(collaborator));
            if (collaborator.name || !cachedOption) {
                collaboratorOptionCacheRef.current.set(viewMemberKey(collaborator), {
                    ...cachedOption,
                    value: viewMemberKey(collaborator),
                    label: collaborator.name || collaborator.id,
                    avatarUrl: collaborator.avatarUrl || cachedOption?.avatarUrl,
                });
            }
        });
    };
    useEffect(() => {
        if (!open || (compact && initialized.current)) return;
        initialized.current = true;
        resetDraft();
    }, [initialCollaborators, initialName, initialNavScope, initialSpaceIds, initialVisibility, open, compact]);
    const cancel = () => {
        if (busy) return;
        if (compact) resetDraft();
        onCancel();
    };

    useEffect(() => {
        collaboratorOptions.forEach((option) => collaboratorOptionCacheRef.current.set(option.value, { ...option, avatarUrl: option.avatarUrl || collaboratorOptionCacheRef.current.get(option.value)?.avatarUrl }));
    }, [collaboratorOptions]);

    useEffect(() => {
        collaboratorDirectoryQuery.data?.forEach((option) => {
            collaboratorOptionCacheRef.current.set(option.value, { ...option, avatarUrl: option.avatarUrl || collaboratorOptionCacheRef.current.get(option.value)?.avatarUrl });
        });
    }, [collaboratorDirectoryQuery.data]);

    const trimmedName = name.trim();
    const directoryOptions = collaboratorDirectoryQuery.data ?? collaboratorOptions;
    const groupOptions = initialCollaborators.filter(member => member.type === 'group').map(member => ({ value: `group:${member.id}`, label: `历史团队 · ${member.name ?? member.id}` }));
    const isDirectoryLoading = Boolean(searchCollaborators)
        && collaboratorDirectoryQuery.isFetching
        && !collaboratorDirectoryQuery.data;
    const collaboratorSelectOptions = useMemo(() => {
        const optionsById = new Map(directoryOptions.map((option) => [option.value, option]));
        collaboratorIds.forEach((id) => {
            const cachedOption = collaboratorOptionCacheRef.current.get(id);
            if (cachedOption && !optionsById.has(id)) optionsById.set(id, cachedOption);
        });
        return toUserPickerOptions(Array.from(optionsById.values()), collaboratorOptionCacheRef.current);
    }, [collaboratorIds, directoryOptions]);
    const collaboratorNameById = new Map<string, string>();
    directoryOptions.forEach((option) => collaboratorNameById.set(option.value, option.label));
    collaboratorIds.forEach((id) => {
        const cachedOption = collaboratorOptionCacheRef.current.get(id);
        if (cachedOption) collaboratorNameById.set(id, cachedOption.label);
    });
    memberIds.forEach((id) => {
        const cachedOption = collaboratorOptionCacheRef.current.get(id);
        if (cachedOption) collaboratorNameById.set(id, cachedOption.label);
    });
    const editorCollaborators = collaboratorIds.map((id) => viewMemberFromKey(id, 'editor', collaboratorNameById.get(id)));
    const viewerMembers = memberIds.map((id) => viewMemberFromKey(id, 'viewer', collaboratorNameById.get(id) ?? groupOptions.find((option) => option.value === id)?.label));
    const collaborators = [...editorCollaborators, ...viewerMembers];
    const specifiedMembersMissing = !personalView && visibility === 'specified' && collaborators.length === 0 && (!managementMode || !management.readBusinessIds?.length);
    const visibilityMissing = !personalView && visibility === 'private';
    const initialSourceSpaceIds = initialManagement?.sourceSpaceIds ?? (initialManagement?.sourceSpaceId
        ? [initialManagement.sourceSpaceId] : editing && initialSpaceIds.length ? initialSpaceIds : requiredSpaceId ? [requiredSpaceId] : []);
    const selectedSourceSpaceIds = management.sourceSpaceIds ?? (management.sourceSpaceId
        ? [management.sourceSpaceId] : editing && initialSpaceIds.length ? initialSpaceIds : requiredSpaceId ? [requiredSpaceId] : []);
    // 与后端的来源变更判断一致；不改来源时允许保留历史无权限来源。
    const sourceChanged = selectedSourceSpaceIds.length !== initialSourceSpaceIds.length
        || selectedSourceSpaceIds.some((id, index) => id !== initialSourceSpaceIds[index]);
    const inaccessibleSources = selectedSourceSpaceIds.filter(id => !spaceOptions.some(space => space.value === id && !space.disabled));
    const sourceAccessError = managementMode && editing && sourceChanged && !sourceOptionsLoading
        ? sourceOptionsError ? '数据源列表加载失败，请重试后再修改数据源。'
            : inaccessibleSources.length ? '修改后的数据源包含无权限的空间，请移除所有无权限的数据源，或恢复原数据源后再保存其他信息。' : undefined
        : undefined;
    const sourceMissing = managementMode && management.sourceSpaceIds?.length === 0;
    const entityMissing = Boolean(entityOptions?.length) && !entity;
    const memberOptions = useMemo(() => {
        const optionsById = new Map([...directoryOptions, ...groupOptions].map((option) => [option.value, option]));
        [...collaboratorIds, ...memberIds].forEach((id) => {
            const cachedOption = collaboratorOptionCacheRef.current.get(id);
            if (cachedOption && !optionsById.has(id)) optionsById.set(id, cachedOption);
        });
        return Array.from(optionsById.values()).map((item) => ({
            ...toUserPickerOptions([item], collaboratorOptionCacheRef.current)[0],
            disabled: collaboratorIds.includes(item.value),
        }));
    }, [collaboratorIds, directoryOptions, memberIds, initialCollaborators]);

    const handleCollaboratorsChange = (nextIds: string[]) => {
        setCollaboratorIds(nextIds);
        setMemberIds((currentIds) => currentIds.filter((id) => !nextIds.includes(id)));
    };

    const handleVisibilityChange = (nextVisibility: EntityViewPayload['visibility']) => {
        setVisibility(nextVisibility);
        if (nextVisibility !== 'specified') { setMemberIds([]); if (managementMode) setManagement(current => ({ ...current, readBusinessIds: [] })); }
    };

    const Footer = compact ? 'div' : Modal.Footer;
    const content = <>
            <div className={compact ? "save-view-body" : managementDialog ? `${viewStyles.formScroll} flex flex-col gap-5` : "flex max-h-[432px] flex-col gap-6 overflow-y-auto overflow-x-hidden pr-1 [&_.mantine-Input-input]:!text-[13px] [&_.mantine-Input-input]:!font-normal"}>
                <div className="flex flex-col gap-1">
                    <ViewFieldLabel required>视图名称</ViewFieldLabel>
                    <Input
                        autoFocus={!compact}
                        ref={nameRef}
                        aria-label="视图名称"
                        size="md"
                        h={managementDialog ? 40 : undefined}
                        classNames={managementDialog ? { input: viewStyles.formNameInput } : undefined}
                        value={name}
                        maxLength={40}
                        disabled={fieldDisabled}
                        placeholder="请输入视图名称"
                        className="w-full"
                        styles={{ input: { background: 'var(--color-cmpt-input,var(--app-surface-alt))', borderRadius: 6, fontWeight: 500 } }}
                        onChange={(event) => setName(event.currentTarget.value)}
                    />
                </div>

                {managementMode ? <ViewManagementFields value={management} folders={availableFolders} canCreateSpaceView={canCreateSpaceView || (editing && initialManagement?.ownership !== 'personal')} disabled={fieldDisabled} editing={editing} fieldHeight={managementDialog ? 40 : 32} onChange={(next) => { if (next.ownership !== management.ownership && next.ownership === 'space' && visibility === 'private') setVisibility('space'); setManagement(next); }} /> : null}

                {entityOptions?.length ? (
                    <div className="flex flex-col gap-2">
                        <ViewFieldLabel required help={managementMode ? `可选择多个空间的数据源，同一视图的工作项类型须一致。${entityDisabled ? '保存时会校验现有配置。' : ''}` : undefined}>数据源</ViewFieldLabel>
                        {managementMode && requiredSpaceId ? <ViewSourcePicker
                            ownerSpaceId={requiredSpaceId} sourceSpaceId={management.sourceSpaceId} sourceSpaceIds={selectedSourceSpaceIds} entity={entity} compact={!managementDialog}
                            loading={sourceOptionsLoading} loadError={sourceOptionsError} spaces={spaceOptions} entities={entityDisabled ? entityOptions.filter(option => option.value === entity) : entityOptions} disabled={fieldDisabled}
                            onChange={(sourceSpaceIds, nextEntity) => {
                                const sourceSpaceId = sourceSpaceIds[0] ?? '';
                                setManagement((current) => ({ ...current, sourceSpaceId, sourceSpaceIds }));
                                setSpaceIds(sourceSpaceIds);
                                onSourceSpaceChange?.(sourceSpaceId);
                                onSourceSpacesChange?.(sourceSpaceIds);
                                if (nextEntity !== entity) onEntityChange?.(nextEntity);
                            }} /> : <Select
                            className="w-full"
                            data={entityOptions.map((option) => ({ value: option.value, label: option.label }))}
                            value={entity ?? null}
                            disabled={fieldDisabled || entityDisabled}
                            placeholder="请选择数据源"
                            allowDeselect={false}
                            styles={{ input: { background: 'var(--color-cmpt-input,var(--app-surface-alt))', borderRadius: 6, fontWeight: 500 } }}
                            onChange={(value: string | null) => {
                                if (value) onEntityChange?.(value as EntityKind);
                            }}
                        />}
                        {sourceAccessError ? <div className="flex flex-col items-start gap-1">
                            <span role="alert" className="text-[12px] text-[var(--color-function-error,var(--app-danger))]">{sourceAccessError}</span>
                            <Button type="text" size="xs" onClick={() => {
                                setManagement(current => ({ ...current, sourceSpaceId: initialManagement?.sourceSpaceId ?? '', sourceSpaceIds: initialManagement?.sourceSpaceIds }));
                                setSpaceIds(initialSpaceIds);
                                onSourceSpaceChange?.(initialSourceSpaceIds[0] ?? '');
                                onSourceSpacesChange?.(initialSourceSpaceIds);
                            }}>恢复原数据源</Button>
                        </div> : null}
                    </div>
                ) : null}

                <ViewUserSelect
                    compact={compact}
                    hint={compact ? "可编辑" : undefined}
                    label="协作者"
                    help={managementMode ? '协作者可编辑视图基本信息和配置，包括协作者、可见范围、数据源及所属文件夹。' : undefined}
                    fixedLabel={managementMode ? `${creatorName || (editing ? '原创建者' : currentUser?.username || '我')}（创建者）` : undefined}
                    value={collaboratorIds}
                    options={collaboratorSelectOptions}
                    loading={isDirectoryLoading}
                    disabled={fieldDisabled}
                    onChange={handleCollaboratorsChange}
                />

                <div className="flex flex-col gap-2">
                    <ViewFieldLabel>可见范围</ViewFieldLabel>
                    <div className="grid w-full grid-cols-1 gap-3 sm:grid-cols-2">
                        <VisibilityOption name={visibilityGroup}
                            value="space"
                            checked={!personalView && visibility === 'space'}
                            disabled={personalView || fieldDisabled}
                            title="公开"
                            description="空间内所有成员可见"
                            onChange={handleVisibilityChange}
                        />
                        <VisibilityOption name={visibilityGroup}
                            value="specified"
                            checked={personalView || visibility === 'specified'}
                            disabled={fieldDisabled}
                            title="指定成员"
                            description="创建者、协作者和指定成员可见"
                            onChange={handleVisibilityChange}
                        />
                    </div>
                    {personalView || visibility === 'specified' ? (
                        <div className={managementMode ? 'mt-2' : 'mt-4'}>
                            {managementMode ? <ViewReadScopeSelect compact={!managementDialog} spaceId={requiredSpaceId} people={memberOptions} memberIds={memberIds} businessIds={management.readBusinessIds ?? []}
                                disabled={fieldDisabled} loading={isDirectoryLoading}
                                onChange={(members, businesses) => { setMemberIds(members.filter(id => !collaboratorIds.includes(id))); setManagement(current => ({ ...current, readBusinessIds: businesses })); }} /> : <ViewUserSelect
                                compact={compact}
                                label="成员" hint="仅查看" value={memberIds} options={memberOptions} loading={isDirectoryLoading} disabled={fieldDisabled}
                                onChange={nextIds => setMemberIds(nextIds.filter(id => !collaboratorIds.includes(id)))} />}

                        </div>
                    ) : null}
                    {specifiedMembersMissing ? (
                        <div className="text-[12px] font-normal leading-[1.3] text-[var(--color-function-error,var(--app-danger))]">
                            {managementMode ? '请至少选择一条业务线、协作者或人员' : '请至少选择一位协作者或成员'}
                        </div>
                    ) : null}
                    {visibilityMissing ? (
                        <div className="text-[12px] font-normal leading-[1.3] text-[var(--color-function-error,var(--app-danger))]">
                            请重新选择公开或指定成员
                        </div>
                    ) : null}
                </div>

                {dataConfiguration ? <fieldset disabled={fieldDisabled} className="m-0 flex min-w-0 flex-col gap-2 border-0 p-0">{managementMode ? <ViewFieldLabel>数据范围</ViewFieldLabel> : null}{dataConfiguration}</fieldset> : null}

                {showPinToNav && !managementMode ? (
                    <div className="flex flex-col gap-2">
                        <ViewFieldLabel required>添加至导航</ViewFieldLabel>
                        {compact ? <div role="radiogroup" aria-label="添加至导航" className="save-view-navigation grid w-full grid-cols-2 gap-3">
                            <VisibilityOption name={navigationGroup} value="personal" checked={navScope === 'personal'} disabled={fieldDisabled}
                                title="个人" description="添加到个人导航" onChange={setNavScope} />
                            <VisibilityOption name={navigationGroup} value="space" checked={navScope === 'space'} disabled={fieldDisabled}
                                title="空间" description="添加到空间导航" onChange={setNavScope} />
                        </div> : (
                        <Select
                            className="w-full"
                            data={[
                                { value: 'personal', label: '个人' },
                                { value: 'space', label: '空间' },
                            ]}
                            value={navScope}
                            disabled={fieldDisabled}
                            allowDeselect={false}
                            styles={{ input: { background: 'var(--color-cmpt-input,var(--app-surface-alt))', borderRadius: 6, fontWeight: 500 } }}
                            onChange={(value: string | null) => {
                                if (value === 'personal' || value === 'space') setNavScope(value);
                            }}
                        />)}
                        {compact && <span className="save-view-hint">导航位置不影响可见范围</span>}

                    </div>
                ) : null}
                {compact && collaboratorDirectoryQuery.isError && <div role="alert" className="save-view-error">
                    人员加载失败<Button type="text" size="xs" disabled={busy} onClick={() => void collaboratorDirectoryQuery.refetch()}>重试加载人员</Button>
                </div>}
            </div>

            <Footer className={compact ? "save-view-footer" : managementDialog ? viewStyles.formFooter : "!bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))] !px-8 !pb-8 !pt-4"}>
                {compact && error && <div className="save-view-error" role="alert">{error}</div>}
                <div className="flex w-full justify-end gap-3">
                    {!readOnly ? (
                        <Button type="secondary" size={managementDialog ? "md" : undefined} h={compact ? 32 : 40} px={managementDialog ? undefined : compact ? 12 : 20} radius={managementDialog ? undefined : 99} disabled={busy} onClick={cancel}>
                            取消
                        </Button>
                    ) : null}
                    <Button
                        type="primary"
                        size={managementDialog ? "md" : undefined}
                        h={compact ? 32 : 40}
                        px={managementDialog ? undefined : compact ? 12 : 20}
                        radius={managementDialog ? undefined : 99}
                        loading={!compact && busy}
                        aria-busy={busy || undefined}
                        leftSection={compact && busy ? <InlineLoading size={14} aria-hidden="true" /> : undefined}
                        disabled={busy || (!readOnly && (creationForbidden || !trimmedName || (managementMode && !management.folderId) || sourceOptionsLoading || Boolean(sourceAccessError) || sourceMissing || entityMissing || specifiedMembersMissing || visibilityMissing || (showSpaceSelector && spaceIds.length === 0)))}
                        onClick={async () => {
                            if (submitLock.current || busy) return;
                            if (readOnly) {
                                onCancel();
                                return;
                            }
                            if (creationForbidden || !trimmedName || sourceOptionsLoading || Boolean(sourceAccessError) || sourceMissing || entityMissing || specifiedMembersMissing || visibilityMissing) return;
                            if (showSpaceSelector && spaceIds.length === 0) return;
                            if (managementMode && !management.folderId) return;
                            submitLock.current = true;
                            setLocalSubmitting(true);
                            try {
                                const saved = await onSubmit({
                                    ...(managementMode ? { management: { ...management, ownership } } : {}),
                                    name: trimmedName,
                                    visibility: personalView ? collaborators.length || management.readBusinessIds?.length ? 'specified' : 'private' : visibility,
                                    collaborators,
                                    nav: { pinned: true, scope: managementMode ? ownership : navScope },
                                    spaceIds: managementMode ? [requiredSpaceId].filter((id): id is string => Boolean(id)) : spaceIds,
                                });
                                if (compact && saved) resetDraft();
                            } finally { submitLock.current = false; setLocalSubmitting(false); }
                        }}
                    >
                        {readOnly ? '关闭' : compact && busy ? '保存中…' : compact && error ? '重试保存' : submitText}
                    </Button>
                </div>
            </Footer>
        </>;
    if (compact) return <Popover.Root open={open} onOpenChange={changeOpen}>
        <Popover.Trigger asChild>{trigger}</Popover.Trigger>
        <Popover.Portal>
            <Popover.Content className={`advanced-filter-panel save-view-panel${managementMode ? " save-view-panel-managed" : ""}`} side="bottom" align="start" sideOffset={4} collisionPadding={16}
                aria-labelledby={titleId} aria-describedby={helpId} aria-busy={busy || undefined}
                onOpenAutoFocus={(event) => { event.preventDefault(); nameRef.current?.focus(); }}
                onEscapeKeyDown={(event) => { if (busy || escapeFromNested.current || event.isComposing) event.preventDefault(); }}
                onFocusOutside={(event) => event.preventDefault()}
                onPointerDownOutside={(event) => { if (busy || nested.current.size) event.preventDefault(); }}>
                <div className="advanced-filter-heading"><span id={titleId}>{title}</span><span role="status">{busy ? '保存中…' : ''}</span></div>
                <p id={helpId} className="save-view-description">保存已应用的筛选、排序、分组和列配置，搜索词不保存</p>
                <FilterEditingContext.Provider value={{ showErrors: false, setNestedOpen }}>{content}</FilterEditingContext.Provider>
            </Popover.Content>
        </Popover.Portal>
    </Popover.Root>;
    return (
        <Modal
            opened={open}
            title={title}
            type="lg"
            onClose={() => { if (!busy && !nested.current.size && !escapeFromNested.current) onCancel(); }}
            closeOnClickOutside={!busy}
            closeOnEscape={!busy}
            classNames={managementDialog ? {
                content: viewStyles.formContent,
                header: viewStyles.formHeader,
                title: viewStyles.formTitle,
                close: viewStyles.dialogClose,
                body: viewStyles.formBody,
            } : {
                content: '!rounded-[12px] !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))]',
                header: '!items-start !gap-4 !rounded-t-[12px] !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))] !px-8 !pb-4 !pt-8',
                title: '!text-[20px] !font-semibold !leading-[1.3] !text-[var(--color-text-text-primary,var(--app-text))]',
                close: '!h-[26px] !w-6 !rounded-full !p-0',
                body: '!px-8 !pb-4 !pt-2',
            }}
            styles={managementDialog ? undefined : { content: { width: 588, maxWidth: 588 } }}
        >
            <FilterEditingContext.Provider value={{ showErrors: false, setNestedOpen }}>{content}</FilterEditingContext.Provider>
        </Modal>
    );
}

const EMPTY_COLLABORATORS: ViewCollaborator[] = [];
// Initialization effects depend on these defaults; keep their references stable.
const EMPTY_SPACE_IDS: string[] = [];

function VisibilityOption<T extends string>({
    name,
    value,
    checked,
    disabled,
    title,
    description,
    onChange,
}: {
    name: string;
    value: T;
    checked: boolean;
    disabled?: boolean;
    title: string;
    description: string;
    onChange: (value: T) => void;
}) {
    return (
        <label className={`flex h-[62px] items-center gap-3 rounded-[8px] border border-solid px-4 py-3 transition-colors ${
            disabled
                ? 'cursor-not-allowed opacity-60'
                : 'cursor-pointer'
        } ${
            checked
                ? 'border-[var(--color-text-text-primary,#070808)] bg-[var(--color-cmpt-input,#f5f6f7)]'
                : 'border-transparent bg-[var(--color-cmpt-input,#f5f6f7)] hover:border-[var(--color-text-text-primary,#070808)]'
        }`}>
            <input
                type="radio"
                name={name}
                value={value}
                checked={checked}
                disabled={disabled}
                className="size-4 shrink-0 accent-[var(--color-text-text-primary,#070808)]"
                onChange={() => onChange(value)}
            />
            <span className="block min-w-0">
                <span className="block text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{title}</span>
                <span className="mt-1 block text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                    {description}
                </span>
            </span>
        </label>
    );
}
