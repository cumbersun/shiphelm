import { z } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { entityRefMatches } from './entity-ref';
import { stableId } from './input-schema';
import { buildConfirmSummary } from './confirmation/confirm-summary';
import { fromAgentApiError, fromValidationError, internalFailure, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';

const targetType = z.enum(['PRODUCT', 'QUICK_OPT']);
export const requirementOperationShape = {
    operation: z.enum(['switch_type', 'delete']).optional().describe('已有需求的独立操作，切换流程或删除。新建和普通字段更新省略。'),
    target_type: targetType.optional().describe('仅 switch_type 使用。PRODUCT 为常规需求，QUICK_OPT 为快速优化。'),
};

const input = z.discriminatedUnion('operation', [
    z.object({ operation: z.literal('delete'), id: stableId, expected_version: z.string().min(1).optional() }).strict(),
    z.object({ operation: z.literal('switch_type'), id: stableId, target_type: targetType }).strict(),
]);
const context = z.object({ requirement: z.object({
    id: z.string().uuid(), requirement_no: z.string().min(1), title: z.string(), version: z.string().min(1),
}) });
const template = z.object({ name: z.string().min(1), id: z.string().uuid() });
const tasks = z.array(z.object({ title: z.string(), nodeTitle: z.string() }));
const preview = z.object({
    targetType, currentType: targetType, noop: z.boolean(),
    sourceVersion: z.string().min(1), planVersion: z.string().min(1),
    fromTemplate: template, toTemplate: template,
    nodes: z.array(z.object({ title: z.string(), action: z.string() })),
    tasks: z.object({ archived: tasks, restored: tasks, created: tasks }), warnings: z.array(z.string()),
});

export async function runRequirementOperation(raw: Record<string, unknown>, api: AgentApiClient | undefined, executor: AgentWriteExecutor) {
    const parsed = input.safeParse(raw);
    if (!parsed.success) return toToolResult(fromValidationError(parsed.error, input, raw));
    if (!api) return toToolResult(internalFailure());
    const args = parsed.data;
    try {
        const current = context.safeParse(await api.request('GET', `/api/agent/requirements/${encodeURIComponent(args.id)}/context`));
        if (!current.success) return toToolResult(internalFailure());
        const row = current.data.requirement;
        if (!entityRefMatches(args.id, row.id, row.requirement_no)) return toToolResult(internalFailure());
        const path = `/api/agent/requirements/${encodeURIComponent(row.id)}`;
        const target = { type: 'requirement', id: row.id };
        const display = `${row.requirement_no} ${row.title}`;
        if (args.operation === 'delete') {
            if (args.expected_version !== undefined && args.expected_version !== row.version) {
                return toToolResult({ok:false,status:'failed',result:null,error:{code:'OBJECT_VERSION_CONFLICT',message:'需求已变化，请重新读取后确认删除。',details:null}});
            }
            return executor.execute({tool:'codrive.requirement.delete',target,method:'DELETE',path,
                arguments:{requirement_id:row.id,expected_version:row.version},
                confirmSummary:buildConfirmSummary('删除需求',{requirement:display},[['requirement','需求']])});
        }
        const plan = preview.safeParse(await api.request('GET', `${path}/type-switch/preview?target_type=${args.target_type}`));
        if (!plan.success || plan.data.targetType !== args.target_type) return toToolResult(internalFailure());
        const p = plan.data;
        if (p.noop) return toToolResult({ok:false,status:'failed',result:null,error:{code:'NO_CHANGE',message:`${display} 已使用${p.toTemplate.name}。`,details:null}});
        const fields: Record<string, string> = {requirement:display, from:p.fromTemplate.name, to:p.toTemplate.name,
            nodes:p.nodes.map(n=>`${n.title} (${n.action})`).join('、')};
        for (const [key, items] of Object.entries(p.tasks)) {
            fields[key] = `${items.length} 项` + (items.length ? ' · ' + items.map(t=>`${t.nodeTitle}/${t.title}`).join('、') : '');
        }
        if (p.warnings.length) fields.warnings = p.warnings.join('；');
        return executor.execute({tool:'codrive.requirement.switch_type',target,method:'POST',path:path+'/type-switch',
            arguments:{requirement_id:row.id,target_type:args.target_type,source_version:p.sourceVersion,plan_version:p.planVersion},
            confirmSummary:buildConfirmSummary('切换需求流程',fields,[['requirement','需求'],['from','当前流程'],['to','目标流程'],['nodes','节点影响'],['archived','归档任务'],['restored','恢复任务'],['created','新增任务'],['warnings','提示']])});
    } catch (e) {
        if (e instanceof AgentApiError) return toToolResult(fromAgentApiError(e));
        throw e;
    }
}
