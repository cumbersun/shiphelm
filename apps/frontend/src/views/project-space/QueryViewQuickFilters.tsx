import { IconDotsVertical, IconCheck, IconCopy, IconPencil, IconPlus, IconTrash } from '@/ui/icons';
/**
 * @file src/views/project-space/QueryViewQuickFilters.tsx
 * @module query-views
 * @description 视图管理共享类型与交互支持。
 * @owner Steve-Tools-FE
 */
import { createPortal } from 'react-dom';
import styles from './QueryViewQuickFilters.module.css';
import * as Popover from '@radix-ui/react-popover';
import { FilterEditingContext } from '@/components/advanced-entity/FilterEditingContext';
import { useFilterPopoverLayers } from '@/components/advanced-entity/useFilterPopoverLayers';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import '@/components/advanced-entity/AdvancedFilterPopover.css';
import {
    useEffect,
    useRef,
    useState,
} from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
    Button,
    Input,
    showNotification,
} from '@gate/gate-ui';

import {
    createQueryViewQuickFilter,
    deleteQueryViewQuickFilter,
    fetchQueryViewQuickFilters,
    patchQueryViewQuickFilter,
    duplicateQueryViewQuickFilter,
    type QueryViewQuickFilterDto,
} from '@/api/queryPlatformApi';
import { completeViewFilter, getQuickFilterDefaultName } from './queryViewManagementModel';
import { getFilterDraftError } from '@/components/advanced-entity/filterDraftValidation';
import { AdvancedFilterBuilder } from '@/components/advanced-entity/AdvancedFilterBuilder';
import type {
    EntityFieldDef,
    FilterGroup,
    SelectOption,
} from '@/components/advanced-entity/advancedEntityTypes';
import { DangerConfirmDialog, PopupMenu } from '@/ui';
import { wasErrorToastShown } from '@/utils/errorToast';
import {
    buildQueryViewQuickFilterPayload,
    parseQueryViewQuickFilter,
    normalizeQueryViewQuickFilterCombineLogic,
    QUERY_VIEW_QUICK_FILTER_NAME_MAX_LENGTH,
    queryViewQuickFilterQueryKey,
} from './queryViewQuickFilterModel';
import {
    bindQuickFilterStripWheel,
    QUICK_FILTER_STRIP_CLASS_NAME,
} from './queryViewQuickFilterStrip';

type QueryViewQuickFiltersProps = {
    resetToken?: number;
    toolbarContainer?: HTMLElement | null;
    viewId: string;
    enabled?: boolean;
    canWrite: boolean;
    fields: EntityFieldDef[];
    searchUserOptions?: (keyword: string) => Promise<SelectOption[]>;
    resolveUserOptions?: (userIds: string[]) => Promise<SelectOption[]>;
    loadFieldOptions?: (fieldKey: string, keyword?: string) => Promise<SelectOption[]>;
    onSelectionChange: (quickFilter: QueryViewQuickFilterDto | undefined) => void;
};

type QuickFilterEditorProps = Pick<
    QueryViewQuickFiltersProps,
    'fields' | 'searchUserOptions' | 'resolveUserOptions' | 'loadFieldOptions'
> & {
    open: boolean;
    target?: QueryViewQuickFilterDto;
    onOpenChange: (open: boolean) => void;
    submitting: boolean;
    onCancel: () => void;
    onSubmit: (name: string, filter: FilterGroup | undefined) => void;
};

function notifyQuickFilterError(error: unknown, fallback: string) {
    if (wasErrorToastShown(error)) return;
    showNotification({
        type: 'error',
        message: error instanceof Error ? error.message : fallback,
    });
}

export function QueryViewQuickFilters({
    resetToken = 0,
    toolbarContainer,
    viewId,
    enabled = true,
    canWrite,
    fields,
    searchUserOptions,
    resolveUserOptions,
    loadFieldOptions,
    onSelectionChange,
}: QueryViewQuickFiltersProps) {
    const queryClient = useQueryClient();
    const [selectedId, setSelectedId] = useState('');
    const [editorOpen, setEditorOpen] = useState(false);
    const [editTarget, setEditTarget] = useState<QueryViewQuickFilterDto>();
    const [deleteTarget, setDeleteTarget] = useState<QueryViewQuickFilterDto>();
    const stripRef = useRef<HTMLDivElement>(null);
    const openingEditor = useRef(false);
    const notifiedErrorAtRef = useRef(0);

    const listQuery = useQuery({
        queryKey: queryViewQuickFilterQueryKey(viewId),
        queryFn: () => fetchQueryViewQuickFilters(viewId),
        enabled: enabled && Boolean(viewId),
        placeholderData: (previous) => previous,
        refetchOnWindowFocus: false,
        retry: 1,
    });
    const items = listQuery.data ?? [];
    useEffect(() => { setSelectedId(''); onSelectionChange(undefined); }, [resetToken, onSelectionChange]);

    useEffect(() => {
        setSelectedId('');
        onSelectionChange(undefined);
    }, [onSelectionChange, viewId]);

    useEffect(() => {
        if (!selectedId || listQuery.isFetching || !listQuery.data) return;
        if (listQuery.data.some((item) => item.id === selectedId)) return;
        setSelectedId('');
        onSelectionChange(undefined);
    }, [listQuery.data, listQuery.isFetching, onSelectionChange, selectedId]);

    useEffect(() => {
        if (!listQuery.isError || listQuery.errorUpdatedAt === notifiedErrorAtRef.current) return;
        notifiedErrorAtRef.current = listQuery.errorUpdatedAt;
        notifyQuickFilterError(listQuery.error, '快捷筛选加载失败');
    }, [listQuery.error, listQuery.errorUpdatedAt, listQuery.isError]);

    useEffect(() => {
        if (!selectedId || !stripRef.current) return;
        const selectedChip = stripRef.current.querySelector<HTMLElement>(`[data-value="${selectedId}"]`);
        selectedChip?.scrollIntoView({ behavior: 'smooth', block: 'nearest', inline: 'nearest' });
    }, [selectedId, items]);

    useEffect(() => {
        const strip = stripRef.current;
        if (!strip) return undefined;
        return bindQuickFilterStripWheel(strip);
    }, [items.length, canWrite, listQuery.isPending]);

    const selectQuickFilter = (quickFilter: QueryViewQuickFilterDto | undefined) => {
        setSelectedId(quickFilter?.id ?? '');
        onSelectionChange(quickFilter);
    };

    const updateCachedItems = (
        updater: (current: QueryViewQuickFilterDto[]) => QueryViewQuickFilterDto[],
    ) => {
        queryClient.setQueryData<QueryViewQuickFilterDto[]>(queryViewQuickFilterQueryKey(viewId), (current) => (
            updater(current ?? [])
        ));
    };

    const saveMutation = useMutation({
        mutationFn: (input: { name: string; filter: FilterGroup | undefined; target?: QueryViewQuickFilterDto }) => {
            // 编辑时未改条件只改名称：历史条件可能无法按当前字段校验，不应阻塞重命名。
            if (input.target && !input.filter) {
                return patchQueryViewQuickFilter(viewId, input.target.id, { name: input.name });
            }
            const error = getFilterDraftError(input.filter, fields);
            if (error) throw new Error(error);
            const built = buildQueryViewQuickFilterPayload(input.name, input.filter, fields, normalizeQueryViewQuickFilterCombineLogic(input.target?.combineLogic));
            if (built.warnings.length > 0) {
                showNotification({ type: 'warning', message: built.warnings.join('；') });
            }
            return input.target ? patchQueryViewQuickFilter(viewId, input.target.id, built.payload)
                : createQueryViewQuickFilter(viewId, built.payload);
        },
        onSuccess: (saved, { target }) => {
            // 编辑保持原位置，新建追加到末尾。
            updateCachedItems((current) => current.some((item) => item.id === saved.id)
                ? current.map((item) => item.id === saved.id ? saved : item)
                : [...current, saved]);
            setEditorOpen(false);
            if (!target || selectedId === saved.id) selectQuickFilter(saved);
            showNotification({ type: 'success', message: target ? '快捷筛选已更新' : '快捷筛选已创建' });
            void queryClient.invalidateQueries({ queryKey: queryViewQuickFilterQueryKey(viewId) });
        },
        onError: (error, { target }) => notifyQuickFilterError(error, target ? '快捷筛选更新失败' : '快捷筛选创建失败'),
    });

    const deleteMutation = useMutation({
        mutationFn: (target: QueryViewQuickFilterDto) => deleteQueryViewQuickFilter(viewId, target.id),
        onSuccess: (_data, target) => {
            updateCachedItems((current) => current.filter((item) => item.id !== target.id));
            if (selectedId === target.id) selectQuickFilter(undefined);
            setDeleteTarget(undefined);
            showNotification({ type: 'success', message: '快捷筛选已删除' });
            void queryClient.invalidateQueries({ queryKey: queryViewQuickFilterQueryKey(viewId) });
        },
        onError: (error) => notifyQuickFilterError(error, '快捷筛选删除失败'),
    });

    const duplicateMutation = useMutation({
        mutationFn: (target: QueryViewQuickFilterDto) => duplicateQueryViewQuickFilter(viewId, target.id),
        onSuccess: (created) => {
            updateCachedItems((current) => [...current, created]);
            showNotification({ type: 'success', message: '快捷筛选已复制' });
            void queryClient.invalidateQueries({ queryKey: queryViewQuickFilterQueryKey(viewId) });
        },
        onError: (error) => notifyQuickFilterError(error, '快捷筛选复制失败'),
    });
    const editor = canWrite ? <QuickFilterEditor
        open={editorOpen} target={editTarget}
        fields={fields} searchUserOptions={searchUserOptions} resolveUserOptions={resolveUserOptions}
        loadFieldOptions={loadFieldOptions} submitting={saveMutation.isPending}
        onOpenChange={(next) => { if (!saveMutation.isPending) { if (next) setEditTarget(undefined); setEditorOpen(next); } }}
        onCancel={() => { if (!saveMutation.isPending) setEditorOpen(false); }}
        onSubmit={(name, filter) => saveMutation.mutate({ name, filter, target: editTarget })}
    /> : null;

    return (
        <>
            {toolbarContainer ? createPortal(editor, toolbarContainer) : editor}
            {(items.length > 0 || listQuery.isPending) && <div className="flex w-full min-w-0 items-center text-[12px]" aria-label="快捷筛选">
                <div ref={stripRef} className={QUICK_FILTER_STRIP_CLASS_NAME} role="group" aria-label="快捷筛选列表" data-testid="quick-filter-scroll-container">
                    {items.map((item) => {
                        const active = item.id === selectedId;
                        return <div key={item.id}
                            data-active={active}
                            className={`applied-filter-chip !h-6 !min-h-6 shrink-0 !p-0 ${styles.chip}`}>
                            <button type="button" aria-pressed={active} data-value={item.id}
                                className={`h-full max-w-[180px] border-0 bg-transparent px-2 text-[12px] font-normal text-inherit ${styles.toggle}`}
                                title={item.name} onClick={() => selectQuickFilter(active ? undefined : item)}><IconCheck size={12} stroke={2} aria-hidden="true" className={styles.check} /><span className="truncate">{item.name}</span></button>
                            {canWrite && <PopupMenu>
                                <PopupMenu.Trigger asChild><button type="button" aria-label={`更多快捷筛选操作：${item.name}`}
                                    className={`mr-1 inline-flex size-4 items-center justify-center rounded border-0 bg-transparent p-0 text-inherit ${styles.more}`}>
                                    <IconDotsVertical size={12} aria-hidden="true" />
                                </button></PopupMenu.Trigger>
                                <PopupMenu.Content size="sm" onCloseAutoFocus={event => {
                                    if (openingEditor.current) { event.preventDefault(); openingEditor.current = false; }
                                }} menu={[
                                    { key: 'edit', label: '编辑', icon: <IconPencil size={14} />, onClick: () => { openingEditor.current = true; setEditTarget(item); setEditorOpen(true); } },
                                    { key: 'copy', label: '复制', icon: <IconCopy size={14} />, disabled: duplicateMutation.isPending, onClick: () => duplicateMutation.mutate(item) },
                                    { key: 'delete', label: '删除', icon: <IconTrash size={14} />, disabled: deleteMutation.isPending, onClick: () => setDeleteTarget(item) },
                                ]} />
                            </PopupMenu>}
                        </div>;
                    })}
                    {listQuery.isPending && <span className="text-[var(--color-text-text-tertiary)]">加载中…</span>}
                </div>
            </div>}

            <DangerConfirmDialog
                open={Boolean(deleteTarget)}
                onOpenChange={(open) => {
                    if (!open && !deleteMutation.isPending) setDeleteTarget(undefined);
                }}
                title="删除快捷筛选"
                description={deleteTarget ? `确认删除“${deleteTarget.name}”？删除后无法恢复。` : ''}
                loading={deleteMutation.isPending}
                onConfirm={() => {
                    if (deleteTarget) deleteMutation.mutate(deleteTarget);
                }}
            />
        </>
    );
}

function QuickFilterEditor({ open, target, onOpenChange, fields, searchUserOptions, resolveUserOptions,
    loadFieldOptions, submitting, onCancel, onSubmit }: QuickFilterEditorProps) {
    const nameInput = useRef<HTMLInputElement>(null);
    const [name, setName] = useState('');
    const [filter, setFilter] = useState<FilterGroup>();
    const [filterChanged, setFilterChanged] = useState(false);
    const { nested, escapeFromNested, setNestedOpen } = useFilterPopoverLayers(open);
    useEffect(() => {
        if (!open) return;
        setName(target?.name ?? '');
        setFilter(target ? parseQueryViewQuickFilter(target) : undefined);
        setFilterChanged(false);
    }, [open, target]);
    const validationError = getFilterDraftError(filter, fields);
    const validFilter = validationError ? undefined : completeViewFilter(filter);
    const trimmedName = name.trim() || getQuickFilterDefaultName(validFilter, fields);
    const keepExistingFilter = Boolean(target) && !filterChanged;
    const canSave = Boolean(trimmedName) && (keepExistingFilter || Boolean(validFilter));
    const changeFilter = (next: FilterGroup | undefined) => { setFilter(next); setFilterChanged(true); };
    return <Popover.Root open={open} onOpenChange={(next) => {
        if (!next && (submitting || escapeFromNested.current)) return;
        onOpenChange(next);
    }}>
        <Popover.Trigger asChild><Button type="secondary" size="xs" h={32} px={12} radius={99}
            className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} leftSection={<IconPlus size={14} stroke={1.5} aria-hidden />}>
            新建快捷筛选
        </Button></Popover.Trigger>
        <Popover.Portal><Popover.Content side="bottom" align="start" sideOffset={4} collisionPadding={16}
            onOpenAutoFocus={event => { event.preventDefault(); requestAnimationFrame(() => nameInput.current?.focus()); }}
            className="advanced-filter-panel" aria-label={target ? '编辑快捷筛选' : '新建快捷筛选'}
            onFocusOutside={(event) => event.preventDefault()}
            onPointerDownOutside={(event) => { if (nested.current.size > 0 || submitting) event.preventDefault(); }}>
            <div className="advanced-filter-heading">{target ? '编辑快捷筛选' : '新建快捷筛选'}</div>
            <div className="advanced-filter-body flex flex-col gap-4">
                <Input ref={nameInput} size="sm" h={32} aria-label="快捷筛选名称" disabled={submitting} value={name} maxLength={QUERY_VIEW_QUICK_FILTER_NAME_MAX_LENGTH}
                    placeholder="快捷筛选名称（选填，默认取筛选值）" onChange={(event) => setName(event.currentTarget.value)} />
                <FilterEditingContext.Provider value={{ showErrors: false, setNestedOpen }}>
                    <AdvancedFilterBuilder fields={fields.filter((field) => !field.groupOnly)} value={filter} onChange={changeFilter}
                        searchUserOptions={searchUserOptions} resolveUserOptions={resolveUserOptions} loadFieldOptions={loadFieldOptions} />
                </FilterEditingContext.Provider>
                <p className="m-0 text-[12px] text-[var(--color-text-text-tertiary)]">每条快捷筛选独立保存，可继续新建。点击列表中的任意一条即可切换。</p>
                {validationError && !keepExistingFilter && <span role="status" className="text-[12px] text-[var(--color-text-error)]">{validationError}</span>}
            </div>
            <div className="advanced-filter-footer">
                <Button type="text" size="sm" disabled={submitting} onClick={() => changeFilter(undefined)}>清空全部条件</Button>
                <div className="flex gap-2">
                    <Button type="secondary" h={32} radius={99} disabled={submitting} onClick={onCancel}>取消</Button>
                    <Button type="primary" h={32} radius={99} loading={submitting} disabled={!canSave || submitting}
                        onClick={() => { if (canSave && !submitting) onSubmit(trimmedName, keepExistingFilter ? undefined : validFilter); }}>保存快捷筛选</Button>
                </div>
            </div>
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}
