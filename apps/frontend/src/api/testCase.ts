import { useMutation, useQuery, useQueryClient, type UseQueryOptions } from '@tanstack/react-query';
import { request, type ApiRequestError } from '@/utils/request';

/**
 * 用例管理平台 API：模块树 / 用例集 / 回收站 / 脑图 / 版本与发布 / 导入（批次一），
 * 个人草稿三级保存 / 结构移动 / 字段规则 / 评审 / 提案 / 变更摘要（批次二）。
 * 全部端点挂 /api 前缀，统一信封 {code,message,data} 由 request 拦截器解包；
 * 错误码→文案的集中映射见 src/views/test-case/enums.ts（getCaseErrorMessage）。
 */

export type CaseCatalogType = 'REQUIREMENT' | 'BASELINE';
export type CaseSetStatus = 'DRAFT' | 'ACTIVE' | 'ARCHIVED';
export type CaseEffectiveReviewStatus = 'NONE' | 'IN_REVIEW' | 'NEED_FIX' | 'APPROVED';
export type CaseLifecycle = 'DRAFT' | 'ACTIVE' | 'DEPRECATED';
export type CaseImportSource = 'MARKDOWN' | 'MEEGLE' | 'QCINFRA';
/** 导入批次状态：PARSING → PREVIEW|FAILED；confirm 后 DONE|AWAITING_RESOLUTION */
export type CaseImportBatchStatus = 'PARSING' | 'PREVIEW' | 'IMPORTING' | 'FAILED' | 'DONE' | 'AWAITING_RESOLUTION';
export type CaseImportItemResult = 'CREATED' | 'UPDATED' | 'PENDING_FIX' | 'CONFLICT' | 'FAILED';

// ===== 模块树 =====

export interface CaseModuleNode {
    id: string;
    parent_id?: string;
    name: string;
    is_system: boolean;
    version: number;
    business_id: string;
}

export interface CaseModuleListQuery {
    space_id: string;
    business_id?: string;
    catalog_type?: CaseCatalogType;
}

export interface CreateCaseModuleInput {
    space_id: string;
    business_id: string;
    catalog_type?: CaseCatalogType;
    parent_id?: string | null;
    name: string;
}

export interface CaseModuleDeleteCheck {
    children_count: number;
    case_set_count: number;
}

// ===== 用例集 =====

export interface CaseSetItem {
    id: string;
    space_id: string;
    business_id: string;
    module_id: string;
    catalog_type: CaseCatalogType;
    requirement_id?: string;
    name: string;
    /** 展示字段（后端按列表项补齐）：关联需求编号/标题、业务线名、负责人姓名。 */
    requirement_no?: string;
    requirement_title?: string;
    business_name?: string;
    owner_id?: string;
    owner_name?: string;
    status: CaseSetStatus;
    effective_review_status: CaseEffectiveReviewStatus;
    active_case_count: number;
    /** 含草稿/废弃的总用例数（与脑图节点数一致）。 */
    total_case_count?: number;
    approved_effective_count: number;
    head_version: number;
    commit_seq: number;
    last_published_commit_seq: number;
    has_unpublished_changes: boolean;
    blocking_op?: string;
    /** md 真源集合（§21）：doc_key 推送标识；markdown_version 当前 md 版本（缺省/0 = 结构化集合）。 */
    doc_key?: string;
    markdown_format?: CaseMarkdownFormat;
    markdown_version?: number;
    version: number;
    created_by?: string;
    updated_at: string;
}

export interface CaseSetListQuery {
    space_id: string;
    business_id?: string;
    catalog_type?: CaseCatalogType;
    module_id?: string;
    requirement_id?: string;
    keyword?: string;
    status?: CaseSetStatus;
    page?: number;
    page_size?: number;
}

export interface CaseSetListResponse {
    items: CaseSetItem[];
    total: number;
    restricted_count?: number;
}

export interface CreateCaseSetInput {
    space_id: string;
    business_id: string;
    catalog_type?: CaseCatalogType;
    module_id?: string;
    requirement_id?: string;
    name: string;
    owner_id?: string;
}

export interface PatchCaseSetInput {
    name?: string;
    owner_id?: string;
    base_version: number;
}

// ===== 回收站 =====

export interface CaseRecycleItem {
    id: string;
    type: 'set' | 'case';
    name: string;
    set_id?: string;
    business_id: string;
    deleted_at: string;
    deleted_by?: string;
}

// ===== 脑图 =====

export interface CaseStep {
    sid: string;
    step: string;
    expected: string;
}

export interface CaseData {
    title: string;
    precondition: string;
    test_object: string;
    test_type: string;
    level: string;
    steps: CaseStep[];
    custom_fields: Record<string, string>;
    tags: string[];
}

export interface CaseGraphGroup {
    id: string;
    parent_id?: string;
    name: string;
    description?: string;
    sort_key: string;
}

export interface CaseGraphCase {
    id: string;
    group_id?: string;
    display_no: number;
    data: CaseData;
    lifecycle: CaseLifecycle;
    review_state: string;
    effective_review_state: string;
    case_version: number;
    content_hash: string;
    sort_key: string;
    external_source?: string;
    external_id?: string;
    /** 用例文档图谱专有：用例原文块（集合图谱为空） */
    raw?: string;
    /** md 集合：该用例最近一次内容变化所在的版本及其时间（按版本链 diff 得出，脑图日期筛选用） */
    updated_at?: string;
    updated_version?: number;
}

export interface CaseGraphResponse {
    set: CaseSetItem;
    /** markdown：md 真源集合读时解析（§21），version 为 md 版本。 */
    view: 'working' | 'published' | 'markdown';
    version: number;
    groups: CaseGraphGroup[];
    cases: CaseGraphCase[];
    next_cursor?: string;
    truncated?: boolean;
}

export interface CaseSetVersionItem {
    version: number;
    created_by?: string;
    created_at: string;
    /** md 真源集合的版本附带：来源（推送/编辑/回滚）、解析到的用例数、推送脚本操作人、原文 sha256。 */
    source?: 'import' | 'edit' | 'rollback';
    case_count?: number;
    operator?: string;
    content_sha256?: string;
}

// ===== 导入 =====

export interface CreateCaseImportInput {
    source: CaseImportSource;
    content?: string;
    source_ref?: string;
    set_id?: string;
    new_set?: CreateCaseSetInput;
}

export interface CaseImportStats {
    total?: number;
    created?: number;
    conflict?: number;
    pending_fix?: number;
    error?: string;
}

export interface CaseImportStatus {
    id: string;
    status: CaseImportBatchStatus;
    source: CaseImportSource;
    set_id?: string;
    stats?: CaseImportStats;
    created_at: string;
    updated_at: string;
}

export interface CaseImportPreviewItem {
    idx: number;
    external_id?: string;
    group_path?: string[];
    data: CaseData;
    result: CaseImportItemResult;
    warnings?: string[];
}

export interface CaseImportPreview {
    id: string;
    status: CaseImportBatchStatus;
    stats?: CaseImportStats;
    items: CaseImportPreviewItem[];
}

export interface CaseImportConfirmResult {
    id: string;
    status: CaseImportBatchStatus;
    created: number;
    conflicts: number;
    pending_fix: number;
}

// ===== 个人草稿（三级保存：autosave → 保存=提交 → 发布） =====

export type CaseDraftOpKind = 'CREATE' | 'UPDATE' | 'DELETE';

export interface CaseDraftOp {
    op: CaseDraftOpKind;
    base_version?: number;
    /** CREATE/移动草稿用例的归属：既有分组 id 或 new_groups 的 temp_id；省略=根 */
    group_id?: string;
    data: CaseData;
    delete_reason?: string;
}

export interface CaseDraftNewGroup {
    temp_id: string;
    name: string;
    /** 既有分组 id 或其他 temp_id；省略=一级分组 */
    parent_id?: string;
}

export interface CaseDraftPatch {
    ops: Record<string, CaseDraftOp>;
    new_groups?: CaseDraftNewGroup[];
}

export interface CaseDraftResponse {
    patch: CaseDraftPatch;
    draft_rev: number;
    structure_base_version: number;
    updated_at?: string;
}

/** merge 冲突项：conflicts 为元素级三方冲突数组或 {stored_op,incoming_op} 操作分歧。 */
export interface CaseDraftMergeConflict {
    key: string;
    conflicts: unknown;
}

export interface CaseDraftMergeResponse {
    patch: CaseDraftPatch;
    draft_rev: number;
    conflicts?: CaseDraftMergeConflict[];
}

/** 三方合并的元素级冲突（与后端 casemerge.Conflict 对齐）。 */
export interface CaseMergeConflictEntry {
    element: string;
    key: string;
    base: string;
    mine: string;
    theirs: string;
}

export interface CaseMergeResult {
    merged?: CaseData;
    conflicts?: CaseMergeConflictEntry[];
    detail?: unknown;
    clean?: boolean;
}

export interface CaseFieldViolation {
    key: string;
    code: string;
    message: string;
    valid_values?: string[];
}

export type CaseCommitConflictKind = 'MERGE' | 'FIELD_VALIDATION' | 'NOT_FOUND' | 'EXTERNAL_ID' | 'TAG_UNKNOWN';

export interface CaseCommitConflictItem {
    case_id: string;
    kind: CaseCommitConflictKind;
    merge?: CaseMergeResult;
    violations?: CaseFieldViolation[];
    /** TAG_UNKNOWN 的未知标签清单（后端 DTO 暂未回传时为空） */
    tags?: string[];
}

export interface CaseDraftCommitResult {
    commit_seq?: number;
    created?: string[];
    updated?: string[];
    deleted?: string[];
    merged?: Record<string, unknown>;
    display_no?: Record<string, number>;
    new_ids?: Record<string, string>;
    /** 非空 = 整体未落库 */
    conflicts?: CaseCommitConflictItem[];
    draft_rev: number;
}

export async function fetchCaseDraft(setId: string): Promise<CaseDraftResponse> {
    const { data } = await request.get<CaseDraftResponse>(`/api/case-sets/${encodeURIComponent(setId)}/draft`, { skipErrorToast: true });
    return { ...data, patch: { ops: data.patch?.ops ?? {}, new_groups: data.patch?.new_groups ?? [] } };
}

export async function putCaseDraft(setId: string, draftRev: number, patch: CaseDraftPatch, structureBaseVersion?: number): Promise<CaseDraftResponse> {
    const { data } = await request.put<CaseDraftResponse>(
        `/api/case-sets/${encodeURIComponent(setId)}/draft`,
        structureBaseVersion ? { patch, structure_base_version: structureBaseVersion } : { patch },
        { skipErrorToast: true, headers: { 'If-Match': String(draftRev) } },
    );
    return data;
}

export async function mergeCaseDraft(setId: string, patch: CaseDraftPatch): Promise<CaseDraftMergeResponse> {
    const { data } = await request.post<CaseDraftMergeResponse>(
        `/api/case-sets/${encodeURIComponent(setId)}/draft/merge`,
        { patch },
        { skipErrorToast: true },
    );
    return { ...data, patch: { ops: data.patch?.ops ?? {}, new_groups: data.patch?.new_groups ?? [] } };
}

export async function discardCaseDraft(setId: string): Promise<void> {
    await request.delete(`/api/case-sets/${encodeURIComponent(setId)}/draft`, { skipErrorToast: true });
}

export async function commitCaseDraft(setId: string, input: { case_ids?: string[]; reason?: string } = {}): Promise<CaseDraftCommitResult> {
    const { data } = await request.post<CaseDraftCommitResult>(
        `/api/case-sets/${encodeURIComponent(setId)}/draft/commit`,
        input,
        { skipErrorToast: true },
    );
    return data;
}

/** 结构移动（不经草稿，立即生效）：group_id 空串=根、省略=保持；after_id 省略=目标分组首位。 */
export async function moveCase(caseId: string, input: { group_id?: string; after_id?: string; base_version: number }): Promise<void> {
    await request.post(`/api/cases/${encodeURIComponent(caseId)}/move`, input, { skipErrorToast: true });
}

// ===== 既有分组改名 / 删除（2026-11-25：和移动用例一样立即生效，不进草稿） =====

export async function renameCaseGroup(groupId: string, name: string): Promise<CaseGraphGroup> {
    const { data } = await request.patch<CaseGraphGroup>(`/api/case-groups/${encodeURIComponent(groupId)}`, { name }, { skipErrorToast: true });
    return data;
}

/** 删除前检查：直属子分组 / 用例数（移到上一级的量），全部子孙分组 / 子树用例数（连同删除的量）。 */
export interface CaseGroupDeleteCheck {
    children_count: number;
    case_count: number;
    subtree_group_count: number;
    subtree_case_count: number;
}

export async function fetchCaseGroupDeleteCheck(groupId: string): Promise<CaseGroupDeleteCheck> {
    const { data } = await request.get<CaseGroupDeleteCheck>(`/api/case-groups/${encodeURIComponent(groupId)}/delete-check`, { skipErrorToast: true });
    return data;
}

/** LIFT：只删这一层，子分组与用例移到上一级；RECYCLE：连同子分组删除，用例进回收站。 */
export type CaseGroupDeleteMode = 'LIFT' | 'RECYCLE';

export interface CaseGroupDeleteResult {
    mode: CaseGroupDeleteMode;
    deleted_group_ids: string[];
    moved_group_ids: string[];
    moved_case_ids: string[];
    deleted_case_ids: string[];
}

export async function deleteCaseGroup(groupId: string, mode: CaseGroupDeleteMode): Promise<CaseGroupDeleteResult> {
    const { data } = await request.delete<CaseGroupDeleteResult>(`/api/case-groups/${encodeURIComponent(groupId)}`, { params: { mode }, skipErrorToast: true });
    return data;
}

// ===== 字段规则 / 标签 =====

export type CaseFieldType = 'text' | 'select' | 'multi' | 'date';

export interface CaseFieldDefItem {
    id: string;
    business_id: string;
    field_key: string;
    field_type: CaseFieldType;
    required: boolean;
    options: string[];
    default_value?: string;
    disabled: boolean;
    fill_guide?: string;
    version: number;
}

export interface CaseTagItem {
    id: string;
    business_id: string;
    name: string;
    status: 'ACTIVE' | 'PENDING' | 'DISABLED';
    merged_into?: string;
    version: number;
}

export async function fetchCaseFieldDefs(businessId: string): Promise<CaseFieldDefItem[]> {
    const { data } = await request.get<{ fields?: CaseFieldDefItem[] }>(`/api/case-field-defs?business_id=${encodeURIComponent(businessId)}`, { skipErrorToast: true });
    return data.fields ?? [];
}

export function useCaseFieldDefsQuery(businessId?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.fieldDefs(businessId),
        queryFn: () => fetchCaseFieldDefs(businessId!),
        enabled: Boolean(businessId) && enabled,
        staleTime: 60_000,
    });
}

export async function fetchCaseTags(businessId: string): Promise<CaseTagItem[]> {
    const { data } = await request.get<{ tags?: CaseTagItem[] }>(`/api/case-tags?business_id=${encodeURIComponent(businessId)}`, { skipErrorToast: true });
    return data.tags ?? [];
}

export function useCaseTagsQuery(businessId?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.tags(businessId),
        queryFn: () => fetchCaseTags(businessId!),
        enabled: Boolean(businessId) && enabled,
        staleTime: 60_000,
    });
}

// ===== 变更摘要（发布确认用） =====

export interface CaseChangeCommit {
    commit_seq: number;
    source: string;
    actor?: string;
    touched_count: number;
    case_ids: string[];
    created_at: string;
}

export interface CaseChangesResponse {
    commits: CaseChangeCommit[];
    head_commit_seq: number;
    has_more: boolean;
    full_reload?: boolean;
}

export async function fetchCaseSetChanges(setId: string, sinceCommitSeq: number): Promise<CaseChangesResponse> {
    const { data } = await request.get<CaseChangesResponse>(
        `/api/case-sets/${encodeURIComponent(setId)}/changes?since_commit_seq=${sinceCommitSeq}`,
        { skipErrorToast: true },
    );
    return { ...data, commits: data.commits ?? [] };
}

// ===== 评审 =====

export type CaseReviewStatus = 'OPEN' | 'CLOSED' | 'WITHDRAWN';
export type CaseReviewPassRule = 'OWNER_DECIDE' | 'REQUIRED_ALL';
export type CaseReviewMark = 'PASS' | 'NEED_FIX' | 'QUESTION';
export type CaseReviewMarkState = 'NONE' | CaseReviewMark;
export type CaseReviewParticipantProgress = 'PENDING' | 'IN_PROGRESS' | 'DONE' | 'WAIVED';

export interface CaseReviewParticipantInput {
    user_id: string;
    required?: boolean;
    scope_case_ids?: string[];
}

export interface CreateCaseReviewInput {
    set_id: string;
    case_ids?: string[];
    include_draft?: boolean;
    include_deprecated?: boolean;
    owner_id?: string;
    due_at?: string;
    pass_rule?: CaseReviewPassRule;
    description?: string;
    participants?: CaseReviewParticipantInput[];
}

export interface CaseReviewHead {
    id: string;
    set_id: string;
    owner_id: string;
    pass_rule: CaseReviewPassRule;
    status: CaseReviewStatus;
    description?: string;
    due_at?: string;
    created_by?: string;
    created_at: string;
    scope_count: number;
    pass_count: number;
    need_fix_count: number;
    /** 未解决、未失效的「疑问」标记数（与 need_fix_count 同口径）。 */
    question_count: number;
    invalidated_count: number;
}

export interface CaseReviewParticipantItem {
    user_id: string;
    required: boolean;
    progress: CaseReviewParticipantProgress;
    scope_case_ids?: string[];
    waive_reason?: string;
}

export interface CaseReviewScopeItem {
    case_id: string;
    anchored_case_version: number;
    anchored_content_hash: string;
    deprecated_flag: boolean;
    current_hash_matches: boolean;
    mark_state: CaseReviewMarkState;
    /** 存在未解决的阻断标记（后端派生，跨会话一致）。 */
    blocking: boolean;
}

export interface CaseReviewComment {
    id: string;
    case_id: string;
    content: string;
    anchor?: unknown;
    parent_id?: string;
    resolved: boolean;
    created_by?: string;
    created_by_name?: string;
    created_at: string;
}

export interface CaseReviewDetail {
    head: CaseReviewHead;
    participants: CaseReviewParticipantItem[];
    scope_items: CaseReviewScopeItem[];
}

export interface CaseReviewCloseResult {
    status: string;
    approved_cases: string[];
    kept_cases: string[];
    excluded_cases: string[];
}

export async function createCaseReview(input: CreateCaseReviewInput): Promise<CaseReviewHead> {
    const { data } = await request.post<CaseReviewHead>('/api/case-reviews', input, { skipErrorToast: true });
    return data;
}

export async function fetchCaseSetReviews(setId: string): Promise<CaseReviewHead[]> {
    const { data } = await request.get<{ reviews?: CaseReviewHead[] }>(`/api/case-sets/${encodeURIComponent(setId)}/reviews`, { skipErrorToast: true });
    return data.reviews ?? [];
}

export function useCaseSetReviewsQuery(setId?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.reviews(setId),
        queryFn: () => fetchCaseSetReviews(setId!),
        enabled: Boolean(setId) && enabled,
    });
}

export async function fetchCaseReview(reviewId: string): Promise<CaseReviewDetail> {
    const { data } = await request.get<CaseReviewDetail>(`/api/case-reviews/${encodeURIComponent(reviewId)}`, { skipErrorToast: true });
    return { ...data, participants: data.participants ?? [], scope_items: data.scope_items ?? [] };
}

export function useCaseReviewQuery(reviewId?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.review(reviewId),
        queryFn: () => fetchCaseReview(reviewId!),
        enabled: Boolean(reviewId) && enabled,
    });
}

export async function markCaseReview(reviewId: string, input: { case_id: string; mark: CaseReviewMark; issue_type?: string; assignee_id?: string; blocking?: boolean }): Promise<void> {
    await request.post(`/api/case-reviews/${encodeURIComponent(reviewId)}/marks`, input, { skipErrorToast: true });
}

export async function commentCaseReview(reviewId: string, input: { case_id: string; content: string; anchor?: unknown; parent_id?: string }): Promise<void> {
    await request.post(`/api/case-reviews/${encodeURIComponent(reviewId)}/comments`, input, { skipErrorToast: true });
}

export async function fetchCaseReviewComments(reviewId: string, caseId?: string): Promise<CaseReviewComment[]> {
    const qs = caseId ? `?case_id=${encodeURIComponent(caseId)}` : '';
    const { data } = await request.get<{ comments?: CaseReviewComment[] }>(`/api/case-reviews/${encodeURIComponent(reviewId)}/comments${qs}`, { skipErrorToast: true });
    return data.comments ?? [];
}

export function useCaseReviewCommentsQuery(reviewId?: string, caseId?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.reviewComments(reviewId, caseId),
        queryFn: () => fetchCaseReviewComments(reviewId!, caseId),
        enabled: Boolean(reviewId) && enabled,
    });
}

export async function closeCaseReview(reviewId: string, input: { decisions?: Record<string, 'PASS' | 'KEEP'>; summary?: string }): Promise<CaseReviewCloseResult> {
    const { data } = await request.post<CaseReviewCloseResult>(`/api/case-reviews/${encodeURIComponent(reviewId)}/close`, input, { skipErrorToast: true });
    return data;
}

export async function withdrawCaseReview(reviewId: string): Promise<void> {
    await request.post(`/api/case-reviews/${encodeURIComponent(reviewId)}/withdraw`, undefined, { skipErrorToast: true });
}

export async function markCaseReviewParticipantDone(reviewId: string, userId: string): Promise<void> {
    await request.post(`/api/case-reviews/${encodeURIComponent(reviewId)}/participants/${encodeURIComponent(userId)}/done`, undefined, { skipErrorToast: true });
}

export async function patchCaseReviewParticipants(reviewId: string, input: { add?: CaseReviewParticipantInput[]; remove?: string[]; waive?: { user_id: string; reason: string }[] }): Promise<void> {
    await request.patch(`/api/case-reviews/${encodeURIComponent(reviewId)}/participants`, input, { skipErrorToast: true });
}

// ===== 提案 =====

export type CaseProposalStatus = 'PENDING' | 'ACCEPTED' | 'PARTIAL' | 'REJECTED' | 'EXPIRED';
export type CaseProposalItemState = 'PENDING' | 'ACCEPTED' | 'REJECTED' | 'MERGED' | 'CONFLICT';

export interface CaseProposalHead {
    id: string;
    set_id: string;
    request_id: string;
    status: CaseProposalStatus;
    base_set_version: number;
    item_count: number;
    pending_count: number;
    created_at: string;
    decided_by?: string;
    decided_at?: string;
}

export interface CaseProposalItem {
    idx: number;
    op: string;
    case_id?: string;
    external_id?: string;
    content: Partial<CaseData> | null;
    base_case_version?: number;
    item_state: CaseProposalItemState;
}

export interface CaseProposalDetail {
    head: CaseProposalHead;
    items: CaseProposalItem[];
}

export interface CaseProposalDecideResult {
    status: string;
    commit_seq?: number;
    merged?: Record<string, unknown>;
    conflicts?: CaseCommitConflictItem[];
}

export async function fetchCaseSetProposals(setId: string): Promise<CaseProposalHead[]> {
    const { data } = await request.get<{ proposals?: CaseProposalHead[] }>(`/api/case-sets/${encodeURIComponent(setId)}/proposals`, { skipErrorToast: true });
    return data.proposals ?? [];
}

export function useCaseSetProposalsQuery(setId?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.proposals(setId),
        queryFn: () => fetchCaseSetProposals(setId!),
        enabled: Boolean(setId) && enabled,
    });
}

export async function fetchCaseProposal(proposalId: string): Promise<CaseProposalDetail> {
    const { data } = await request.get<CaseProposalDetail>(`/api/case-proposals/${encodeURIComponent(proposalId)}`, { skipErrorToast: true });
    return { ...data, items: data.items ?? [] };
}

export function useCaseProposalQuery(proposalId?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.proposal(proposalId),
        queryFn: () => fetchCaseProposal(proposalId!),
        enabled: Boolean(proposalId) && enabled,
    });
}

export async function acceptCaseProposal(proposalId: string, input: { item_idxs?: number[]; reason?: string } = {}): Promise<CaseProposalDecideResult> {
    const { data } = await request.post<CaseProposalDecideResult>(`/api/case-proposals/${encodeURIComponent(proposalId)}/accept`, input, { skipErrorToast: true });
    return data;
}

export async function rejectCaseProposal(proposalId: string, input: { item_idxs?: number[]; reason?: string } = {}): Promise<CaseProposalDecideResult> {
    const { data } = await request.post<CaseProposalDecideResult>(`/api/case-proposals/${encodeURIComponent(proposalId)}/reject`, input, { skipErrorToast: true });
    return data;
}

export async function revertCaseProposalItem(proposalId: string, idx: number): Promise<CaseProposalDecideResult> {
    const { data } = await request.post<CaseProposalDecideResult>(`/api/case-proposals/${encodeURIComponent(proposalId)}/items/${idx}/revert`, undefined, { skipErrorToast: true });
    return data;
}

// ===== 错误信息提取 =====

/** 用例域错误的附加数据（信封 data 部分：suggested_name / current_state / hint 等）。 */
export interface CaseApiErrorData {
    suggested_name?: string;
    current_state?: string;
    hint?: string;
    valid_values?: string[];
    business_id?: string;
    /** CASE_CONFLICT_DRAFT_REV 携带的服务端当前草稿 rev */
    draft_rev?: number;
}

export function getCaseApiErrorData(error: unknown): CaseApiErrorData {
    if (error instanceof Error) {
        const apiData = (error as ApiRequestError).apiData;
        if (apiData && typeof apiData === 'object' && 'data' in apiData) {
            const data = (apiData as { data?: unknown }).data;
            if (data && typeof data === 'object') return data as CaseApiErrorData;
        }
    }
    return {};
}

// ===== 查询键 =====

export const caseQueryKeys = {
    modules: (query: CaseModuleListQuery) => ['case-modules', query.space_id, query.business_id ?? '', query.catalog_type ?? 'REQUIREMENT'] as const,
    sets: (query: CaseSetListQuery) => ['case-sets', query] as const,
    graph: (setId: string, version: number) => ['case-set-graph', setId, version] as const,
    /** 挂在图谱键下：保存、回滚等让图谱失效的地方会一并刷新原文。 */
    markdownContent: (setId: string, version: number) => ['case-set-graph', setId, version, 'markdown-content'] as const,
    /** 同样挂在图谱键下：保存、回滚、给评审结论后随图谱一起刷新。 */
    markdownReviews: (setId: string) => ['case-set-graph', setId, 'markdown-reviews'] as const,
    versions: (setId: string) => ['case-set-versions', setId] as const,
    recycle: (type: 'set' | 'case', spaceId?: string) => ['case-recycle', type, spaceId ?? ''] as const,
    importStatus: (id?: string) => ['case-import', id ?? ''] as const,
    importPreview: (id?: string) => ['case-import-preview', id ?? ''] as const,
    draft: (setId?: string) => ['case-draft', setId ?? ''] as const,
    fieldDefs: (businessId?: string) => ['case-field-defs', businessId ?? ''] as const,
    tags: (businessId?: string) => ['case-tags', businessId ?? ''] as const,
    reviews: (setId?: string) => ['case-set-reviews', setId ?? ''] as const,
    review: (reviewId?: string) => ['case-review', reviewId ?? ''] as const,
    reviewComments: (reviewId?: string, caseId?: string) => ['case-review-comments', reviewId ?? '', caseId ?? ''] as const,
    proposals: (setId?: string) => ['case-set-proposals', setId ?? ''] as const,
    proposal: (proposalId?: string) => ['case-proposal', proposalId ?? ''] as const,
};

// ===== 模块树 =====

export async function fetchCaseModules(query: CaseModuleListQuery): Promise<CaseModuleNode[]> {
    const sp = new URLSearchParams({ space_id: query.space_id });
    if (query.business_id) sp.set('business_id', query.business_id);
    if (query.catalog_type) sp.set('catalog_type', query.catalog_type);
    const { data } = await request.get<{ modules?: CaseModuleNode[] }>(`/api/case-modules?${sp.toString()}`, { skipErrorToast: true });
    return data.modules ?? [];
}

export function useCaseModulesQuery(query: CaseModuleListQuery, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.modules(query),
        queryFn: () => fetchCaseModules(query),
        enabled: enabled && Boolean(query.space_id),
    });
}

export function useCreateCaseModuleMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: CreateCaseModuleInput) => {
            const { data } = await request.post<CaseModuleNode>('/api/case-modules', input, { skipErrorToast: true });
            return data;
        },
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['case-modules'] }),
    });
}

export function useRenameCaseModuleMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, name, base_version }: { id: string; name: string; base_version: number }) => {
            const { data } = await request.patch<CaseModuleNode>(`/api/case-modules/${encodeURIComponent(id)}`, { name, base_version }, { skipErrorToast: true });
            return data;
        },
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['case-modules'] }),
    });
}

export function useMoveCaseModuleMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, new_parent_id, base_version }: { id: string; new_parent_id: string | null; base_version: number }) => {
            const { data } = await request.post<CaseModuleNode>(`/api/case-modules/${encodeURIComponent(id)}/move`, { new_parent_id, base_version }, { skipErrorToast: true });
            return data;
        },
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['case-modules'] }),
    });
}

export async function fetchCaseModuleDeleteCheck(id: string): Promise<CaseModuleDeleteCheck> {
    const { data } = await request.get<CaseModuleDeleteCheck>(`/api/case-modules/${encodeURIComponent(id)}/delete-check`, { skipErrorToast: true });
    return data;
}

export function useDeleteCaseModuleMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => request.delete(`/api/case-modules/${encodeURIComponent(id)}`, { skipErrorToast: true }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['case-modules'] });
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
        },
    });
}

// ===== 用例集 =====

export async function fetchCaseSets(query: CaseSetListQuery): Promise<CaseSetListResponse> {
    const sp = new URLSearchParams({ space_id: query.space_id });
    if (query.business_id) sp.set('business_id', query.business_id);
    if (query.catalog_type) sp.set('catalog_type', query.catalog_type);
    if (query.module_id) sp.set('module_id', query.module_id);
    if (query.requirement_id) sp.set('requirement_id', query.requirement_id);
    if (query.keyword) sp.set('keyword', query.keyword);
    if (query.status) sp.set('status', query.status);
    if (query.page !== undefined) sp.set('page', String(query.page));
    if (query.page_size !== undefined) sp.set('page_size', String(query.page_size));
    const { data } = await request.get<CaseSetListResponse>(`/api/case-sets?${sp.toString()}`, { skipErrorToast: true });
    return { items: data.items ?? [], total: data.total ?? 0, restricted_count: data.restricted_count };
}

export function useCaseSetsQuery(query: CaseSetListQuery, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.sets(query),
        queryFn: () => fetchCaseSets(query),
        enabled: enabled && Boolean(query.space_id),
        placeholderData: (previous) => previous,
    });
}

export function useCreateCaseSetMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: CreateCaseSetInput) => {
            const { data } = await request.post<CaseSetItem>('/api/case-sets', input, { skipErrorToast: true });
            return data;
        },
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['case-sets'] }),
    });
}

export function usePatchCaseSetMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, patch }: { id: string; patch: PatchCaseSetInput }) => {
            const { data } = await request.patch<CaseSetItem>(`/api/case-sets/${encodeURIComponent(id)}`, patch, { skipErrorToast: true });
            return data;
        },
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['case-sets'] }),
    });
}

export function useDeleteCaseSetMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => request.delete(`/api/case-sets/${encodeURIComponent(id)}`, { skipErrorToast: true }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
            void queryClient.invalidateQueries({ queryKey: ['case-recycle'] });
        },
    });
}

export function useMoveCaseSetMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, target_module_id, base_version }: { id: string; target_module_id: string; base_version: number }) => {
            const { data } = await request.post<CaseSetItem>(`/api/case-sets/${encodeURIComponent(id)}/move`, { target_module_id, base_version }, { skipErrorToast: true });
            return data;
        },
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['case-sets'] }),
    });
}

export function useArchiveCaseSetMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, archive }: { id: string; archive: boolean }) =>
            request.post(`/api/case-sets/${encodeURIComponent(id)}/${archive ? 'archive' : 'unarchive'}`, undefined, { skipErrorToast: true }),
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['case-sets'] }),
    });
}

export function useRestoreCaseSetMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => request.post(`/api/case-sets/${encodeURIComponent(id)}/restore`, undefined, { skipErrorToast: true }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
            void queryClient.invalidateQueries({ queryKey: ['case-recycle'] });
        },
    });
}

export function useLinkCaseSetRequirementMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, requirement_id, base_version }: { id: string; requirement_id: string; base_version: number }) => {
            const { data } = await request.post<CaseSetItem>(`/api/case-sets/${encodeURIComponent(id)}/link-requirement`, { requirement_id, base_version }, { skipErrorToast: true });
            return data;
        },
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['case-sets'] }),
    });
}

// ===== 回收站 =====

export async function fetchCaseRecycle(type: 'set' | 'case', spaceId?: string): Promise<CaseRecycleItem[]> {
    const sp = new URLSearchParams({ type });
    if (spaceId) sp.set('space_id', spaceId);
    const { data } = await request.get<{ items?: CaseRecycleItem[] }>(`/api/case-recycle?${sp.toString()}`, { skipErrorToast: true });
    return data.items ?? [];
}

export function useCaseRecycleQuery(type: 'set' | 'case', spaceId?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.recycle(type, spaceId),
        queryFn: () => fetchCaseRecycle(type, spaceId),
        enabled,
    });
}

// ===== 脑图 / 版本 / 发布 =====

export async function fetchCaseSetGraph(setId: string, version = 0): Promise<CaseGraphResponse> {
    const sp = new URLSearchParams();
    if (version > 0) sp.set('version', String(version));
    const qs = sp.toString();
    const { data } = await request.get<CaseGraphResponse>(
        `/api/case-sets/${encodeURIComponent(setId)}/graph${qs ? `?${qs}` : ''}`,
        { skipErrorToast: true },
    );
    return data;
}

export function useCaseSetGraphQuery(setId?: string, version = 0, options?: Omit<UseQueryOptions<CaseGraphResponse>, 'queryKey' | 'queryFn'>) {
    return useQuery({
        queryKey: caseQueryKeys.graph(setId ?? '', version),
        queryFn: () => fetchCaseSetGraph(setId!, version),
        ...options,
        enabled: Boolean(setId) && (options?.enabled ?? true),
    });
}

export async function fetchCaseSetVersions(setId: string): Promise<CaseSetVersionItem[]> {
    const { data } = await request.get<{ versions?: CaseSetVersionItem[] }>(`/api/case-sets/${encodeURIComponent(setId)}/versions`, { skipErrorToast: true });
    return data.versions ?? [];
}

export function useCaseSetVersionsQuery(setId?: string) {
    return useQuery({
        queryKey: caseQueryKeys.versions(setId ?? ''),
        queryFn: () => fetchCaseSetVersions(setId!),
        enabled: Boolean(setId),
    });
}

export function usePublishCaseSetMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, include_draft }: { id: string; include_draft?: boolean }) => {
            const { data } = await request.post<{ version: number }>(
                `/api/case-sets/${encodeURIComponent(id)}/publish`,
                include_draft === undefined ? {} : { include_draft },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (_, variables) => {
            void queryClient.invalidateQueries({ queryKey: ['case-set-graph', variables.id] });
            void queryClient.invalidateQueries({ queryKey: caseQueryKeys.versions(variables.id) });
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
        },
    });
}

// ===== 导入 =====

function parseImportStats(stats: unknown): CaseImportStats | undefined {
    if (!stats) return undefined;
    if (typeof stats === 'object') return stats as CaseImportStats;
    return undefined;
}

export async function createCaseImport(input: CreateCaseImportInput): Promise<CaseImportStatus> {
    const { data } = await request.post<CaseImportStatus>('/api/case-imports', input, { skipErrorToast: true });
    return { ...data, stats: parseImportStats(data.stats) };
}

export async function fetchCaseImport(id: string): Promise<CaseImportStatus> {
    const { data } = await request.get<CaseImportStatus>(`/api/case-imports/${encodeURIComponent(id)}`, { skipErrorToast: true });
    return { ...data, stats: parseImportStats(data.stats) };
}

export function useCaseImportStatusQuery(id?: string, options?: Omit<UseQueryOptions<CaseImportStatus>, 'queryKey' | 'queryFn'>) {
    return useQuery({
        queryKey: caseQueryKeys.importStatus(id),
        queryFn: () => fetchCaseImport(id!),
        ...options,
        enabled: Boolean(id) && (options?.enabled ?? true),
    });
}

export async function fetchCaseImportPreview(id: string): Promise<CaseImportPreview> {
    const { data } = await request.get<CaseImportPreview>(`/api/case-imports/${encodeURIComponent(id)}/preview`, { skipErrorToast: true });
    return { ...data, stats: parseImportStats(data.stats), items: data.items ?? [] };
}

export function useCaseImportPreviewQuery(id?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.importPreview(id),
        queryFn: () => fetchCaseImportPreview(id!),
        enabled: Boolean(id) && enabled,
    });
}

export function useConfirmCaseImportMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => {
            const { data } = await request.post<CaseImportConfirmResult>(`/api/case-imports/${encodeURIComponent(id)}/confirm`, undefined, { skipErrorToast: true });
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
            void queryClient.invalidateQueries({ queryKey: ['case-set-graph'] });
        },
    });
}

export function useRevertCaseImportMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => {
            const { data } = await request.post<CaseImportConfirmResult>(`/api/case-imports/${encodeURIComponent(id)}/revert`, undefined, { skipErrorToast: true });
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
            void queryClient.invalidateQueries({ queryKey: ['case-set-graph'] });
        },
    });
}

// ===== md 真源集合（技术方案 §21）：推送/导入 md 即建集合，原文按版本下载 =====

export type CaseMarkdownWorkflow = 'ui' | 'api';
/** plain：认不出用例格式时按纯文档保存，页面直接渲染 md 原文。 */
export type CaseMarkdownFormat = 'case_design' | 'aacw' | 'seven_level' | 'plain';

export interface CaseMarkdownImportInput {
    /** md 原文（与 source_ref 二选一）。 */
    md?: string;
    /** qc-infra 永久链接 / download-markdown 地址：由后端拉取原文。 */
    source_ref?: string;
    /** 集合名；留空取文档一级标题。 */
    requirement_name?: string;
    workflow?: CaseMarkdownWorkflow;
    case_format?: CaseMarkdownFormat;
    doc_key?: string;
    space_id?: string;
    /** 首次推送必填。 */
    business_id?: string;
    module_id?: string;
    requirement_id?: string;
    base_version?: number;
    /**
     * 列表页「导入」弹窗带 true：内容是 md 集合存不了、导入向导认得的用例格式（ai-test-kit 新版、Multica 等）时，
     * 后端改建一个普通用例集并在后台导入，响应带 structured / import_id。
     */
    structured_fallback?: boolean;
}

export interface CaseMarkdownImportResult {
    /** 集合 id。 */
    id: string;
    doc_key: string;
    /** 集合脑图页链接（路径段为 doc_key）。 */
    url: string;
    workflow: CaseMarkdownWorkflow;
    /** structured 为 true 时是导入向导识别出的格式名（atk / multica 等） */
    case_format: CaseMarkdownFormat | string;
    doc_version: number;
    case_count: number;
    case_sha256: string;
    /** true：这次建的是普通用例集，用例在后台导入；轮询 import_id 对应的批次到 DONE / FAILED */
    structured?: boolean;
    import_id?: string;
}

export async function importCaseMarkdown(input: CaseMarkdownImportInput): Promise<CaseMarkdownImportResult> {
    const { data } = await request.post<CaseMarkdownImportResult>('/api/case-docs', input, { skipErrorToast: true });
    return data;
}

/** 脑图编辑的一条结构化操作（§21.5）：分组/用例用图谱 id 或本批 add_* 的 temp_id 指认。 */
export interface CaseMarkdownOp {
    op: 'rename_group' | 'add_group' | 'delete_group' | 'add_case' | 'delete_case' | 'move_case' | 'rename_case' | 'edit_case';
    group_id?: string;
    parent_id?: string;
    after_id?: string;
    case_id?: string;
    temp_id?: string;
    name?: string;
    title?: string;
    raw?: string;
}

export interface CaseMarkdownOpsResult {
    markdown_version: number;
    case_count: number;
    /** temp_id → 新用例编号 */
    added: Record<string, string>;
    /** 旧编号 → 新编号（case_design 跨顶层模块移动按模块码改号） */
    renamed: Record<string, string>;
    deleted: string[];
    updated: string[];
}

export interface CaseMarkdownContent {
    markdown_version: number;
    version: number;
    content: string;
    case_count: number;
}

/** 某版本 md 全文（全文编辑初值），version 0 = 最新。 */
export async function fetchCaseMarkdownContent(setId: string, version = 0): Promise<CaseMarkdownContent> {
    const sp = version > 0 ? `?version=${version}` : '';
    const { data } = await request.get<CaseMarkdownContent>(`/api/case-sets/${encodeURIComponent(setId)}/markdown/content${sp}`, { skipErrorToast: true });
    return data;
}

/** 纯文档集合页面展示用的原文（version 0 = 最新）。 */
export function useCaseMarkdownContentQuery(setId?: string, version = 0, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.markdownContent(setId ?? '', version),
        queryFn: () => fetchCaseMarkdownContent(setId!, version),
        enabled: Boolean(setId) && enabled,
    });
}

/** 全文替换：整篇 md 落为一个新版本，base_version 乐观锁。 */
export async function replaceCaseMarkdownContent(setId: string, input: { base_version: number; content: string }): Promise<{ markdown_version: number; case_count: number }> {
    const { data } = await request.put<{ markdown_version: number; case_count: number }>(
        `/api/case-sets/${encodeURIComponent(setId)}/markdown/content`,
        input,
        { skipErrorToast: true },
    );
    return data;
}

/** XMind 下载地址（浏览器直接落盘），version 0 = 最新。 */
export function caseMarkdownXMindUrl(setId: string, version = 0): string {
    const base = (import.meta.env.VITE_API_BASE_URL as string | undefined) ?? '';
    const sp = version > 0 ? `?version=${version}` : '';
    return `${base}/api/case-sets/${encodeURIComponent(setId)}/markdown/xmind${sp}`;
}

export interface CaseMarkdownTempKind {
    id: string;
    kind: 'case' | 'group';
}

/** 脑图编辑草稿（按人一份）：未保存的 ops 队列与临时节点类型登记，不进版本链。 */
export interface CaseMarkdownDraft {
    exists: boolean;
    base_version?: number;
    ops: CaseMarkdownOp[];
    temp_kinds: CaseMarkdownTempKind[];
    updated_at?: string;
}

export async function fetchCaseMarkdownDraft(setId: string): Promise<CaseMarkdownDraft> {
    const { data } = await request.get<CaseMarkdownDraft>(`/api/case-sets/${encodeURIComponent(setId)}/markdown/draft`, { skipErrorToast: true });
    return data;
}

export async function putCaseMarkdownDraft(setId: string, input: { base_version: number; ops: CaseMarkdownOp[]; temp_kinds: CaseMarkdownTempKind[] }): Promise<CaseMarkdownDraft> {
    const { data } = await request.put<CaseMarkdownDraft>(`/api/case-sets/${encodeURIComponent(setId)}/markdown/draft`, input, { skipErrorToast: true });
    return data;
}

export async function deleteCaseMarkdownDraft(setId: string): Promise<void> {
    await request.delete(`/api/case-sets/${encodeURIComponent(setId)}/markdown/draft`, { skipErrorToast: true });
}

/** 整批保存：base_version 须等于当前 markdown_version，否则 409 CASE_MARKDOWN_VERSION_CONFLICT。 */
export async function applyCaseMarkdownOps(setId: string, input: { base_version: number; ops: CaseMarkdownOp[] }): Promise<CaseMarkdownOpsResult> {
    const { data } = await request.post<CaseMarkdownOpsResult>(`/api/case-sets/${encodeURIComponent(setId)}/markdown/ops`, input, { skipErrorToast: true });
    return data;
}

/** 回滚到指定版本：追加一个内容等于该版本的新版本。 */
export async function rollbackCaseMarkdown(setId: string, toVersion: number): Promise<{ markdown_version: number; case_count: number }> {
    const { data } = await request.post<{ markdown_version: number; case_count: number }>(
        `/api/case-sets/${encodeURIComponent(setId)}/markdown/rollback`,
        { to_version: toVersion },
        { skipErrorToast: true },
    );
    return data;
}

/** md 集合评审结论（2026-11-25）：逐条结论写在正文「用例状态」里，这里是整份集合的「评审通过 / 需修改」。 */
export type CaseMarkdownReviewDecision = 'APPROVED' | 'NEED_FIX';

export interface CaseMarkdownReviewItem {
    id: string;
    decision: CaseMarkdownReviewDecision;
    markdown_version: number;
    note?: string;
    created_by: string;
    created_by_name?: string;
    created_at: string;
}

export interface CaseMarkdownReviewResult {
    effective_review_status: CaseEffectiveReviewStatus;
    review: CaseMarkdownReviewItem;
    /** 「评审通过」时被标为「通过」的未标用例数；大于 0 时正文落成了新版本，review.markdown_version 即该版本 */
    marked_count: number;
}

/** 给结论：base_version 须等于当前 markdown_version，否则 409 CASE_MARKDOWN_VERSION_CONFLICT。 */
export async function reviewCaseMarkdown(
    setId: string,
    input: { base_version: number; decision: CaseMarkdownReviewDecision; note?: string },
): Promise<CaseMarkdownReviewResult> {
    const { data } = await request.post<CaseMarkdownReviewResult>(
        `/api/case-sets/${encodeURIComponent(setId)}/markdown/review`,
        input,
        { skipErrorToast: true },
    );
    return data;
}

/** 评审结论历史（最近 20 条，新的在前）。 */
export async function fetchCaseMarkdownReviews(setId: string): Promise<CaseMarkdownReviewItem[]> {
    const { data } = await request.get<{ items?: CaseMarkdownReviewItem[] }>(`/api/case-sets/${encodeURIComponent(setId)}/markdown/reviews`, { skipErrorToast: true });
    return data.items ?? [];
}

export function useCaseMarkdownReviewsQuery(setId?: string, enabled = true) {
    return useQuery({
        queryKey: caseQueryKeys.markdownReviews(setId ?? ''),
        queryFn: () => fetchCaseMarkdownReviews(setId!),
        enabled: Boolean(setId) && enabled,
    });
}

/** 原文下载地址（浏览器直接落盘）：路径段为集合 uuid 或 doc_key，version 0 = 最新。 */
export function caseMarkdownDownloadUrl(idOrKey: string, version = 0): string {
    const base = (import.meta.env.VITE_API_BASE_URL as string | undefined) ?? '';
    const sp = version > 0 ? `?version=${version}` : '';
    return `${base}/api/case-docs/${encodeURIComponent(idOrKey)}/download-markdown${sp}`;
}
