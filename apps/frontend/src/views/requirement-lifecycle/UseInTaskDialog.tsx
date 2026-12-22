import { ConcentricRing as Loading } from '@/ui/ConcentricRing';
import { Button as GateButton } from '@gate/gate-ui';
import { useMemo, useState } from 'react';
import { useWorkItemsQuery, type WorkItem } from '@/api/workbenchApi';
import { Dialog, SearchInput } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { DIALOG_CLOSE_BUTTON_CLASS_NAME } from '@/ui/compactDialogStyles';
import '@/ui/dialogCloseButton.css';
import {
    buildSkillTaskQuery,
    filterSkillTaskChoices,
} from '@/views/requirement-lifecycle/skillTaskSelection';

interface UseInTaskDialogProps {
    open: boolean;
    capabilityName: string;
    description: string;
    onOpenChange: (open: boolean) => void;
    onEnterTask: (task: WorkItem) => void;
}

const taskStatusMeta: Record<string, { label: string; className: string }> = {
    in_progress: {
        label: '进行中',
        className: 'bg-[#E9F8EC] text-[#37A757]',
    },
    pending: {
        label: '待处理',
        className: 'bg-[#FFF3E6] text-[#E98220]',
    },
};

function taskTitle(task: WorkItem): string {
    const requirementTitle = task.requirement?.title?.trim();
    const workItemTitle = task.taskTitle?.trim();
    if (!requirementTitle) return workItemTitle || task.id;
    if (!workItemTitle || requirementTitle.includes(workItemTitle)) return requirementTitle;
    return `${requirementTitle} · ${workItemTitle}`;
}

export function UseInTaskDialog({
    open,
    capabilityName,
    description,
    onOpenChange,
    onEnterTask,
}: UseInTaskDialogProps) {
    const [keyword, setKeyword] = useState('');
    const [selectedTaskId, setSelectedTaskId] = useState('');
    const query = useMemo(() => buildSkillTaskQuery(), []);
    const tasksQuery = useWorkItemsQuery(query, open, true);
    const tasks = useMemo(
        () => filterSkillTaskChoices(tasksQuery.data?.list ?? [], keyword),
        [keyword, tasksQuery.data?.list],
    );
    const selectedTask = tasks.find((task) => task.id === selectedTaskId)
        ?? filterSkillTaskChoices(tasksQuery.data?.list ?? [], '').find((task) => task.id === selectedTaskId);

    const handleOpenChange = (nextOpen: boolean) => {
        if (!nextOpen) {
            setKeyword('');
            setSelectedTaskId('');
        }
        onOpenChange(nextOpen);
    };

    const handleEnterTask = () => {
        if (!selectedTask || tasksQuery.isError || tasksQuery.isFetching) return;
        onEnterTask(selectedTask);
    };

    return (
        <Dialog open={open} onOpenChange={handleOpenChange}>
            <Dialog.Content
                type="md"
                withCloseButton
                zIndex={220}
                styles={{ content: { maxWidth: 'calc(100vw - 32px)' } }}
                classNames={{
                    content: '!w-[532px] !max-w-[calc(100vw-32px)] !flex-none !rounded-[12px] !bg-[var(--color-bg-primary,var(--app-surface))]',
                    header: '!items-start !rounded-t-[12px] !bg-[var(--color-bg-primary,var(--app-surface))] !px-[32px] !pb-2 !pt-7',
                    body: '!bg-[var(--color-bg-primary,var(--app-surface))] !px-[32px] !pb-0 !pt-1',
                    close: `${DIALOG_CLOSE_BUTTON_CLASS_NAME} !mt-0`,
                }}
            >
                <Dialog.Header>
                    <div>
                        <h2 className="m-0 text-[18px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">选择任务</h2>
                        <p className="mb-0 mt-1 text-[13px] leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{description}</p>
                    </div>
                </Dialog.Header>

                <Dialog.Body>
                    <div className="mb-3 flex items-center justify-between gap-4">
                        <div className="min-w-0">
                            <div className="truncate text-[13px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{capabilityName}</div>
                            <div className="mt-1 text-[12px] leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">即将在任务中使用</div>
                        </div>
                        <SearchInput
                            size="sm"
                            value={keyword}
                            onChange={(event) => setKeyword(event.currentTarget.value)}
                            placeholder="搜索任务编号或名称"
                            iconVariant="management-list"
                            className="w-[181px] shrink-0"
                            styles={{ input: { height: 29, minHeight: 29 } }}
                        />
                    </div>

                    <p className="mb-2 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">{tasksQuery.isFetching ? '正在加载任务…' : tasksQuery.isError ? null : `共 ${tasks.length} 个未完成任务`}</p>
                    <div className="flex max-h-[184px] min-h-[184px] flex-col gap-2 overflow-y-auto">
                        {tasksQuery.isFetching && !tasksQuery.data ? (
                            <div className="flex flex-1 items-center justify-center"><Loading /></div>
                        ) : tasksQuery.isError || tasks.length === 0 ? (
                            <EmptyState className="flex-1 py-10" label={tasksQuery.isError ? '任务加载失败' : '暂无可用任务'} />
                        ) : tasks.map((task) => {
                            const selected = selectedTaskId === task.id;
                            const status = taskStatusMeta[task.status] ?? taskStatusMeta.pending;
                            return (
                                <button
                                    key={task.id}
                                    type="button"
                                    aria-pressed={selected}
                                    className={`flex min-h-14 w-full cursor-pointer items-center gap-3 rounded-lg border border-solid px-3 py-2 text-left transition-colors ${selected ? 'border-[var(--color-line-border-strong,#A0A3A7)] bg-[var(--color-bg-secondary,#F7F8F8)]' : 'border-transparent bg-[var(--color-bg-secondary,#F7F8F8)] hover:border-[var(--color-line-border-subtle,var(--app-border))]'}`}
                                    onClick={() => setSelectedTaskId(task.id)}
                                >
                                    <span className={`flex size-4 shrink-0 items-center justify-center rounded-full border border-solid ${selected ? 'border-[var(--color-text-text-primary,#070808)]' : 'border-[var(--color-line-border-strong,#D4D6D8)]'}`}>
                                        {selected ? <span className="size-2 rounded-full bg-[var(--color-text-text-primary,#070808)]" /> : null}
                                    </span>
                                    <span className="min-w-0 flex-1">
                                        <span className="block truncate text-[13px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{taskTitle(task)}</span>
                                        <span className="mt-1 block truncate text-[11px] leading-[1.3] text-[var(--color-text-text-secondary,#84888C)]">{task.requirement?.spaceName || task.node?.title || 'Codrive'}</span>
                                    </span>
                                    <span className={`shrink-0 rounded-full px-2 py-1 text-[11px] font-medium leading-none ${status.className}`}>{status.label}</span>
                                </button>
                            );
                        })}
                    </div>
                </Dialog.Body>

                <Dialog.Footer className="!flex !items-center !justify-end !gap-3 !bg-[var(--color-bg-primary,var(--app-surface))] !px-[32px] !pb-7 !pt-6">
                    <Dialog.Close>
                        <GateButton type="secondary" size="md" h={36} radius={999}>取消</GateButton>
                    </Dialog.Close>
                    <GateButton type="primary" size="md" h={36} radius={999} disabled={!selectedTask || tasksQuery.isError || tasksQuery.isFetching} onClick={handleEnterTask}>进入任务</GateButton>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    );
}
