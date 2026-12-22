import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { IconClock } from '@/ui/icons';
import { PROPERTY_NEUTRAL_ICON_CLASS } from '@/ui/propertyPresentation';
import { CreateRequirementPriorityIcon } from '@/views/requirement-create/createRequirementSidebarIcons';
import { TASK_STATUSES, type TaskStatus } from './taskManagementModel';

export const TASK_PRIORITY_OPTIONS = [{ value: 'P0' as const, label: '紧急 P0' }, { value: 'P1' as const, label: '高 P1' }, { value: 'P2' as const, label: '中 P2' }, { value: 'P3' as const, label: '低 P3' }];
export function TaskStatusValue({ value, label }: { value: string; label?: string }) {
    return <EntityPropertyValue empty={!value && !label} icon={<IconClock size={16} stroke={1.5} className={PROPERTY_NEUTRAL_ICON_CLASS} aria-hidden />}>{TASK_STATUSES[value as TaskStatus] || label || value}</EntityPropertyValue>;
}
export function TaskPriorityValue({ value }: { value: string }) {
    const option = TASK_PRIORITY_OPTIONS.find(option => option.value === value);
    return <EntityPropertyValue empty={!value} icon={option ? <CreateRequirementPriorityIcon priority={option.value} /> : undefined}>{option?.label || value}</EntityPropertyValue>;
}
