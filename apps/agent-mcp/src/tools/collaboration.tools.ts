import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { toBackendReadToolResult } from './read-result';
import { withConfirmToken } from './input-schema';
import { buildConfirmSummary } from './confirmation/confirm-summary';
import { fromAgentApiError, fromValidationError, internalFailure, toToolResult } from './result';
import { topicEntity, topicPageResult, materialSource, materialPreview } from './collaboration-schema';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
const enc = encodeURIComponent;
function fail(e: unknown, s: z.ZodTypeAny) { if (e instanceof ZodError)
    return toToolResult(fromValidationError(e, s)); if (e instanceof AgentApiError)
    return toToolResult(fromAgentApiError(e)); throw e; }
const listInput = { kind: z.enum(['rooms', 'topics', 'messages', 'documents', 'artifacts']).default('rooms'), room_id: z.string().optional(), topic_id: z.string().optional(), parent_message_id: z.string().optional(), cursor: z.string().optional(), limit: z.number().int().optional() };
@Injectable()
export class TopicListTool implements McpTool {
    readonly name = 'codrive.topic.list';
    readonly inputSchema = listInput;
    readonly description = '只读查询协作房间、议题、讨论消息、文档和产物元数据。默认当前用户可访问房间；topics需room_id，其余需topic_id；消息parent_message_id可分页读同一议题的顶层楼中楼。默认10最多100，按稳定ID升序，游标绑定当前用户/对象/父消息。正文摘要有界，文档正文用topic.get，产物只返回真实引用。房间私有文档仅创建人可见；议题内部mission不是MIS任务。无全量拉取、代理编排或配置读取。';
    constructor(private readonly api: AgentApiClient) { }
    async handle(args: Record<string, unknown>): Promise<McpToolResult> { const s = z.object(listInput).strict(); try {
        const a = s.parse(args);
        let path = '/api/agent/topic/rooms';
        if (a.kind === 'topics') {
            const route = z.object({ room_id: z.string() }).parse(a);
            path += `/${enc(route.room_id)}/topics`;
        }
        else if (a.kind !== 'rooms') {
            const route = z.object({ topic_id: z.string() }).parse(a);
            path = `/api/agent/topic/topics/${enc(route.topic_id)}/${a.kind}`;
        }
        const query: Record<string, unknown> = {};
        for (const [k, v] of Object.entries({ parent_message_id: a.parent_message_id, cursor: a.cursor, limit: a.limit }))
            if (v !== undefined)
                query[k] = v;
        const params = new URLSearchParams();
        for (const [k, v] of Object.entries(query))
            params.set(k, String(v));
        const qs = params.toString();
        return toBackendReadToolResult(topicPageResult, await this.api.request('GET', path + (qs ? '?' + qs : '')), this.name);
    }
    catch (e) {
        return fail(e, s);
    } }
}
const getInput = { kind: z.enum(['topic', 'document', 'artifact']).default('topic'), id: z.string(), content_offset: z.number().int().optional(), content_limit: z.number().int().optional(), expected_version: z.string().optional() };
function getPath(kind: string, id: string) { return `/api/agent/topic/${kind === 'topic' ? 'topics' : kind === 'document' ? 'documents' : 'artifacts'}/${enc(id)}`; }
@Injectable()
export class TopicGetTool implements McpTool {
    readonly name = 'codrive.topic.get';
    readonly inputSchema = getInput;
    readonly description = '读取已授权议题、文档或产物安全元数据和版本。文档每页最多4000字，content_range.next_offset续读时带expected_version绑定同一版本；截断片段不能当完整正文覆盖；先topic.list发现真实ID。产物返回元数据引用，不执行HTML、不暴露本机路径或工具/提示词配置。修改前使用返回version，不用消息ID冒充议题；私有材料额外校验创建人。';
    constructor(private readonly api: AgentApiClient) { }
    async handle(args: Record<string, unknown>): Promise<McpToolResult> { const s = z.object(getInput).strict(); try {
        const a = s.parse(args);
        return toBackendReadToolResult(topicEntity, await this.api.request('GET', getPath(a.kind, a.id) + (() => { const q = new URLSearchParams(); for (const [k, v] of Object.entries({ content_offset: a.content_offset, content_limit: a.content_limit, expected_version: a.expected_version }))
            if (v !== undefined)
                q.set(k, String(v)); return q.size ? '?' + q.toString() : ''; })()), this.name, row=>row[a.kind==='topic'?'topicId':a.kind==='document'?'docId':'artifactId']===a.id);
    }
    catch (e) {
        return fail(e, s);
    } }
}
const saveInput = { kind: z.enum(['topic', 'document']).default('topic'), id: z.string().optional(), room_id: z.string().optional(), topic_id: z.string().optional(), expected_version: z.string().optional(), title: z.string().optional(), summary: z.string().optional(), status: z.enum(['active', 'archived']).optional(), content: z.string().optional(), deliverable_type: z.string().optional() };
@Injectable()
export class SaveTopicTool implements McpTool {
    readonly name = 'codrive.topic.save';
    readonly inputSchema = withConfirmToken(saveInput);
    readonly description = '创建/部分修改议题或议题文档，统一.save。默认kind=topic；新议题需room_id/title，新文档需topic_id/title，visibility沿原生默认shared；不能修改ACL/provider/代理配置。修改传id，工具先读版本再确认，仅写点名字段；议题可改title/summary/status，文档可改title/content/deliverable_type。不删除，不启动代理；安全操作与SQL审计采用持久化意图/回执对账，结果不明停止重试，不能声称跨库原子回滚。';
    constructor(private readonly executor: AgentWriteExecutor, private readonly api: AgentApiClient) { }
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        const s = z.object(saveInput).strict(); try {
            const a = s.parse(args);
            const fields: Record<string, string> = {};
            for (const [k, v] of Object.entries({ title: a.title, summary: a.summary, status: a.status, content: a.content, deliverableType: a.deliverable_type }))
                if (v !== undefined)
                    fields[k] = v;
            let wire: Record<string, unknown> = { kind: a.kind, fields };
            let path: string;
            if (a.id) {
                const parsed = topicEntity.safeParse(await this.api.request('GET', getPath(a.kind, a.id)));
                if (!parsed.success)
                    return toToolResult(internalFailure());
                const current = parsed.data;
                if (current[a.kind === 'topic' ? 'topicId' : 'docId'] !== a.id)
                    return toToolResult(internalFailure());
                wire = { ...wire, id: a.id, topic_id: a.kind === 'topic' ? a.id : a.topic_id ?? current.topicId, expected_version: a.expected_version ?? current.version };
                path = getPath(a.kind, a.id);
            }
            else {
                if (a.kind === 'topic') {
                    wire = { ...wire, room_id: a.room_id };
                    z.object({room_id:z.string()}).parse(a);path = `/api/agent/topic/rooms/${enc(a.room_id ?? '')}/topics`;
                }
                else {
                    wire = { ...wire, topic_id: a.topic_id };
                    z.object({topic_id:z.string()}).parse(a);path = `/api/agent/topic/topics/${enc(a.topic_id ?? '')}/documents`;
                }
            }
            return this.executor.execute({ tool: this.name, target: { type: 'topic', id: a.id ?? a.topic_id ?? a.room_id ?? 'new' }, arguments: wire, method: a.id ? 'PATCH' : 'POST', path, confirmSummary: buildConfirmSummary(a.id ? '修改议题材料' : '新建议题材料', wire, [['fields', '点名变更']], {}) });
        }
        catch (e) {
            return fail(e, s);
        }
    }
}
const discussionInput = { topic_id: z.string(), content: z.string(), parent_message_id: z.string().optional() };
@Injectable()
export class SaveDiscussionTool implements McpTool {
    readonly name = 'codrive.discussion.save';
    readonly inputSchema = withConfirmToken(discussionInput);
    readonly description = '以当前登录用户记录议题讨论/回复，需确认；content中的@只作为文本，不创建代理回合、计划、自动任务或通知。回复父消息须属于同一议题且为顶层消息；不允许指定role/author，不冒充system或agent。新消息追加，稳定幂等键防重复；结果未知按action_id对账，禁止盲重试。';
    constructor(private readonly executor: AgentWriteExecutor) { }
    async handle(args: Record<string, unknown>): Promise<McpToolResult> { const s = z.object(discussionInput).strict(); try {
        const a = s.parse(args);
        const wire = { kind: 'message', topic_id: a.topic_id, fields: { content: a.content, ...(a.parent_message_id ? { parentMessageId: a.parent_message_id } : {}) } };
        return this.executor.execute({ tool: this.name, target: { type: 'topic', id: a.topic_id }, arguments: wire, method: 'POST', path: `/api/agent/topic/topics/${enc(a.topic_id)}/discussions`, confirmSummary: buildConfirmSummary('记录人工讨论（不启动代理）', wire, [['fields', '讨论内容']], {}) });
    }
    catch (e) {
        return fail(e, s);
    } }
}
const materialInput = { wiki_id: z.string(), items: z.array(materialSource) };
@Injectable()
export class SaveKnowledgeMaterialTool implements McpTool {
    readonly name = 'codrive.knowledge.material.save';
    readonly inputSchema = withConfirmToken(materialInput);
    readonly description = '向Nexus wiki追加材料，非飞书Wiki。一次1–10项URL或已授权文件引用（artifact_id，或target+document_id），不接收本机路径/任意storage key。先只读预检来源权限/校验和，确认绑定文件内容；后端按同一wiki的规范URL/文件hash去重，经Wiki scope受控导入，不借用workspace目标、不修改旧文档路径；旧slug请省略。回执逐项区分succeeded/failed/processing/unknown，外层成功仅表示批次已处理，只有all_ready=true才可说全部就绪。只重新提交明确failed项，并带该项回执attempt作为retry_attempt；未知/处理中禁止重试或换参数绕过。未改ACL/替换旧材料；Nexus异步解析或索引不冒充完成。';
    constructor(private readonly executor: AgentWriteExecutor, private readonly api: AgentApiClient) { }
    async handle(args: Record<string, unknown>): Promise<McpToolResult> { const s = z.object(materialInput).strict(); try {
        const a = s.parse(args);
        const p = materialPreview.safeParse(await this.api.request('POST', '/api/agent/knowledge/materials:preview', a));
        if (!p.success || p.data.wiki_id !== a.wiki_id || p.data.items.length !== a.items.length)
            return toToolResult(internalFailure());
        const wire = p.data;
        return this.executor.execute({ tool: this.name, target: { type: 'knowledge', id: a.wiki_id }, arguments: wire, method: 'POST', path: `/api/agent/knowledge/wikis/${enc(a.wiki_id)}/materials`, confirmSummary: buildConfirmSummary('追加Nexus知识材料（不修改权限）', wire, [['wiki_id', '知识库'], ['items', '逐项来源与校验']], {}) });
    }
    catch (e) {
        return fail(e, s);
    } }
}
