export interface DefaultTaskRule {
    workflowId?: string;
    ruleKey: string;
    title: string;
    roleId: string;
    taskKind: 'delivery' | 'operation';
    taskSubType?: 'default' | 'review' | 'release' | null;
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export interface TemplateSummary {
    id: string;
    templateKey: string;
    name: string;
    description: string;
    version: number;
    status: string;
    isDefault: boolean;
}

export interface TemplateNodeSkill {
    id: string;
    skillId: string;
    skillKey: string;
    name: string;
    visibility?: string;
    sortOrder: number;
    isDefault: boolean;
}

export interface TemplateNode {
    id: string;
    nodeCode: string;
    title: string;
    statusText?: string;
    description: string;
    series: string;
    category?: string;
    roleId: string;
    roleKey?: string;
    nodeType: string;
    sortOrder: number;
    canSkip: boolean;
    skipTaskGeneration?: boolean;
    defaultTaskRules?: DefaultTaskRule[] | null;
    promptTemplate: string;
    phaseCode: string;
    phaseName: string;
    phaseOrder: number;
    skills?: TemplateNodeSkill[];
    defaultSkillId: string;
}

export interface TemplatePhase {
    id: string;
    phaseCode: string;
    phaseName: string;
    phaseOrder: number;
    ownerRoleId: string;
    nodes: TemplateNode[];
}

export interface TemplateDevelopmentFlow {
    defaultSkipped?: boolean;
    enabled: boolean;
    phaseCodes: string[];
}

export interface TemplateDetail extends TemplateSummary {
    developmentFlow?: TemplateDevelopmentFlow;
    phases: TemplatePhase[];
}

async function fetchTemplates(): Promise<TemplateSummary[]> {
    const { data } = await request.get<{ list: TemplateSummary[] }>('/api/requirement-templates');
    return data.list ?? [];
}

export async function fetchTemplateDetail(id: string, visibility?: string): Promise<TemplateDetail> {
    const params = new URLSearchParams();
    if (visibility) params.set('visibility', visibility);
    const query = params.toString();
    const { data } = await request.get<TemplateDetail>(`/api/requirement-templates/${id}${query ? `?${query}` : ''}`);
    return data;
}

export function useTemplatesQuery() {
    return useQuery({
        queryKey: ['requirement-templates'],
        queryFn: fetchTemplates,
    });
}

export interface CreateTemplateNodeSkillPayload {
    skillId: string;
    sortOrder?: number;
    isDefault?: boolean;
}

export interface CreateTemplateNodePayload {
    nodeCode: string;
    title: string;
    statusText?: string;
    description?: string;
    series: string;
    category?: string;
    roleId: string;
    roleKey?: string;
    nodeType?: string;
    sortOrder: number;
    canSkip?: boolean;
    skipTaskGeneration?: boolean;
    defaultTaskRules?: DefaultTaskRule[] | null;
    promptTemplate?: string;
    skills?: CreateTemplateNodeSkillPayload[];
}

export interface CreateTemplatePhasePayload {
    phaseCode: string;
    phaseName: string;
    phaseOrder: number;
    ownerRoleId?: string;
    nodes: CreateTemplateNodePayload[];
}

export interface CreateTemplatePayload {
    developmentFlow?: TemplateDevelopmentFlow;
    templateKey: string;
    name: string;
    description?: string;
    version?: number;
    status?: string;
    isDefault?: boolean;
    phases: CreateTemplatePhasePayload[];
}

async function createTemplate(payload: CreateTemplatePayload): Promise<{ id: string }> {
    const { data } = await request.post<{ id: string }>('/api/requirement-templates', payload);
    return data;
}

export type PatchTemplatePayload = {
    developmentFlow?: TemplateDevelopmentFlow;
    name?: string;
    description?: string;
    status?: string;
    isDefault?: boolean;
    phases?: CreateTemplatePhasePayload[];
};

async function patchTemplate(id: string, payload: PatchTemplatePayload): Promise<void> {
    await request.patch(`/api/requirement-templates/${id}`, payload);
}

async function deleteTemplate(id: string): Promise<void> {
    await request.delete(`/api/requirement-templates/${id}`);
}

export function usePatchTemplateMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: ({ id, payload }: { id: string; payload: PatchTemplatePayload }) =>
            patchTemplate(id, payload),
        onSuccess: (_data, { id }) => {
            qc.invalidateQueries({ queryKey: ['requirement-templates'] });
            qc.invalidateQueries({ queryKey: ['requirement-template', id] });
        },
    });
}

export function useCreateTemplateMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: createTemplate,
        onSuccess: () => {
            qc.invalidateQueries({ queryKey: ['requirement-templates'] });
        },
    });
}

export function useDeleteTemplateMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: deleteTemplate,
        onSuccess: () => {
            qc.invalidateQueries({ queryKey: ['requirement-templates'] });
        },
    });
}

export function useTemplateDetailQuery(id: string | null, visibility?: string) {
    return useQuery({
        queryKey: ['requirement-template', id, visibility],
        queryFn: () => fetchTemplateDetail(id!, visibility),
        enabled: Boolean(id),
    });
}
