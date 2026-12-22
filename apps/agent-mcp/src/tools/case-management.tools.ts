import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { getToolCallContext } from '../mcp/tool-call-context';
import { withConfirmToken } from './input-schema';
import { WriteConfirmationService } from './confirmation/write-confirmation.service';
import { previewText } from './confirmation/confirm-summary';
import { caseSetItem, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import type { McpTool } from './mcp-tool.interface';

const id = z.string().trim().regex(/^[A-Za-z0-9_-]+$/, '请提供稳定 ID');
const optionalId = id.optional();
const text = z.string();
const count = z.number().int();

const flag = z.boolean().optional();
const reviewHead = z.object({ id, set_id: id, owner_id: id, status: text, pass_rule: text });
const comment = z.object({ id, case_id: id, content: text, resolved: z.boolean() });
const requestId = text.trim().nonempty().describe('本次操作的唯一请求号。重试须沿用原值和参数，新操作使用新值。可用 case_write_request.get 回查。');

interface CaseOperation {
    name: string;
    description: string;
    method: 'GET' | 'POST';
    path: string;
    input: z.ZodRawShape;
    output: z.AnyZodObject;
}

const listSets = {
    name: 'codrive.case_set.list',
    description: '按空间分页查询用例集，可按需求、业务线、模块、名称及状态筛选，再以集合 ID 读取内容。',
    method: 'GET',
    path: '/api/agent/case-sets',
    input: {
        space_id: id,
        business_id: optionalId,
        requirement_id: optionalId,
        module_id: optionalId,
        catalog_type: z.enum(["BASELINE", "REQUIREMENT"]).optional(),
        keyword: text.optional(),
        status: text.optional(),
        page: count.optional(),
        page_size: count.optional(),
    },
    output: z.object({ items: z.array(caseSetItem), total: count, restricted_count: count.optional() }),
} satisfies CaseOperation;

export const readMarkdown = {
    name: 'codrive.case_markdown.get',
    description: '读取 Markdown 集合的原文和版本，省略 version 读取最新版本。',
    method: 'GET',
    path: '/api/agent/case-sets/:set_id/markdown/content',
    input: {
        set_id: id,
        version: count.optional(),
    },
    output: z.object({ content: text, version: count, markdown_version: count, case_count: count }),
} satisfies CaseOperation;

export const importMarkdown = {
    name: 'codrive.case_markdown.import',
    description: '导入用例 Markdown 原文，格式自动识别，结果里的 case_format 是识别出的格式。'
        + 'case_design / aacw / seven_level 存为 Markdown 用例集：首次导入创建集合；同一 doc_key 可携带 base_version 追加版本。'
        + 'ai-test-kit 新版生成的用例（atk）与 Multica 用例集（multica）会导成普通用例集（structured=true）：必须带 requirement_id，'
        + '不能带 doc_key / base_version，本次调用内导完，case_count 是导入条数、pending_fix 是其中待补全的条数；之后更新请用 codrive.case_set.save。'
        + '认不出用例格式的内容按纯文档保存（case_format=plain、case_count=0），不会解析出用例。',
    method: 'POST',
    path: '/api/agent/case-docs',
    input: {
        md: text.nonempty().describe('本次版本的完整 Markdown 原文，逐字传入。追加版本由服务端保留旧版，无需拼接旧正文。'),
        space_id: id,
        business_id: id,
        requirement_id: optionalId.describe('关联的 Codrive 需求。内容会导成普通用例集（ai-test-kit 新版生成的用例、Multica 用例集）时必填。'),
        module_id: optionalId,
        requirement_name: text.optional(),
        workflow: z.enum(["ui", "api"]).optional(),
        case_format: z.enum(["case_design", "aacw", "seven_level", "plain"]).optional().describe('省略即自动识别；传 plain 强制按纯文档保存。'),
        doc_key: text.optional(),
        base_version: count.optional(),
    },
    output: z.object({
        id, doc_key: text, doc_version: count, case_count: count, case_sha256: text,
        case_format: text.describe('识别出的格式。case_design / aacw / seven_level：Markdown 用例集；plain：没认出用例格式，按纯文档保存；atk / multica：导成了普通用例集。'),
        structured: z.boolean().optional().describe('true 表示这次建的是普通用例集，此时 doc_key 为空、doc_version 为 0。'),
        import_id: text.optional().describe('普通用例集的导入批次。'),
        import_status: text.optional().describe('普通用例集的导入结果，DONE 表示已导完。'),
        pending_fix: count.optional().describe('导入的用例里待补全的条数（如有步骤没写预期结果）。'),
    }),
} satisfies CaseOperation;

const listReviews = {
    name: 'codrive.case_review.list',
    description: '列出集合近期的评审及进行状态。',
    method: 'GET',
    path: '/api/agent/case-sets/:set_id/reviews',
    input: {
        set_id: id,
    },
    output: z.object({ reviews: z.array(reviewHead) }),
} satisfies CaseOperation;

const readReview = {
    name: 'codrive.case_review.get',
    description: '查看评审详情、参与人进度、用例范围及标记。',
    method: 'GET',
    path: '/api/agent/case-reviews/:review_id',
    input: {
        review_id: id,
    },
    output: z.object({ head: reviewHead, participants: z.array(z.object({ user_id: id, progress: text })).nullable(), scope_items: z.array(z.object({ case_id: id, mark_state: text })).nullable() }),
} satisfies CaseOperation;

const createReview = {
    name: 'codrive.case_review.create',
    description: '发起集合评审，可限定用例范围、参与者及通过规则。',
    method: 'POST',
    path: '/api/agent/case-reviews',
    input: {
        set_id: id,
        case_ids: z.array(id).optional(),
        include_draft: flag,
        include_deprecated: flag,
        owner_id: optionalId,
        due_at: text.optional(),
        description: text.optional(),
        pass_rule: z.enum(["OWNER_DECIDE", "REQUIRED_ALL"]).optional(),
        participants: z.array(z.object({ user_id: id, required: flag, scope_case_ids: z.array(id).optional() }).strict()).optional(),
    },
    output: reviewHead,
} satisfies CaseOperation;

const markCase = {
    name: 'codrive.case_review.mark',
    description: '在评审中标记用例通过、待修或存疑。',
    method: 'POST',
    path: '/api/agent/case-reviews/:review_id/marks',
    input: {
        review_id: id,
        case_id: id,
        mark: z.enum(["PASS", "NEED_FIX", "QUESTION"]),
        issue_type: text.optional(),
        assignee_id: optionalId,
        blocking: flag,
    },
    output: z.object({ review_id: id, case_id: id, mark: text }),
} satisfies CaseOperation;

const closeReview = {
    name: 'codrive.case_review.close',
    description: '关闭评审并提交逐用例裁决。',
    method: 'POST',
    path: '/api/agent/case-reviews/:review_id/close',
    input: {
        review_id: id,
        decisions: z.record(z.enum(["PASS", "KEEP"])).optional(),
        summary: text.optional(),
    },
    output: z.object({ status: text, approved_cases: z.array(id).nullable(), kept_cases: z.array(id).nullable(), excluded_cases: z.array(id).nullable() }),
} satisfies CaseOperation;

const finishParticipation = {
    name: 'codrive.case_review.done',
    description: '标记自己负责的评审工作已完成。',
    method: 'POST',
    path: '/api/agent/case-reviews/:review_id/participants/:user_id/done',
    input: {
        review_id: id,
        user_id: id,
    },
    output: z.object({ review_id: id, user_id: id, progress: text }),
} satisfies CaseOperation;

const addComment = {
    name: 'codrive.case_review.comment',
    description: '对评审中的用例发表评论或回复。',
    method: 'POST',
    path: '/api/agent/case-reviews/:review_id/comments',
    input: {
        review_id: id,
        case_id: id,
        content: text.nonempty(),
        parent_id: optionalId,
    },
    output: comment,
} satisfies CaseOperation;

const listComments = {
    name: 'codrive.case_review.comments',
    description: '读取评审评论，可按用例过滤。',
    method: 'GET',
    path: '/api/agent/case-reviews/:review_id/comments',
    input: {
        review_id: id,
        case_id: optionalId,
    },
    output: z.object({ comments: z.array(comment).nullable() }),
} satisfies CaseOperation;

const publishSet = {
    name: 'codrive.case_set.publish',
    description: '发布结构化用例集的新版本，默认排除草稿。',
    method: 'POST',
    path: '/api/agent/case-sets/:set_id/publish',
    input: {
        set_id: id,
        include_draft: flag,
    },
    output: z.object({ version: count }),
} satisfies CaseOperation;

const archiveSet = {
    name: 'codrive.case_set.archive',
    description: '归档指定用例集。',
    method: 'POST',
    path: '/api/agent/case-sets/:set_id/archive',
    input: {
        set_id: id,
    },
    output: caseSetItem,
} satisfies CaseOperation;

const restoreSet = {
    name: 'codrive.case_set.unarchive',
    description: '取消归档并恢复集合状态。',
    method: 'POST',
    path: '/api/agent/case-sets/:set_id/unarchive',
    input: {
        set_id: id,
    },
    output: caseSetItem,
} satisfies CaseOperation;

const moveSet = {
    name: 'codrive.case_set.move', description: '移动集合至指定的同业务线模块。', method: 'POST',
    path: '/api/agent/case-sets/:set_id/move',
    input: { set_id: id, target_module_id: id, base_version: count }, output: caseSetItem,
} satisfies CaseOperation;

const deleteSet = {
    name: 'codrive.case_set.delete', description: '将用例集移入回收站并撤回进行中的评审。', method: 'POST',
    path: '/api/agent/case-sets/:set_id/delete',
    input: { set_id: id, base_version: count },
    output: z.object({ id, deleted: z.literal(true) }),
} satisfies CaseOperation;

const setActions = { delete: deleteSet, move: moveSet, publish: publishSet, archive: archiveSet, unarchive: restoreSet };
const reviewActions = { create: createReview, mark: markCase, close: closeReview, done: finishParticipation, comment: addComment };

function actionBranch<A extends string, S extends z.ZodRawShape>(action: A, fields: S) {
    return z.object({ action: z.literal(action), ...fields }).strict();
}

const setActionInput = {
    request_id: requestId,
    operation: z.discriminatedUnion('action', [
        actionBranch('delete', deleteSet.input),
        actionBranch('move', moveSet.input),
        actionBranch('publish', publishSet.input),
        actionBranch('archive', archiveSet.input),
        actionBranch('unarchive', restoreSet.input),
    ]),
};
const reviewActionInput = {
    request_id: requestId,
    operation: z.discriminatedUnion('action', [
        actionBranch('create', createReview.input),
        actionBranch('mark', markCase.input),
        actionBranch('comment', addComment.input),
        actionBranch('done', finishParticipation.input),
        actionBranch('close', closeReview.input),
    ]),
};
const reviewQueryInput = {
    set_id: optionalId.describe('按集合列出评审，与 review_id 二选一。'),
    review_id: optionalId.describe('按评审 ID 读取详情或评论。'),
    view: z.enum(['detail', 'comments']).optional().describe('仅用于 review_id；默认 detail。'),
    case_id: optionalId.describe('仅用于 comments，可限定单条用例。'),
};

const reviewQuery = z.object(reviewQueryInput).strict();

export const caseManagementOutputs = {
    'codrive.case_set.list': listSets.output,
    'codrive.case_markdown.import': importMarkdown.output,
    'codrive.case_set.act': z.union([publishSet.output, archiveSet.output, deleteSet.output]),
    'codrive.case_review.query': z.union([listReviews.output, readReview.output, listComments.output]),
    'codrive.case_review.act': z.union([createReview.output, markCase.output, addComment.output, finishParticipation.output, closeReview.output]),
};

export async function runCaseOperation(
    name: string, operation: CaseOperation, args: Record<string, unknown>,
    api: AgentApiClient, confirmation?: WriteConfirmationService,
) {
    const shape = operation.method === 'POST' ? { ...operation.input, request_id: requestId } : operation.input;
    const schema = z.object(shape).strict();
    try {
        const input = schema.parse(args);
        const { request_id, ...fields } = input;
        const path = operation.path.replace(/:(\w+)/g, (_, key: string) => {
            const value = fields[key];
            delete fields[key];
            return encodeURIComponent(String(value));
        });
        let result: unknown;
        if (operation.method === 'POST') {
            if (!confirmation) throw new Error('Missing write confirmation service');
            const blocked = confirmation.inspect({
                tool: name, args: { operation: operation.name, ...input }, token: getToolCallContext()?.confirmToken,
                summary: {
                    action: operation.description, fields: Object.entries(input).map(([label, value]) => ({
                        label, value: previewText(typeof value === 'string' ? value : JSON.stringify(value)),
                    })),
                },
            });
            if (blocked) return toToolResult(blocked);
            result = await api.request('POST', path, { request_id, fields });
        } else {
            const query = new URLSearchParams(Object.entries(fields).map(([key, value]): [string, string] => [key, String(value)]));
            result = await api.request('GET', path + (query.size ? '?' + query : ''));
        }
        return toBackendReadToolResult(operation.output, result, name);
    } catch (error) {
        if (error instanceof ZodError) return toToolResult(fromValidationError(error, schema, args));
        if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
        throw error;
    }
}

export function createCaseManagementTools(api: AgentApiClient, confirmation: WriteConfirmationService): McpTool[] {
    function actions<T extends z.ZodRawShape>(
        name: string, description: string, shape: T, operations: Record<string, CaseOperation>,
    ): McpTool {
        const schema = z.object(shape).strict();
        return {
            name, description, inputSchema: withConfirmToken(shape),
            async handle(args) {
                const parsed = schema.safeParse(args);
                if (!parsed.success) return toToolResult(fromValidationError(parsed.error, schema, args));
                const { request_id, operation } = parsed.data;
                const { action, ...fields } = operation;
                return runCaseOperation(name, operations[action], { ...fields, request_id }, api, confirmation);
            },
        };
    }
    return [
        {
            name: importMarkdown.name, description: importMarkdown.description,
            inputSchema: withConfirmToken({ ...importMarkdown.input, request_id: requestId }),
            handle: args => runCaseOperation(importMarkdown.name, importMarkdown, args, api, confirmation),
        },
        { name: listSets.name, description: listSets.description, inputSchema: listSets.input,
            handle: args => runCaseOperation(listSets.name, listSets, args, api) },
        {
            name: 'codrive.case_review.query', description: '查看用例评审列表、评审详情或讨论。',
            inputSchema: reviewQueryInput,
            async handle(args) {
                const parsed = reviewQuery.safeParse(args);
                if (!parsed.success) return toToolResult(fromValidationError(parsed.error, reviewQuery, args));
                const { view, ...fields } = parsed.data;
                let operation: CaseOperation = listReviews;
                if (view === 'comments') operation = listComments;
                else if (view === 'detail' || fields.review_id) operation = readReview;
                return runCaseOperation(this.name, operation, fields, api);
            },
        },
        actions('codrive.case_set.act', '移动、发布、归档、取消归档或删除指定用例集。发布默认排除草稿。', setActionInput, setActions),
        actions('codrive.case_review.act', '办理用例评审：create 发起，mark 标记用例，comment 评论，done 完成本人的评审，close 关闭整场评审并裁决。', reviewActionInput, reviewActions),
    ];
}
