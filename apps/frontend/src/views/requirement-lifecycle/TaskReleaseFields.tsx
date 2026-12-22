import { useEffect, useRef, useState } from 'react';
import dayjs from 'dayjs';
import { Select } from '@gate/gate-ui';
import { DatePicker } from 'antd';
import { TaskCalendarIcon } from './TaskCalendarIcon';
import './requirementDetailSchedule.css';
import './AssigneeScheduleRangePicker.css';
import { Monitor, ClipboardCheck } from 'lucide-react';
import { usePatchWorkItemMutation } from '@/api/workItemsApi';
import type { WorkItem, WorkItemReleaseTag } from '@/types/requirementWorkflow';
import { showErrorToast } from '@/utils/errorToast';
import { parseWorkItemScheduleDate, serializeWorkItemScheduleDate } from './workItemScheduleDate';

export function isReleaseTaskNode(title?: string | null): boolean {
    return ['需求发布', '生产发布'].includes(title?.trim() ?? '');
}

export interface ReleaseTaskValues {
    reviewResult?: WorkItem['reviewResult'];
    releaseTag?: WorkItemReleaseTag | null;
    plannedStartAt?: string | null;
    plannedEndAt?: string | null;
}

/** Both new and saved release tasks use the same controls. */
export function ReleaseTaskInputs({ value, disabled, onChange, mode = 'release' }: {
    mode?: 'release' | 'review' | 'default';
    value: ReleaseTaskValues;
    disabled?: boolean;
    onChange: (patch: Partial<ReleaseTaskValues>) => void;
}) {
    return <div data-task-row-exclude="" className={`requirement-task-operation-fields requirement-task-operation-${mode} flex items-center gap-2`}
        onClick={event => event.stopPropagation()} onKeyDown={event => event.stopPropagation()}>
        {mode === 'release' && <div className="w-[96px] shrink-0"><Select aria-label="发布端" placeholder="发布端" value={value.releaseTag ?? null}
            data={[{ value: 'FE', label: '前端' }, { value: 'APP', label: 'APP' }, { value: 'SERVER', label: '服务端' }]}
            disabled={disabled} allowDeselect={false} size="xs" h={28} w={96}
            leftSection={<Monitor size={12} aria-hidden />}
            withinPortal zIndex={1300}
            classNames={{ input: 'requirement-task-release-select !rounded-full !text-[12px]' }}
            onChange={(next: string | null) => { if (next) onChange({ releaseTag: next as WorkItemReleaseTag }); }} /></div>}
        <div className="min-w-0 flex-1"><DatePicker aria-label="截止时间" placeholder="待排期" format="MM-DD"
            className="requirement-task-date" prefix={<TaskCalendarIcon />} suffixIcon={null}
            value={parseWorkItemScheduleDate(value.plannedEndAt)}
            disabled={disabled} allowClear inputReadOnly
            getPopupContainer={() => document.body} placement="bottomRight"
            classNames={{ popup: { root: 'assignee-schedule-range-picker-dropdown' } }}
            styles={{ popup: { root: { zIndex: 1300 } } }}
            onChange={date => {
                const plannedEndAt = date ? dayjs(date).format('YYYY-MM-DD') : null;
                onChange({ ...(mode === 'release' ? { plannedStartAt: plannedEndAt } : {}), plannedEndAt });
            }} /></div>
        {mode === 'review' && <div className="w-[112px] shrink-0"><Select aria-label="评审结果" placeholder="评审结果" value={value.reviewResult ?? null}
            data={[{ value: 'passed', label: '通过' }, { value: 'failed', label: '不通过' }]}
            disabled={disabled} allowDeselect={false} size="xs" h={28} w={112}
            leftSection={<ClipboardCheck size={12} aria-hidden />} withinPortal zIndex={1300}
            classNames={{ input: '!rounded-full !text-[12px]' }}
            onChange={(next: string | null) => { if (next) onChange({ reviewResult: next as WorkItem['reviewResult'] }); }} /></div>}
    </div>;
}

export function TaskReleaseFields({ item, readOnly, mode = 'release' }: { item: WorkItem; readOnly?: boolean; mode?: 'release' | 'review' | 'default' }) {
    const mutation = usePatchWorkItemMutation();
    const saving = useRef(false);
    const [value, setValue] = useState<ReleaseTaskValues>({});
    useEffect(() => {
        setValue({ releaseTag: item.releaseTag, reviewResult: item.reviewResult, plannedEndAt: parseWorkItemScheduleDate(item.plannedEndAt)?.format('YYYY-MM-DD') ?? null });
    }, [item.id, item.releaseTag, item.reviewResult, item.plannedEndAt]);
    const save = async (patch: Partial<ReleaseTaskValues>) => {
        if (readOnly || saving.current) return;
        saving.current = true;
        try {
            await mutation.mutateAsync({ id: item.id, patch: {
                ...('releaseTag' in patch ? { release_tag: patch.releaseTag } : {}),
                ...('reviewResult' in patch ? { review_result: patch.reviewResult } : {}),
                ...('plannedStartAt' in patch ? { planned_start_at: serializeWorkItemScheduleDate(patch.plannedStartAt, 'start') } : {}),
                ...('plannedEndAt' in patch ? { planned_end_at: serializeWorkItemScheduleDate(patch.plannedEndAt, 'end') } : {}),
            } });
            setValue(previous => ({ ...previous, ...patch }));
        } catch (error) {
            showErrorToast(error, mode === 'review' ? '评审信息更新失败' : '发布信息更新失败');
        } finally {
            saving.current = false;
        }
    };
    return <ReleaseTaskInputs mode={mode} value={value} disabled={readOnly || mutation.isPending} onChange={patch => { void save(patch); }} />;
}
