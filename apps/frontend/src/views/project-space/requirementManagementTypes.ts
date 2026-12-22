import type { AvatarStackItem } from '@/ui/AvatarStack';
import type { RequirementDisplayValue } from '@/components/advanced-entity/requirementMultiValueModel';
import type { Priority, RequirementMemberRole } from '@/types/requirementWorkflow';
import type { QueryViewNodeSchedule } from '@/components/advanced-entity/queryViewPageModel';

export type RequirementManagementStatus =
    | 'in_progress'
    | 'completed'
    | 'terminated'
    | 'suspended';

export type RequirementManagementRow = {
    id: string;
    requirementNo?: string;
    title: string;
    summary?: string;
    projectName: string;
    projectId?: string;
    status: RequirementManagementStatus;
    statusText: string;
    priority: Priority;
    PM: string;
    PD: string;
    DEV: string;
    QC: string;
    members?: RequirementMemberRole[];
    nodeSchedules?: QueryViewNodeSchedule[];
    createdAt?: number;
    updatedAt: number;
    creatorId: string;
    participantIds: string[];
    watcherIds: string[];
    favoriteUserIds: string[];
    queryPeopleValues?: Record<string, AvatarStackItem[]>;
    queryTimeValues?: Record<string, unknown>;
    queryMultiValues?: Record<string, RequirementDisplayValue[]>;
    queryColumnValues?: Record<string, string>;
    businessIds?: string[];
};
