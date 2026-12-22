/** Mirrors the Go backend inner API request/response shapes. */

export interface TaskSkillSummary {
    id: string;
    name: string;
    skill_key: string;
}

export interface TaskNexusContext {
    provider: string;
    external_id: string;
    fallback_external_ids?: string[];
    mode: string;
    query_hints?: Record<string, string>;
}

export interface TaskBusinessObjectRef {
    object_type: string;
    object_id: string;
}

export interface TaskBusinessRelation {
    source_type: string;
    source_id: string;
    type: string;
    target_type: string;
    target_id: string;
}

export interface TaskBusinessContext {
    object_type: string;
    object_id: string;
    primary_object_type?: string;
    primary_object_id?: string;
    work_item_id?: string;
    bug_id?: string;
    requirement_id?: string;
    requirement_node_id?: string;
    project_id?: string;
    space_id?: string;
    space_name?: string;
    parent_object_type?: string;
    parent_object_id?: string;
    related_objects?: TaskBusinessObjectRef[];
    relations?: TaskBusinessRelation[];
}

export interface TaskDetail {
    id: string;
    requirement_id?: string;
    requirement_node_id?: string;
    work_item_id?: string;
    card_id?: string;
    requirement_title: string;
    requirement_description: string;
    skill_id: string;
    skill_ids: string[];
    skills: TaskSkillSummary[];
    skill_key: string;
    skill_name: string;
    skill_display_name: string;
    skill_download_url?: string;
    prompt_template: string;
    expected_output: string;
    status: string;
    status_note: string;
    result_text: string;
    summary: string;
    created_at: number;
    updated_at: number;
    opened_at: number;
    started_at: number;
    completed_at: number;
    failed_at: number;
    metadata: Record<string, unknown>;
    attachments: Array<Record<string, unknown>>;
    workspace_hint: string;
    nexus_context?: TaskNexusContext | null;
    business_context?: TaskBusinessContext | null;
}

export interface BackendEnvelope<T> {
    code: number;
    message: string;
    data: T;
}

export interface McpTaskPayload {
    id: string;
    requirement_title: string;
    requirement_id?: string;
    requirement_node_id?: string;
    card_id?: string;
    skill_id?: string;
    skill_key?: string;
    skill_name?: string;
    expected_output?: string;
    nexus_context: TaskNexusContext | null;
    business_context: TaskBusinessContext | null;
}

export interface UpdateTaskStatusRequest {
    taskId: string;
    status: 'opened' | 'running' | 'failed';
    note?: string;
}

export interface UpdateTaskStatusResponse {
    task_id: string;
    status: string;
}

export interface SubmitTaskResultRequest {
    taskId: string;
    resultText: string;
    summary: string;
    metadata?: Record<string, unknown>;
}

export interface SubmitTaskResultResponse {
    task_id: string;
    status: string;
}

export interface SkillContentResponse {
    skillId: string;
    skillKey: string;
    content: string;
    source?: string;
}
