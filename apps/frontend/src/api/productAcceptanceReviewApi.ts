import { request } from '@/utils/request';

export interface AcceptanceDiagnostic {
    kind: 'candidate' | 'selection' | 'delivery' | 'source_change' | 'identity_change'; id: string; requirementId: string; spaceId?: string;
    requirementNo: string; title: string; role?: 'owner' | 'leader'; state: string; message?: string;
    selectionId?: string; missionId?: string; reviewerId?: string; assignmentVersion: number; updatedAt: string; attempts?: number; nextAttemptAt?: string;
}
export interface AcceptanceDiagnosticsPage { entries: AcceptanceDiagnostic[]; hasMore: boolean; nextCursor?: string; }
export interface AcceptanceReviewer { value: string; label: string; userKey: string; avatarUrl?: string; }
export interface AcceptanceReviewerPage { items: AcceptanceReviewer[]; hasMore: boolean; nextCursor?: string; }
export interface AcceptanceManagementOutcome { selectionId: string; missionId?: string; spaceId?: string; mode: string; reviewerId?: string; assignmentVersion: number; existing: boolean; }
export interface ManualAcceptanceInput { requirementId: string; role: 'owner' | 'leader'; reviewerId: string; reason: string; idempotencyKey: string; }
export interface AcceptanceAssigneeOverrideInput { reviewerId: string; reason: string; expectedVersion: number; idempotencyKey: string; }
export async function getAcceptanceManagementCapabilities(signal?: AbortSignal): Promise<{canManage: boolean; canTest?: boolean; canRecoverRuns?: boolean}> {
    const { data } = await request.get<{canManage: boolean; canTest?: boolean; canRecoverRuns?: boolean}>('/api/product-acceptance-review/capabilities', { signal, skipErrorToast: true }); return data;
}
export async function getAcceptanceDiagnostics(params: {requirementId?: string; cursor?: string; pageSize?: number}, signal?: AbortSignal): Promise<AcceptanceDiagnosticsPage> {
    const { data } = await request.get<AcceptanceDiagnosticsPage>('/api/product-acceptance-review/diagnostics', { params, signal, skipErrorToast: true }); return data;
}
export async function searchAcceptanceReviewers(params: {keyword?: string; cursor?: string; pageSize?: number}, signal?: AbortSignal): Promise<AcceptanceReviewerPage> {
    const { data } = await request.get<AcceptanceReviewerPage>('/api/product-acceptance-review/reviewers', { params, signal, skipErrorToast: true }); return data;
}
export async function createManualAcceptanceReview(input: ManualAcceptanceInput): Promise<AcceptanceManagementOutcome> {
    const { data } = await request.post<AcceptanceManagementOutcome>('/api/product-acceptance-review/manual', input, { skipErrorToast: true }); return data;
}
export async function overrideAcceptanceAssignee(id: string, input: AcceptanceAssigneeOverrideInput): Promise<AcceptanceManagementOutcome> {
    const { data } = await request.put<AcceptanceManagementOutcome>(`/api/product-acceptance-review/selections/${encodeURIComponent(id)}/assignee`, input, { skipErrorToast: true }); return data;
}

export interface AcceptanceMissedSchedule {
    id: string;
    policyKey: string;
    weekStart: string;
    scheduledAt: string;
    detectedAt: string;
    reasonCode: 'timer_late' | 'worker_busy' | 'establishment_failed' | 'unobserved_plan';
    state: 'pending' | 'handled';
    version: number;
    handledBy?: string;
    handlingReason?: string;
    handledAt?: string;
}
export interface AcceptanceMissedSchedulesPage { items: AcceptanceMissedSchedule[]; hasMore: boolean; nextCursor?: string; }
export interface ResolveAcceptanceMissedScheduleInput { reason: string; expectedVersion: number; idempotencyKey: string; }
export async function getAcceptanceMissedSchedules(params: {state: 'pending' | 'handled'; cursor?: string; pageSize?: number}, signal?: AbortSignal): Promise<AcceptanceMissedSchedulesPage> {
    const {state, cursor, pageSize} = params;
    const {data} = await request.get<AcceptanceMissedSchedulesPage>('/api/product-acceptance-review/missed-schedules', {params: {state, cursor, pageSize}, signal, skipErrorToast: true});
    return data;
}
export async function resolveAcceptanceMissedSchedule(id: string, input: ResolveAcceptanceMissedScheduleInput, signal?: AbortSignal): Promise<AcceptanceMissedSchedule> {
    const {reason, expectedVersion, idempotencyKey} = input;
    const {data} = await request.put<AcceptanceMissedSchedule>(`/api/product-acceptance-review/missed-schedules/${encodeURIComponent(id)}/handling`, {reason, expectedVersion, idempotencyKey}, {signal, skipErrorToast: true});
    return data;
}

export interface RecoverableAcceptanceRun {
    id: string;
    scheduledAt: string;
    state: 'snapshotting' | 'sampled' | 'generating' | 'completed_with_errors';
    leaseUntil?: string;
}
export interface RecoverableAcceptanceRunsPage { items: RecoverableAcceptanceRun[]; nextCursor?: string; }
export interface AcceptanceRunRecoveryOutcome { runId: string; state: string; created: number; failed: number; }

export async function getRecoverableAcceptanceRuns(cursor?: string, signal?: AbortSignal): Promise<RecoverableAcceptanceRunsPage> {
    const {data} = await request.get<RecoverableAcceptanceRunsPage>('/api/product-acceptance-review/runs/recoverable', {params: {cursor}, signal, skipErrorToast: true});
    return data;
}

export async function resumeAcceptanceRun(runId: string): Promise<AcceptanceRunRecoveryOutcome> {
    const {data} = await request.post<AcceptanceRunRecoveryOutcome>('/api/product-acceptance-review/runs/resume', {runId}, {timeout: 125000, skipErrorToast: true});
    return data;
}
