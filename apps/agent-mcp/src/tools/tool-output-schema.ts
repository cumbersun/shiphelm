import { topicEntity,topicPageResult } from './collaboration-schema';
import { iterationPreviewResult } from './iteration-write.tools';
import { feedbackGetResult, feedbackListResult, releaseQueryResult } from './business-read.tools';
import { workloadResult } from './workload-query.tool';
import { missionListResult, missionResult } from './mission-schema';
import { z, type ZodTypeAny } from 'zod';
import {
    activityAttachmentURLResult,
    abeeDailySummariesResult,
    abeeTodosResult,
    activityListResult,
    artifactGetResult,
    artifactUploadPrepareResult,
    auditListResult,
    bugBatchGetResult,
    bugGetResult,
    bugRemindCandidatesResult,
    bugSearchResult,
    businessListResult,
    caseFieldRuleListResult,
    caseSetGetResult,
    caseSetSaveResult,
    caseWriteRequestGetResult,
    currentUserResult,
    entityResolveResult,
    enumListResult,
    iterationListResult,
    larkChatGetResult,
    projectGetResult,
    missionGetResult,
    projectListResult,
    requirementArtifactsResult,
    larkDocumentBlocksResult,
    larkSpreadsheetSheetsResult,
    larkSpreadsheetValuesResult,
    larkBitableRecordsResult,
    larkWikiNodeResult,
    requirementBatchGetResult,
    requirementContextResult,
    requirementListResult,
    requirementNodeSearchResult,
    reviewGetResult,
    scheduleQueryResult,
    spaceListResult,
    taskSearchResult,
    imageUploadResult,
    templateListResult,
    userSearchResult,
    viewQueryResult,
    workItemGetResult,
    workItemSearchResult,
    workbenchQueryResult,
} from './read-result';
import {
    actionWriteResult,
    publicChangeRecordSchema,
    publicJsonValue,
    writeResultSchemaForTool,
} from './write-result-contract';

const changeRecord = publicChangeRecordSchema;
const nextChip = z.object({
    type: z.string(),
    label: z.string(),
    payload: z.record(z.unknown()),
}).passthrough();
const publicError = z.object({
    code: z.string(),
    message: z.string(),
    // z.unknown() is treated as optional by zod-to-json-schema. The explicit
    // JSON union keeps details required in the published MCP output schema.
    details: publicJsonValue,
});

/**
 * F25 批量建 Bug 的授权回执。门禁未启用时 batch_token / expires_at 为 null——
 * 那种环境下 codrive.bug.save 本来就不查票，编排流程照常走。
 */
const bugBatchGrantResult = z.object({
    batch_token: z.string().nullable(),
    granted_rows: z.number(),
    expires_at: z.string().nullable(),
    note: z.string(),
});

import { caseManagementOutputs, readMarkdown } from './case-management.tools';

const READ_RESULT_SCHEMAS: Readonly<Record<string, ZodTypeAny>> = {
 'codrive.topic.get':topicEntity,'codrive.topic.list':topicPageResult,
 'codrive.iteration.calendar.preview':iterationPreviewResult,
    'codrive.feedback.get': feedbackGetResult, 'codrive.feedback.list': feedbackListResult, 'codrive.release.query': releaseQueryResult,
    'codrive.workload.query': workloadResult,
 'codrive.mission.list': missionListResult, 'codrive.mission.get': z.union([missionResult, missionGetResult]),
    'codrive.abee.daily_summaries': abeeDailySummariesResult,
    'codrive.abee.todos': abeeTodosResult,
    'codrive.artifact.get': artifactGetResult,
    'codrive.artifact.upload.prepare': artifactUploadPrepareResult,
    'codrive.requirement.context': requirementContextResult,
    'codrive.requirement.list': requirementListResult,
    'codrive.requirement_node.search': requirementNodeSearchResult,
    'codrive.lark_chat.get': larkChatGetResult,
    'codrive.project.get': projectGetResult,
    'codrive.project.list': projectListResult,
    'codrive.image.upload': imageUploadResult,
    'codrive.template.list': templateListResult,
    'codrive.space.list': spaceListResult,
    'codrive.business.list': businessListResult,
    'codrive.bug.get': bugGetResult,
    'codrive.iteration.list': iterationListResult,
    'codrive.lark.bitable.records': larkBitableRecordsResult,
    'codrive.lark.document.blocks': larkDocumentBlocksResult,
    'codrive.lark.spreadsheet.sheets': larkSpreadsheetSheetsResult,
    'codrive.lark.spreadsheet.values': larkSpreadsheetValuesResult,
    'codrive.lark.wiki.node': larkWikiNodeResult,
    'codrive.requirement.artifacts': requirementArtifactsResult,
    'codrive.activity.list': activityListResult,
    'codrive.activity.attachment.get': activityAttachmentURLResult,
    'codrive.entity.resolve': entityResolveResult,
    'codrive.enum.list': enumListResult,
    'codrive.user.me': currentUserResult,
    'codrive.user.search': userSearchResult,
    'codrive.work_item.search': workItemSearchResult,
    'codrive.audit.list': auditListResult,
    'codrive.bug.search': bugSearchResult,
    'codrive.bug.batch_get': bugBatchGetResult,
    'codrive.requirement.batch_get': requirementBatchGetResult,
    'codrive.bug.remind_candidates': bugRemindCandidatesResult,
    'codrive.action.result': actionWriteResult,
    // F25：批次授权工具不写库，返回的是一张限次批次票，不套写结果契约。
    'codrive.bug.batch_grant': bugBatchGrantResult,
    // 用例管理（§8）：save 虽是写工具，但 backend 回的是业务 DTO（幂等靠 request_id，
    // 不走写信封），输出契约与三个读工具一起登记在这里。
    ...caseManagementOutputs,
    'codrive.case_field_rule.list': caseFieldRuleListResult,
    'codrive.case_set.get': z.union([caseSetGetResult, readMarkdown.output]),
    'codrive.case_set.save': caseSetSaveResult,
    'codrive.case_write_request.get': caseWriteRequestGetResult,
    // REQ-3774 G-1。注册工具却没在这里登记输出契约，服务起不来——
    // 这是「四处同步」之外的第五处，新增工具时别漏。
    'codrive.review.get': reviewGetResult,
    'codrive.schedule.query': scheduleQueryResult,
    'codrive.task.search': taskSearchResult,
    'codrive.view.query': viewQueryResult,
    'codrive.work_item.get': workItemGetResult,
    'codrive.workbench.query': workbenchQueryResult,
};

export function mcpOutputSchemaForTool(tool: string): ZodTypeAny {
    const writeResult = writeResultSchemaForTool(tool);
    const result = writeResult
        ?? READ_RESULT_SCHEMAS[tool];
    if (!result) throw new Error(`Missing MCP output schema for registered tool: ${tool}`);
    // Preserve the known contract and required fields while allowing the
    // public Agent backend to add fields at any object nesting level.
    const resultOutput = allowAdditiveObjectFields(result);
    return z.object({
        ok: z.boolean(),
        status: z.enum(['succeeded', 'failed']),
        resultType: z.enum(['complete', 'input_required']).optional(),
        action_id: z.string().optional(),
        result: z.union([resultOutput, z.null()]),
        result_ref: z.string().optional(),
        error: publicError.nullable(),
        change_records: z.array(changeRecord).optional(),
        next_chips: z.array(nextChip).optional(),
    });
}

function allowAdditiveObjectFields(schema: ZodTypeAny): ZodTypeAny {
    if (schema instanceof z.ZodObject) {
        const shape = Object.fromEntries(
            Object.entries(schema.shape).map(([key, child]) => [
                key,
                allowAdditiveObjectFields(child as ZodTypeAny),
            ]),
        );
        return z.object(shape).passthrough();
    }
    if (schema instanceof z.ZodArray) {
        return z.array(allowAdditiveObjectFields(schema.element));
    }
    if (schema instanceof z.ZodOptional) {
        return allowAdditiveObjectFields(schema.unwrap()).optional();
    }
    if (schema instanceof z.ZodNullable) {
        return allowAdditiveObjectFields(schema.unwrap()).nullable();
    }
    if (schema instanceof z.ZodUnion) {
        const options = schema.options.map((option: ZodTypeAny) => allowAdditiveObjectFields(option));
        return z.union(options as [ZodTypeAny, ZodTypeAny, ...ZodTypeAny[]]);
    }
    return schema;
}
