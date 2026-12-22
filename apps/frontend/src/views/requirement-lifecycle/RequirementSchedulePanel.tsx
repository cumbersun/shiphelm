import { appMessage } from '@/utils/appMessage';
import { GanttSkeleton } from '@/ui/ContentSkeletons';
import { useMemo, useState, type CSSProperties } from 'react';
import { useDebounce } from 'ahooks';
import {
    Avatar as GateAvatar,
    Button as GateButton,
    Input as GateInput,
    SearchSelect as GateSearchSelect,
} from '@gate/gate-ui';
import { useUsersQuery } from '@/api/requirementApi';
import { usePatchWorkItemMutation, useWorkItemsQuery } from '@/api/workItemsApi';
import type { Requirement } from '@/types/requirementWorkflow';
import { Dialog } from '@/ui';
import { useSearchBoxAutoFocusClass } from '@/ui/SidebarUserSelect';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { RequirementScheduleGantt, type RequirementScheduleEditField, type ScheduleGanttScale } from './RequirementScheduleGantt';
import {
    buildRequirementScheduleGanttModelFromWorkItems,
    buildWorkItemSchedulePatchFromTaskDateChange,
    type ScheduleTaskDateChange,
} from './RequirementScheduleGanttModel';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';

const DEFAULT_SCHEDULE_DIALOG_Z_INDEX = 1100;

interface RequirementSchedulePanelProps {
    req: Requirement;
    selectedCardId?: string;
    enabled?: boolean;
    className?: string;
    fillContainer?: boolean;
    ganttScale?: ScheduleGanttScale;
    /** Dialog z-index; should sit above parent drawers when embedded. */
    dialogZIndex?: number;
}

interface AssigneeSelectOption {
    value: string;
    label: string;
    username: string;
    userKey?: string;
    avatarUrl?: string;
}

export function RequirementSchedulePanel({
    req,
    selectedCardId,
    enabled = true,
    className,
    fillContainer = false,
    ganttScale,
    dialogZIndex = DEFAULT_SCHEDULE_DIALOG_Z_INDEX,
}: RequirementSchedulePanelProps) {
    const [resetVersion, setResetVersion] = useState(0);
    const [editingTaskId, setEditingTaskId] = useState<string | null>(null);
    const [editingField, setEditingField] = useState<RequirementScheduleEditField | null>(null);
    const [titleDraft, setTitleDraft] = useState('');
    const [assigneeDraft, setAssigneeDraft] = useState<string | undefined>();
    const [assigneeSearchInput, setAssigneeSearchInput] = useState('');
    const debouncedAssigneeKeyword = useDebounce(assigneeSearchInput, { wait: 300 });
    const assigneeKeyword = debouncedAssigneeKeyword.trim();
    const hasAssigneeKeyword = assigneeKeyword.length > 0;
    const workItemsQuery = useWorkItemsQuery(
        {
            requirementId: req.id,
            workItemType: 'requirement',
            sortBy: 'planned_start_at',
            sortOrder: 'asc',
            limit: 500,
        },
        enabled && Boolean(req.id),
    );
    const { data: pagedUsersData, isLoading: isPagedUsersLoading } = useUsersQuery({
        status: 'ACTIVE',
        page: 1,
        pageSize: 20,
    });
    const { data: searchedUsersData, isFetching: isSearchFetching } = useUsersQuery(
        { status: 'ACTIVE', keyword: assigneeKeyword },
        { enabled: hasAssigneeKeyword },
    );
    const patchWorkItem = usePatchWorkItemMutation();
    const model = useMemo(
        () => buildRequirementScheduleGanttModelFromWorkItems(req, workItemsQuery.data?.items ?? []),
        [req, workItemsQuery.data?.items],
    );
    const editingTask = useMemo(
        () => model.tasks.find((task) => task.id === editingTaskId) ?? null,
        [editingTaskId, model.tasks],
    );
    const { orderOptions: orderAssigneeOptions, rememberPicks: rememberAssigneePicks } = useUserPickerOrder();
    // 原生 SearchSelect 的 triggerSearchBoxFocus 点开后不会把焦点移进下拉搜索框，这里按展开状态补聚焦
    const [assigneeDropdownOpened, setAssigneeDropdownOpened] = useState(false);
    const assigneeFocusClass = useSearchBoxAutoFocusClass(assigneeDropdownOpened);
    const assigneeOptions = useMemo(() => {
        const list = hasAssigneeKeyword ? searchedUsersData?.list : pagedUsersData?.list;
        const map = new Map<string, AssigneeSelectOption>();
        for (const user of list ?? []) {
            map.set(user.id, {
                value: user.id,
                label: `${user.username}${user.userKey ? ` (${user.userKey})` : ''}`,
                username: user.username,
                userKey: user.userKey,
                avatarUrl: user.avatarUrl || undefined,
            });
        }
        for (const item of workItemsQuery.data?.items ?? []) {
            const userId = item.assigneeUserId?.trim();
            if (!userId || map.has(userId)) continue;
            map.set(userId, {
                value: userId,
                label: item.assigneeName || item.assigneeUserKey || userId,
                username: item.assigneeName || item.assigneeUserKey || userId,
                userKey: item.assigneeUserKey,
                avatarUrl: item.assigneeAvatarUrl || undefined,
            });
        }
        return orderAssigneeOptions([...map.values()], {
            selectedIds: assigneeDraft ? [assigneeDraft] : [],
            searching: hasAssigneeKeyword,
            fromRecent: (recent) => ({ ...recent, username: recent.label }),
        });
    }, [assigneeDraft, hasAssigneeKeyword, orderAssigneeOptions, pagedUsersData?.list, searchedUsersData?.list, workItemsQuery.data?.items]);
    const assigneeSelectLoading = hasAssigneeKeyword ? isSearchFetching : isPagedUsersLoading;
    const fieldEditorOpen = Boolean(editingTask && editingField);
    const dropdownZIndex = dialogZIndex + 20;
    const scheduleDialogStyles = {
        overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
        content: {
            flex: '0 1 420px',
            width: 420,
            maxWidth: 'calc(100vw - 32px)',
            borderRadius: 8,
            background: 'var(--color-layer-1,var(--app-surface))',
            padding: 0,
            overflow: 'visible',
        },
        header: {
            minHeight: 0,
            padding: '20px 16px 0',
            background: 'var(--color-layer-1,var(--app-surface))',
            borderTopLeftRadius: 8,
            borderTopRightRadius: 8,
            alignItems: 'center',
        },
        title: {
            margin: 0,
            fontSize: 16,
            lineHeight: 1.3,
            fontWeight: 600,
            color: 'var(--color-text-text-primary,var(--app-text))',
        },
        close: {
            width: 16,
            height: 21,
            marginTop: 0,
            color: 'var(--color-icon-icon-primary,var(--color-text-text-primary,var(--app-text)))',
        },
        body: { padding: 0, overflow: 'visible' },
    } as const;

    const handleTaskDateChange = async (change: ScheduleTaskDateChange) => {
        const patch = buildWorkItemSchedulePatchFromTaskDateChange(model, change);
        if (!patch) {
            appMessage.warning('未找到对应任务');
            setResetVersion((value) => value + 1);
            return;
        }
        try {
            await patchWorkItem.mutateAsync({
                id: patch.workItemId,
                patch: {
                    planned_start_at: patch.plannedStartAt,
                    planned_end_at: patch.plannedEndAt,
                },
            });
            appMessage.success('排期已更新');
            setResetVersion((value) => value + 1);
        } catch (error) {
            const msg = error instanceof Error ? error.message : '排期更新失败';
            appMessage.error(msg);
            setResetVersion((value) => value + 1);
        }
    };

    const openFieldEditor = (taskId: string, field: RequirementScheduleEditField) => {
        const task = model.tasks.find((item) => item.id === taskId);
        if (!task) return;
        setEditingTaskId(taskId);
        setEditingField(field);
        setTitleDraft(task.taskTitle);
        setAssigneeDraft(task.assigneeUserId || undefined);
        setAssigneeSearchInput('');
    };

    const closeFieldEditor = () => {
        setEditingTaskId(null);
        setEditingField(null);
        setTitleDraft('');
        setAssigneeDraft(undefined);
        setAssigneeSearchInput('');
    };

    const handleSaveField = async () => {
        if (!editingTask || !editingField) return;
        if (editingField === 'title') {
            const title = titleDraft.trim();
            if (!title) {
                appMessage.warning('请输入任务名称');
                return;
            }
            try {
                await patchWorkItem.mutateAsync({
                    id: editingTask.workItemId,
                    patch: { title },
                });
                appMessage.success('任务名称已更新');
                closeFieldEditor();
            } catch (error) {
                const msg = error instanceof Error ? error.message : '任务名称更新失败';
                appMessage.error(msg);
            }
            return;
        }

        if (!assigneeDraft) {
            appMessage.warning('请选择负责人');
            return;
        }
        try {
            await patchWorkItem.mutateAsync({
                id: editingTask.workItemId,
                patch: { assignee_user_id: assigneeDraft },
            });
            appMessage.success('负责人已更新');
            closeFieldEditor();
        } catch (error) {
            const msg = error instanceof Error ? error.message : '负责人更新失败';
            appMessage.error(msg);
        }
    };

    return (
        <div className={className}>
            {workItemsQuery.isLoading ? (
                <GanttSkeleton />
            ) : workItemsQuery.isError ? (
                <div className="rounded-md border border-solid border-[var(--app-status-terminated-border)] bg-[var(--app-status-terminated-bg)] px-3 py-4 text-[12px] text-[var(--app-status-terminated-text)]">
                    需求排期加载失败
                </div>
            ) : (
                <RequirementScheduleGantt
                    model={model}
                    selectedCardId={selectedCardId}
                    readonly={patchWorkItem.isPending}
                    resetVersion={resetVersion}
                    fillContainer={fillContainer}
                    scale={ganttScale}
                    onTaskFieldEdit={openFieldEditor}
                    onTaskDateChange={(change) => { void handleTaskDateChange(change); }}
                />
            )}
            <Dialog
                open={fieldEditorOpen}
                onOpenChange={(open) => {
                    if (!open && !patchWorkItem.isPending) closeFieldEditor();
                }}
            >
                <Dialog.Content
                    type="xs"
                    title={editingField === 'assignee' ? '编辑负责人' : '编辑任务名称'}
                    withCloseButton
                    zIndex={dialogZIndex}
                    closeOnClickOutside={!patchWorkItem.isPending}
                    closeOnEscape={!patchWorkItem.isPending}
                    style={{ '--gui-modal-size': '420px' } as CSSProperties}
                    classNames={{ close: '[&_span]:hidden' }}
                    styles={scheduleDialogStyles}
                >
                    <Dialog.Body className="overflow-visible px-4 pb-2 pt-2">
                        {editingField === 'assignee' ? (
                            <GateSearchSelect
                                size="md"
                                h={40}
                                value={assigneeDraft ?? null}
                                data={assigneeOptions.map((option) => ({ value: option.value, label: option.username }))}
                                withSearchBox
                                triggerSearchBoxFocus
                                searchPlaceholder="搜索成员"
                                disableInternalSearch
                                popoverWidth={360}
                                maxDropdownHeight={280}
                                withinPortal
                                zIndex={dropdownZIndex}
                                dropdownPosition="bottom-start"
                                renderOption={({ option }) => {
                                    const optionValue = typeof option === 'string' ? option : option.value;
                                    const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                                    const data = assigneeOptions.find((itemOption) => itemOption.value === optionValue);
                                    const avatarUrl = data?.avatarUrl;
                                    const label = data?.username || optionLabel;
                                    return (
                                        <span className="inline-flex min-w-0 items-center gap-1.5">
                                            <GateAvatar size={20} src={avatarUrl || null} name={label} rounded autoContrast className="shrink-0">
                                                {!avatarUrl && label.slice(0, 1)}
                                            </GateAvatar>
                                            <OverflowTooltipText className="min-w-0 truncate">{label}</OverflowTooltipText>
                                        </span>
                                    );
                                }}
                                loading={assigneeSelectLoading}
                                searchBoxLoading={assigneeSelectLoading}
                                placeholder="请选择负责人"
                                onSearchChange={setAssigneeSearchInput}
                                classNames={{ dropdown: assigneeFocusClass }}
                                onDropdownOpen={() => setAssigneeDropdownOpened(true)}
                                onDropdownClose={() => {
                                    setAssigneeDropdownOpened(false);
                                    setAssigneeSearchInput('');
                                }}
                                onChange={(value: string | null) => {
                                    const selected = assigneeOptions.find((option) => option.value === value);
                                    if (value && selected) {
                                        rememberAssigneePicks([value], [{ value, label: selected.username, avatarUrl: selected.avatarUrl }]);
                                    }
                                    setAssigneeDraft(value || undefined);
                                }}
                                className="w-full"
                            />
                        ) : (
                            <GateInput
                                size="md"
                                h={40}
                                value={titleDraft}
                                maxLength={80}
                                autoFocus
                                placeholder="请输入任务名称"
                                onChange={(event) => setTitleDraft(event.target.value)}
                                onKeyDown={(event) => {
                                    if (event.key === 'Enter') void handleSaveField();
                                }}
                            />
                        )}
                    </Dialog.Body>
                    <Dialog.Footer className="flex w-full shrink-0 items-start gap-3 rounded-b-lg bg-[var(--color-layer-1,var(--app-surface))] p-4">
                        <GateButton
                            type="secondary"
                            size="md"
                            h={40}
                            radius={99}
                            fullWidth
                            disabled={patchWorkItem.isPending}
                            onClick={closeFieldEditor}
                        >
                            取消
                        </GateButton>
                        <GateButton
                            type="primary"
                            size="md"
                            h={40}
                            radius={99}
                            fullWidth
                            loading={patchWorkItem.isPending}
                            onClick={() => { void handleSaveField(); }}
                        >
                            保存
                        </GateButton>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>
        </div>
    );
}
