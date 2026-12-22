import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { artifactTarget, artifactTargetCollection } from './artifact-target';
import { entityRefMatches } from './entity-ref';
import { withConfirmToken } from './input-schema';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { fromAgentApiError, fromValidationError, internalFailure, toToolResult } from './result';
import { buildConfirmSummary } from './confirmation/confirm-summary';

import { childKind, removeChild } from './child-removal';

const input = {
    target: artifactTarget.describe('文档归属：WI或MIS支持文本/链接/编辑/定稿；Bug仅新增原生文档链接；项目文件用upload.prepare/complete。'),
    id: z.string().trim().optional().describe('移除时为子对象UUID；修改时为ART编号/UUID；省略为新建。Bug文档ID和项目material_id不是ART。'),
    expected_version: z.string().optional().describe('可显式使用artifact.get的版本；省略则工具读取元数据后固化进确认快照。'),
    title: z.string().optional(),
    artifact_info: z.string().optional().describe('文档自身正文，只有明确要求创建/编辑正文才填写；空串可清空。不是操作说明。'),
    format: z.enum(['markdown', 'html', 'text']).optional(),
    source_url: z.string().url().optional().describe('创建链接时使用，不读取远程URL；与正文互斥。已有链接仅能改标题。'),
    artifact_type: z.enum(['WORK_ITEM_INPUT', 'FINAL']).optional().describe('创建沿用上传默认FINAL；修改仅单独设置FINAL定稿，不与改正文合并。其他FINAL不降级。'),
};
// Shape checks select an unambiguous transport route; business values and limits stay in backend.
const editableTarget=artifactTarget.extend({type:z.enum(['work_item','mission'])});
const createLinkTarget=artifactTarget.extend({type:z.enum(['work_item','mission','bug'])});
const schema=z.union([
 z.object({...input,target:editableTarget,id:z.undefined(),expected_version:z.undefined(),artifact_info:z.string(),source_url:z.undefined()}).strict(),
 z.object({...input,target:createLinkTarget,id:z.undefined(),expected_version:z.undefined(),source_url:z.string().url(),artifact_info:z.undefined(),format:z.undefined()}).strict(),
 z.object({...input,target:editableTarget,id:z.string(),title:z.string(),artifact_info:z.undefined(),format:z.undefined(),source_url:z.undefined(),artifact_type:z.undefined()}).strict(),
 z.object({...input,target:editableTarget,id:z.string(),artifact_info:z.string(),source_url:z.undefined(),artifact_type:z.undefined()}).strict(),
 z.object({...input,target:editableTarget,id:z.string(),artifact_type:z.literal('FINAL'),title:z.undefined(),artifact_info:z.undefined(),format:z.undefined(),source_url:z.undefined()}).strict(),
]);
const ownerNo: Record<string, string> = { work_item: 'work_item_no', mission: 'missionNo', bug: 'bug_no', project: 'project_no' };
@Injectable()
export class SaveArtifactTool implements McpTool {
    readonly name = 'codrive.artifact.save';
    readonly description = '移除子项用 operation=delete、target、id、child_kind。需求节点的回传文档归属父需求：target.type=requirement，用 requirement.context 的 node_documents 返回的 document_id，child_kind=document。需求还支持产物/附件，独立任务支持产物，Bug 支持文档/附件，项目支持附件。'
        + '创建或修改时，WI/MIS 可新建文本或链接、改标题或正文、单独设 FINAL 并保留其他终稿。无 id 新建，有 id 修改；正文用 artifact_info，省略字段保留。Bug 仅新增原生链接；文件走上传三步，项目材料支持上传和读取。链接不抓取远程内容，不能改链接正文或定稿；二进制文件不能改文本。服务端校验权限、版本、确认与幂等，记录审计；内容写新版本，失败保留旧正文。外部同步以回执为准，结果不明用 action.result 对账。';
    readonly inputSchema = withConfirmToken({
        ...input,
        operation: z.literal('delete').optional().describe('移除明确指定的文档、产物或附件。'),
        child_kind: childKind.optional().describe('移除时必填，id 使用子对象 UUID。'),
        target: artifactTarget.extend({ type: z.enum(['work_item', 'mission', 'bug', 'project', 'requirement']) }).describe('父对象类型与编号或 UUID。移除需求节点回传文档时填写父需求，WI 或执行任务用于定位文档。'),
    });
    constructor(private readonly executor: AgentWriteExecutor, private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            if (args.operation === 'delete') return await removeChild(args, this.api, this.executor);
            const { target, id, expected_version, ...fields } = schema.parse(args);
            const collection = artifactTargetCollection(target.type);
            const owner = await this.api.request<Record<string, unknown>>('GET', `/api/agent/${collection}/${encodeURIComponent(target.id)}`);
            const ownerID = target.type === 'work_item' ? owner.work_item_id : owner.id;
            if (typeof ownerID !== 'string' || !entityRefMatches(target.id, ownerID, owner[ownerNo[target.type]])) return toToolResult(internalFailure());
            const bound = { type: target.type, id: ownerID };
            const ownerTitle = String(owner.title ?? owner.name ?? owner[ownerNo[target.type]] ?? ownerID);
            let artifactID: string | undefined; let version = expected_version; let artifactTitle: string | undefined;
            if (id) {
                const current = await this.api.request<Record<string, unknown>>('GET', `/api/agent/artifacts/${encodeURIComponent(id)}?content_mode=metadata`);
                if (!entityRefMatches(id, current.artifact_id, current.artifact_no) || typeof current.artifact_id !== 'string') return toToolResult(internalFailure());
                artifactID = current.artifact_id; artifactTitle = String(current.title ?? current.file_name ?? artifactID);
                version ??= typeof current.version === 'string' ? current.version : undefined;
                if (!version) return toToolResult({ ok: false, status: 'failed', result: null, error: { code: 'PRECONDITION_FAILED', message: '文档版本不可用，请先完成配套后端更新。', details: null } });
            }
            const base = `/api/agent/${collection}/${encodeURIComponent(ownerID)}`;
            const finalize = artifactID && fields.artifact_type === 'FINAL';
            const path = artifactID ? `${base}/artifacts/${encodeURIComponent(artifactID)}${finalize ? '/finalization' : ''}`
                : `${base}/${target.type === 'bug' ? 'documents' : 'artifacts'}${fields.source_url ? '/links' : ''}`;
            return this.executor.execute({
                tool: this.name, target: { type: target.type, id: ownerID },
                arguments: artifactID ? { target: bound, artifact_id: artifactID, expected_version: version, patch: fields } : { target: bound, ...fields },
                method: artifactID && !finalize ? 'PATCH' : 'POST', path,
                confirmSummary: buildConfirmSummary(finalize ? '文档定稿' : artifactID ? '修改文档' : '新建文档', fields, [['title', '文档标题'], ['artifact_info', '文档正文'], ['source_url', '链接'], ['artifact_type', '产物类型']], { longTextKeys: new Set(['artifact_info']), extra: [['归属', ownerTitle], ...(artifactTitle ? [['文档', artifactTitle] as [string, string]] : [])] }),
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, schema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
