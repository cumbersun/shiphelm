import type { WorkItemStatus } from '@/types/requirementWorkflow';
import {
    WorkItemCompletedIcon,
    WorkItemInProgressIcon,
    WorkItemPendingIcon,
} from './WorkItemStatusIcons';

export const WORK_ITEM_STATUS_OPTIONS: Array<{ value: WorkItemStatus; label: string }> = [
    { value: 'pending', label: '待处理' },
    { value: 'in_progress', label: '进行中' },
    { value: 'completed', label: '已完成' },
];

export const WORK_ITEM_STATUS_LABELS: Record<string, string> = {
    ...Object.fromEntries(WORK_ITEM_STATUS_OPTIONS.map((item) => [item.value, item.label])),
    skipped: '已跳过',
};

export function WorkItemStatusIcon({ status }: { status: WorkItemStatus | string }) {
    if (status === 'in_progress' || status === 'running') {
        return <WorkItemInProgressIcon />;
    }
    if (status === 'completed') {
        return <WorkItemCompletedIcon />;
    }
    if (status === 'skipped') {
        // 设计稿（1218:124202）没有「已跳过」这一项，保留原来的灰点；外层占满图标位，灰点保持原尺寸
        return (
            <span className="flex items-center justify-center" aria-hidden>
                <span className="inline-block size-2.5 rounded-full bg-[var(--app-status-skipped-dot)]" />
            </span>
        );
    }
    return <WorkItemPendingIcon />;
}
