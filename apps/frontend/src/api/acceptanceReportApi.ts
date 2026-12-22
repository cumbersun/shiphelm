import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { useBlockRequirementRead } from './requirementDeletion';
import { request } from '@/utils/request';

export type AcceptanceEnvironment = 'test' | 'pre_release' | 'production';

export interface AcceptanceReport {
    canCompleteWithoutReport?: boolean;
    id: string;
    workItemId: string;
    requirementId: string;
    environment: AcceptanceEnvironment;
    content: AcceptanceReportContent;
    checklistTemplateVersion: number;
    sourceWorkItemId?: string;
    sourceReportVersion?: number;
    version: number;
    submissionCount: number;
    lastSubmittedAt?: string;
    hasDraftChanges: boolean;
    bugIds: string[];
    canEdit: boolean;
    testContent?: AcceptanceReportContent;
    testBugIds?: string[];
    preReleaseContent?: EnvironmentAcceptanceContent;
    productionContent?: EnvironmentAcceptanceContent;
    submittedBy?: string;
    preReleaseSubmittedAt?: string;
    preReleaseSubmittedBy?: string;
}

export interface EnvironmentAcceptanceContent {
    schemaVersion: number;
    environment: 'pre_release' | 'production';
    versionLabel: string;
    diffFromTest?: boolean;
    differenceHtml?: string;
    /** Drafts remember explicit issue selections, including an empty selection. */
    bugSelectionExplicit?: boolean;
    scopeResults: Record<string, { passed: boolean; remark: string }>;
    conclusion: '' | 'passed' | 'conditional_passed';
    bugIds: string[];
}

export interface AcceptanceTable {
    columns: Array<{ id: string; title: string }>;
    rows: Array<{ id: string; cells: Record<string, { value: string; type: 'text' }> }>;
}

export interface AcceptanceReportContent {
    schemaVersion: number;
    environment: AcceptanceEnvironment;
    basicInfo: Record<string, string>;
    scope: { coreFlow: AcceptanceTable; keyMetrics: AcceptanceTable };
    checklist: {
        schemaVersion?: number;
        groups: Array<{ id: string; title: string; items: Array<{ id: string; text: string; sortOrder: number }> }>;
    };
    checklistResults?: Record<string, { passed: boolean | null; notApplicable?: boolean; remark: string }>;
    resultHtml: string;
    conclusion: '' | 'passed' | 'conditional_passed';
    remainingIssues: string;
}

export interface SaveAcceptanceReportInput {
    content: AcceptanceReportContent | EnvironmentAcceptanceContent;
    expectedVersion: number;
    submit: boolean;
    bugIds?: string[];
}

export interface AcceptanceReportDocument {
    id: string;
    documentType: 'ACCEPTANCE_REPORT';
    workItemId: string;
    requirementId: string;
    title: string;
    environment: AcceptanceEnvironment;
    lastSubmittedAt: string;
    updatedAt: string;
}

export function hasSubmittedAcceptanceReport(report: Pick<AcceptanceReport, 'submissionCount' | 'lastSubmittedAt'>): boolean {
    return report.submissionCount > 0 && Boolean(report.lastSubmittedAt);
}

export async function fetchAcceptanceReport(workItemId: string): Promise<AcceptanceReport> {
    const { data } = await request.get<AcceptanceReport>(`/api/acceptance-work-items/${encodeURIComponent(workItemId)}/report`);
    return data;
}

export function isAcceptanceWorkItemTitle(title: string | null | undefined): boolean {
    return ['PD验收', 'PD预发验收', 'PD线上验收'].includes(String(title ?? '').trim());
}

export function isQuickOptimizationRequirement(requirement: Pick<Requirement, 'templateName'> | undefined): boolean {
    return ['快速优化', '快速优化需求', '快速需求'].includes(requirement?.templateName?.trim() ?? '');
}

/** Quick test verification and online acceptance complete without a report. */
export function isQuickOptimizationDirectCompletionWorkItem(
    workItem: Pick<WorkItem, 'nodeTitle' | 'title'> | undefined,
    requirement: Pick<Requirement, 'templateName'> | undefined,
): boolean {
    if (!isQuickOptimizationRequirement(requirement)) return false;
    return workItem?.nodeTitle?.trim() === '测试验证'
        || (workItem?.nodeTitle?.trim() === '生产发布' && ['线上验收', 'PD线上验收'].includes(workItem.title?.trim() ?? ''));
}

/** Completion policy only; task entry and report viewing keep their existing rules. */
export function isQuickOptimizationAcceptanceCompletionWorkItem(
    workItem: Pick<WorkItem, 'nodeTitle' | 'title'> | undefined,
    requirement: Pick<Requirement, 'templateName'> | undefined,
): boolean {
    return isQuickOptimizationDirectCompletionWorkItem(workItem, requirement)
        || (isQuickOptimizationRequirement(requirement) && isAcceptanceWorkItemTitle(workItem?.title));
}

export function isAcceptanceWorkItem(workItem: Pick<WorkItem, 'title' | 'nodeTitle' | 'assigneeUserId'> | undefined, requirement: Pick<Requirement, 'members'> | undefined): boolean {
    if (!workItem) return false;
    if (isAcceptanceWorkItemTitle(workItem.title)) return true;
    if (!['测试验证', '预发验证', '生产发布'].includes(String(workItem.nodeTitle ?? '').trim())) return false;
    const assigneeUserId = String(workItem.assigneeUserId ?? '').trim();
    if (!assigneeUserId) return false;
    return (requirement?.members ?? []).some((member) => (
        String(member.roleKey ?? '').trim().toUpperCase() === 'PD'
        && member.memberType !== 'WATCHER'
        && (member.users ?? []).some((user) => String(user.userId ?? '').trim() === assigneeUserId)
    ));
}

export function useAcceptanceReportQuery(workItemId: string | undefined, enabled = true) {
    return useQuery({
        queryKey: ['acceptance-report', workItemId],
        enabled: Boolean(workItemId) && enabled,
        queryFn: () => fetchAcceptanceReport(workItemId!),
    });
}

export function useRequirementAcceptanceReportsQuery(requirementId: string, enabled = true) {
    const blocked = useBlockRequirementRead(requirementId);
    return useQuery({
        queryKey: ['requirement', requirementId, 'acceptance-reports'],
        enabled: Boolean(requirementId) && enabled && !blocked,
        queryFn: async () => {
            const { data } = await request.get<{ reports: AcceptanceReportDocument[] }>(
                `/api/requirements/${encodeURIComponent(requirementId)}/acceptance-reports`,
            );
            return data;
        },
        refetchOnWindowFocus: true,
    });
}

export function useSaveAcceptanceReportMutation(workItemId: string) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: SaveAcceptanceReportInput) => {
            const { data } = await request.put<AcceptanceReport>(`/api/acceptance-work-items/${encodeURIComponent(workItemId)}/report`, input);
            return data;
        },
        onSuccess: (report, input) => {
            queryClient.setQueryData(['acceptance-report', workItemId], report);
			if (input.submit) void queryClient.invalidateQueries({ queryKey: ['acceptance-report'] });
			void queryClient.invalidateQueries({ queryKey: ['work-item', workItemId] });
			void queryClient.invalidateQueries({ queryKey: ['requirement', report.requirementId, 'acceptance-reports'] });
        },
    });
}
