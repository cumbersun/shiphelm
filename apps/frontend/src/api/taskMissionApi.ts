import { getApiErrorCode, request } from '@/utils/request';

export type MissionPriority = 'P0' | 'P1' | 'P2' | 'P3';
export type MissionStatus = 'pending' | 'in_progress' | 'completed' | 'canceled';
export type MissionBusinessType = 'LEAD' | 'COLLABORATION';
export type MissionMemberType = 'OWNER' | 'PARTICIPANT' | 'WATCHER';

export interface MissionBusiness {
    businessId: string;
    businessType: MissionBusinessType;
}

export interface MissionMember {
    id?: string;
    userId: string;
    userKey?: string;
    username?: string;
    avatarUrl?: string | null;
    department?: string;
    isPrimary?: boolean;
    joinedAt?: number;
    memberType: MissionMemberType | '';
}

export type MissionTaskType = 'normal' | 'acceptance';
export type AcceptanceResult = 'passed' | 'conditional_passed' | 'failed' | 'not_required';
export interface MissionAcceptanceData {
    requirementId: string;
    role: 'owner' | 'leader';
    reviewerId: string;
    assignmentState: 'assigned' | 'pending_pmo';
    result: AcceptanceResult | null;
    explanation?: string;
    resultVersion: number;
    canSubmitAcceptance: boolean;
    canComplete: boolean;
    canManage: boolean;
    canEditMetadata?: boolean;
    canManageDocuments?: boolean;
}
export type AcceptanceAction = 'start' | 'complete' | 'reopen' | 'cancel' | 'restore' | 'assign_reviewer';
export interface AcceptanceActionInput {
    acceptanceAction: AcceptanceAction;
    expectedResultVersion: number;
    idempotencyKey: string;
    actionReason?: string;
    newReviewerId?: string;
    confirmMissingResult?: boolean;
}

export interface MissionData {
    spaceId: string;
    taskType?: MissionTaskType;
    acceptanceResult?: AcceptanceResult | null;
    acceptance?: MissionAcceptanceData | null;
    id: string;
    missionNo: string;
    title: string;
    description: string;
    priority: MissionPriority;
    status: MissionStatus;
    iterationId: string;
    assigneeUserId?: string;
    estimateDays: number | null;
    plannedStartAt: string | null;
    plannedEndAt: string | null;
    startedAt: string | null;
    completedAt: string | null;
    businesses: MissionBusiness[];
    members: MissionMember[];
    createdBy: string;
    creator: MissionMember;
    updatedBy: string;
    createdAt: string;
    updatedAt: string;
}

export interface MissionListData {
    list: MissionData[];
    page: number;
    pageSize: number;
    total: number;
    hasMore: boolean;
}

export interface MissionListQuery {
    taskType?: MissionTaskType;
    acceptanceResult?: AcceptanceResult | 'unselected';
    spaceId: string;
    page?: number;
    pageSize?: number;
    keyword?: string;
    priority?: MissionPriority;
    status?: MissionStatus;
    iterationId?: string;
    assigneeUserId?: string;
    businessId?: string;
}

export interface MissionWriteInput {
    title: string;
    description: string;
    priority: MissionPriority;
    status?: MissionStatus;
    iterationId: string;
    estimateDays: number | null;
    plannedStartAt: string | null;
    plannedEndAt: string | null;
    businesses: MissionBusiness[];
    members: Array<{ userId: string; memberType: MissionMemberType }>;
}

export async function listMissions(query: MissionListQuery): Promise<MissionListData> {
    const { data } = await request.get<MissionListData>('/api/missions', { params: query });
    return data;
}

export async function listAllMissions(spaceId: string): Promise<MissionData[]> {
    const list: MissionData[] = [];
    let page = 1;
    let hasMore = true;
    while (hasMore) {
        const result = await listMissions({ spaceId, page, pageSize: 100 });
        list.push(...(result.list ?? []));
        hasMore = result.hasMore;
        page += 1;
    }
    return list;
}

export async function getMission(id: string): Promise<MissionData> {
    const { data } = await request.get<MissionData>(`/api/missions/${encodeURIComponent(id)}`);
    return data;
}

export async function createMission(input: MissionWriteInput & { spaceId: string }): Promise<MissionData> {
    const { status: _status, ...payload } = input;
    const { data } = await request.post<MissionData>('/api/missions', payload);
    return data;
}

export async function patchMission(id: string, input: MissionWriteInput, options?: { skipErrorToast: true }): Promise<MissionData> {
    const url = `/api/missions/${encodeURIComponent(id)}`;
    const { data } = options
        ? await request.patch<MissionData>(url, input, options)
        : await request.patch<MissionData>(url, input);
    return data;
}

export async function deleteMission(id: string): Promise<void> {
    try {
        await request.delete(`/api/missions/${encodeURIComponent(id)}`, { skipErrorToast: true });
    } catch (error) {
        if (getApiErrorCode(error) === '403') {
            throw new Error('仅任务创建人、所属空间管理员或系统管理员可删除该任务。');
        }
        throw error;
    }
}

export interface MissionExecutionInput {
    skillIds: string[];
    agentIds?: string[];
    prompt: string;
    launchPlatform?: string;
}

export async function createMissionExecution(id: string, input: MissionExecutionInput): Promise<{ id: string }> {
    const { data } = await request.post<{ id: string }>(`/api/missions/${encodeURIComponent(id)}/tasks`, input);
    return data;
}


export async function saveMissionAcceptanceResult(id: string, input: {result: AcceptanceResult; explanation?: string; expectedVersion: number; idempotencyKey: string}): Promise<{result: AcceptanceResult; explanation?: string; resultVersion: number; changed: boolean; status?: MissionStatus}> {
    const { data } = await request.put<{result: AcceptanceResult; resultVersion: number; changed: boolean; status?: MissionStatus}>(`/api/missions/${encodeURIComponent(id)}/acceptance/result`, input, { skipErrorToast: true });
    return data;
}

export async function applyMissionAcceptanceAction(id: string, input: AcceptanceActionInput): Promise<MissionData> {
    const { data } = await request.patch<MissionData>(`/api/missions/${encodeURIComponent(id)}`, input, { skipErrorToast: true });
    return data;
}

export interface MissionAcceptanceMetadataInput {
    priority?: MissionPriority;
    estimateDays?: number | null;
    iterationId?: string;
    expectedResultVersion: number;
    idempotencyKey: string;
}
export async function patchMissionAcceptanceMetadata(id: string, input: MissionAcceptanceMetadataInput): Promise<MissionData> {
    const { data } = await request.patch<MissionData>(`/api/missions/${encodeURIComponent(id)}`, input, { skipErrorToast: true });
    return data;
}
