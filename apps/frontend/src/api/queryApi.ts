import { request } from '@/utils/request';

// ── request types ─────────────────────────────────────────────────────────────

export interface AIQueryFilters {
    status?: string[];           // e.g. ["IN_PROGRESS","PENDING"]
    priority?: string[];         // e.g. ["P0","P1"]
    assignee?: string;           // "me" or user_id
    actor?: string;              // for audit_logs: "me" or user_id
    deadline_before?: string;    // YYYY-MM-DD
    deadline_after?: string;
    created_after?: string;
    keyword?: string;            // title fuzzy search
    name?: string;               // for users: name fuzzy
    resource_type?: string;      // for audit_logs
    space?: string;              // 空间名关键词（模糊）— requirements 过滤 / projects 过滤
    /** F25：按需求编号精确取（REQ-xxxx，多个用逗号分隔）。与 keyword 是两个字段——
     *  keyword 是标题模糊搜索，历史调用方都按这个语义在用，不能把编号混进去。 */
    requirement_no?: string;
}

export interface AIQuerySort {
    field: 'deadline' | 'priority' | 'updated_at' | 'created_at';
    order: 'asc' | 'desc';
}

export type AIQueryEntity = 'requirements' | 'requirement_nodes' | 'audit_logs' | 'users' | 'projects' | 'spaces';

export interface AIQueryRequest {
    entity: AIQueryEntity;
    filters?: AIQueryFilters;
    include?: string[];   // "assignee_info" | "requirement_nodes" | "requirement_info" | "space_info"
    sort?: AIQuerySort;
    limit?: number;       // default 20, max 50
}

export interface AIBatchQueryItem extends AIQueryRequest {
    alias: string;
}

// ── response types ────────────────────────────────────────────────────────────

export interface AIQueryResult {
    entity: string;
    total: number;
    items: Record<string, unknown>[];
}

export interface AIQueryResponse {
    code: number;
    message: string;
    data: AIQueryResult;
}

export interface AIBatchQueryResponse {
    code: number;
    message: string;
    data: Record<string, AIQueryResult>;
}

// ── API calls ─────────────────────────────────────────────────────────────────

export async function aiQuery(req: AIQueryRequest, signal?: AbortSignal): Promise<AIQueryResult> {
    const { data } = await request.post<AIQueryResult>('/api/query', req, { signal });
    return data;
}

export async function aiBatchQuery(
    queries: AIBatchQueryItem[],
    signal?: AbortSignal,
): Promise<Record<string, AIQueryResult>> {
    const { data } = await request.post<Record<string, AIQueryResult>>('/api/query/batch', { queries }, { signal });
    return data;
}
