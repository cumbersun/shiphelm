import { TopicListTool,TopicGetTool,SaveTopicTool,SaveDiscussionTool } from './collaboration.tools';
import { SaveIterationTool,PreviewIterationCalendarTool } from './iteration-write.tools';
import { SaveFeedbackTool,ActFeedbackTool } from './feedback-write.tools';
import { SaveArtifactTool } from './artifact-save.tool';
import { FeedbackGetTool, FeedbackListTool, ReleaseQueryTool } from './business-read.tools';
import { WorkloadQueryTool } from './workload-query.tool';
import { MissionListTool, SaveMissionTool, DeleteMissionTool } from './mission.tools';
import { Module } from '@nestjs/common';
import { BackendModule } from '../backend/backend.module';
import { ActionIdFactory } from './action-id';
import { ActionResultTool } from './action-result.tool';
import { AuditListTool } from './audit-list.tool';
import { ArtifactGetTool } from './artifact-get.tool';
import { ArtifactUploadCompleteTool } from './artifact-upload-complete.tool';
import { ArtifactUploadPrepareTool } from './artifact-upload-prepare.tool';
import { ImageUploadTool } from './image-upload.tool';
import { BugBatchGetTool } from './bug-batch-get.tool';
import { RequirementBatchGetTool } from './requirement-batch-get.tool';
import { BugGetTool } from './bug-get.tool';
import { BugSearchTool } from './bug-search.tool';
import { BugRemindCandidatesTool } from './bug-remind-candidates.tool';
import { CaseFieldRuleListTool } from './case-field-rule-list.tool';
import { CaseSetGetTool } from './case-set-get.tool';
import { CaseSetSaveTool } from './case-set-save.tool';
import { CaseWriteRequestGetTool } from './case-write-request-get.tool';
import {
    ContextV1BrowseTool,
    // ContextV1ReadTool, // Legacy 对象直读实现保留，但不再注册为 MCP Tool。
} from './context-v1.tools';
import { ContextV2ReadTool, ContextV2SearchTool } from './context-v2.tools';
import { CurrentUserTool } from './current-user.tool';
import { ActivityAttachmentGetTool } from './activity-attachment-get.tool';
import { ActivityListTool } from './activity-list.tool';
import { ActivitySaveTool } from './activity-save.tool';
import { DeleteWorkItemTool } from './delete-work-item.tool';
import { EntityResolveTool } from './entity-resolve.tool';
import { EnumListTool } from './enum-list.tool';
import { GatePassTool } from './gate-pass.tool';
import { LinkProjectRequirementsTool } from './link-project-requirements.tool';
import { CONTEXT_MCP_TOOL, MCP_TOOL, type McpTool } from './mcp-tool.interface';
import { NodeAssignTool } from './node-assign.tool';
import { NodeTransitionTool } from './node-transition.tool';
import { RequirementContextTool } from './requirement-context.tool';
import { RemindBugTool } from './remind-bug.tool';
import { RequirementListTool } from './requirement-list.tool';
import { RequirementNodeSearchTool } from './requirement-node-search.tool';
import { ReviewActTool } from './review-act.tool';
import { ReviewGetTool } from './review-get.tool';
import { ScheduleQueryTool } from './schedule-query.tool';
import { TaskSearchTool } from './task-search.tool';
import { MissionGetTool } from './mission-get.tool';
import { MissionActTool } from './mission-act.tool';
import { ProjectListTool } from './project-list.tool';
import { BusinessListTool, SpaceListTool, TemplateListTool } from './reference-list.tools';
import { IterationListTool, RequirementArtifactsTool } from './reference-extra.tools';
import { LarkDocumentBlocksTool } from './lark-document-blocks.tool';
import { LarkBitableRecordsTool } from './lark-bitable-records.tool';
import { LarkSpreadsheetSheetsTool } from './lark-spreadsheet-sheets.tool';
import { LarkSpreadsheetValuesTool } from './lark-spreadsheet-values.tool';
import { LarkWikiNodeTool } from './lark-wiki-node.tool';
import { SaveBugTool } from './save-bug.tool';
import { SaveProjectTool } from './save-project.tool';
import { SaveRequirementTool } from './save-requirement.tool';
import { SaveWorkItemTool } from './save-work-item.tool';
import { StageAdvanceTool } from './stage-advance.tool';
import { UserSearchTool } from './user-search.tool';
import { ViewQueryTool } from './view-query.tool';
import { LarkChatGetTool } from './lark-chat-get.tool';
import { AbeeDailySummariesTool } from './abee-daily-summaries.tool';
import { AbeeTodosTool } from './abee-todos.tool';
import { AbeeDailySubmitTool } from './abee-daily-submit.tool';
import { ProjectGetTool } from './project-get.tool';
import { SaveLarkChatTool } from './save-lark-chat.tool';
import { WorkItemGetTool } from './work-item-get.tool';
import { WorkItemSearchTool } from './work-item-search.tool';
import { WorkbenchQueryTool } from './workbench-query.tool';
import { PendingConfirmationStore } from './confirmation/pending-confirmation.store';
import { WriteConfirmationService } from './confirmation/write-confirmation.service';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { AGENT_MCP_CONTEXT_TOOL_NAMES, AGENT_MCP_TOOL_NAMES } from './tool-catalog';
import { GrantBugBatchTool } from './grant-bug-batch.tool';

export { AGENT_MCP_CONTEXT_TOOL_NAMES, AGENT_MCP_TOOL_NAMES } from './tool-catalog';

import { AgentApiClient } from '../backend/agent-api-client.service';
import { createCaseManagementTools } from './case-management.tools';

const AGENT_MCP_TOOL_CANDIDATES = Symbol('AGENT_MCP_TOOL_CANDIDATES');
const CONTEXT_MCP_TOOL_CANDIDATES = Symbol('CONTEXT_MCP_TOOL_CANDIDATES');
const VERIFIED_MCP_TOOL_CATALOGS = Symbol('VERIFIED_MCP_TOOL_CATALOGS');

interface VerifiedMcpToolCatalogs {
    agentTools: McpTool[];
    contextTools: McpTool[];
}

function verifyToolCatalog(
    tools: McpTool[],
    expected: readonly string[],
    label: string,
): McpTool[] {
    const actual = tools.map((tool) => tool.name).sort();
    if (actual.length !== new Set(actual).size
        || actual.length !== expected.length
        || actual.some((name, index) => name !== expected[index])) {
        throw new Error(`invalid ${label} tool catalog: ${actual.join(',')}`);
    }
    return tools;
}

/**
 * 启动时统一校验两个 endpoint 的最终目录。
 *
 * 最终的 MCP_TOOL / CONTEXT_MCP_TOOL 都依赖此结果，因此 Nest 组装任一 endpoint
 * 前一定会执行本校验，避免只注册了一个无人消费的校验 provider。
 */
export function verifyMcpToolCatalogs(
    agentTools: McpTool[],
    contextTools: McpTool[],
): VerifiedMcpToolCatalogs {
    // T18-1.1（2026-08-17）：原先这里校验的是"两个目录互斥"——同一个工具同时出现在
    // 主目录和 Context 目录会直接抛错、服务起不来。该不变量已被有意推翻：主端点现在是
    // 能力全集（第三方只配一个 Endpoint），context 端点降级为受限别名。
    // 相应地把守卫反过来，仍保留一条有意义的约束：**context 目录必须是主目录的子集**，
    // 挡住"context 端点暴露了主端点不认识的能力"这种真正的错配。
    const agentNames = new Set(agentTools.map((tool) => tool.name));
    const contextOnlyNames = [...new Set(
        contextTools
            .map((tool) => tool.name)
            .filter((name) => !agentNames.has(name)),
    )].sort();
    if (contextOnlyNames.length > 0) {
        throw new Error(
            `invalid MCP tool catalogs: Context catalog exposes tools missing from the Agent catalog: ${contextOnlyNames.join(',')}`,
        );
    }

    return {
        agentTools: verifyToolCatalog(agentTools, AGENT_MCP_TOOL_NAMES, 'Agent MCP'),
        contextTools: verifyToolCatalog(
            contextTools,
            AGENT_MCP_CONTEXT_TOOL_NAMES,
            'Context MCP',
        ),
    };
}

/**
 * 主 endpoint 提供完整目录（含 Context browse/search/read）；context 端点另有一份只含
 * Context 读工具的受限目录 CONTEXT_MCP_TOOL。
 * McpServerFactory 按请求组装对应子集。
 *
 * 2026-08-14 第一波无损合并：create/update 合成 4 个 .save 工具；6 个单类型
 * .resolve 删除，统一走能力超集 EntityResolveTool。目录见 tool-catalog.ts。
 */
@Module({
    imports: [BackendModule],
    providers: [
        PendingConfirmationStore,
        WriteConfirmationService,
        ActionIdFactory,
        AgentWriteExecutor,
        ArtifactGetTool,
        TopicListTool,TopicGetTool,SaveTopicTool,SaveDiscussionTool,
        SaveIterationTool,PreviewIterationCalendarTool,
        SaveFeedbackTool,ActFeedbackTool,
        SaveArtifactTool,
        ArtifactUploadPrepareTool,
        ImageUploadTool,
        ArtifactUploadCompleteTool,
        ContextV1BrowseTool,
        // ContextV1ReadTool, // Legacy 对象直读 Tool 下线；实现留在 context-v1.tools.ts。
        ContextV2SearchTool,
        ContextV2ReadTool,
        RequirementContextTool,
        RequirementListTool,
        RequirementNodeSearchTool,
        ReviewActTool,
        ReviewGetTool,
        ScheduleQueryTool,
        TaskSearchTool,
        FeedbackGetTool, FeedbackListTool, ReleaseQueryTool,
        WorkloadQueryTool,
        MissionListTool, SaveMissionTool, DeleteMissionTool,
        MissionGetTool,
        MissionActTool,
        ProjectListTool,
        TemplateListTool,
        SpaceListTool,
        BusinessListTool,
        IterationListTool,
        RequirementArtifactsTool,
        LarkDocumentBlocksTool,
        LarkBitableRecordsTool,
        LarkSpreadsheetSheetsTool,
        LarkSpreadsheetValuesTool,
        LarkWikiNodeTool,
        EntityResolveTool,
        UserSearchTool,
        ViewQueryTool,
        CurrentUserTool,
        LarkChatGetTool,
        AbeeDailySummariesTool,
        AbeeTodosTool,
        AbeeDailySubmitTool,
        SaveLarkChatTool,
        ProjectGetTool,
        WorkItemGetTool,
        WorkItemSearchTool,
        WorkbenchQueryTool,
        AuditListTool,
        BugSearchTool,
        BugGetTool,
        BugBatchGetTool,
        CaseFieldRuleListTool,
        CaseSetGetTool,
        CaseSetSaveTool,
        CaseWriteRequestGetTool,
        RequirementBatchGetTool,
        BugRemindCandidatesTool,
        ActivityListTool,
        ActivitySaveTool,
        ActivityAttachmentGetTool,
        EnumListTool,
        SaveBugTool,
        GrantBugBatchTool,
        RemindBugTool,
        SaveProjectTool,
        SaveRequirementTool,
        NodeAssignTool,
        NodeTransitionTool,
        StageAdvanceTool,
        GatePassTool,
        LinkProjectRequirementsTool,
        SaveWorkItemTool,
        DeleteWorkItemTool,
        ActionResultTool,
        // Nest 无 Angular 式 multi provider：用工厂把工具聚合成数组。
        // 新增主目录工具：在上方登记 provider，并加入主目录 candidates inject 列表。
        // 新增 Context 工具：加入 Context 目录 candidates inject 列表。
        {
            provide: AGENT_MCP_TOOL_CANDIDATES,
            useFactory: (api: AgentApiClient, confirmation: WriteConfirmationService, ...tools: McpTool[]) => [...tools, ...createCaseManagementTools(api, confirmation)],
            inject: [
                AgentApiClient, WriteConfirmationService,
                ArtifactGetTool,
                TopicListTool,TopicGetTool,SaveTopicTool,SaveDiscussionTool,
        SaveIterationTool,PreviewIterationCalendarTool,
        SaveFeedbackTool,ActFeedbackTool,
        SaveArtifactTool,
        ArtifactUploadPrepareTool,
                ImageUploadTool,
                ArtifactUploadCompleteTool,
                RequirementContextTool,
                RequirementListTool,
                RequirementNodeSearchTool,
                ReviewActTool,
                ReviewGetTool,
                ScheduleQueryTool,
                TaskSearchTool,
        FeedbackGetTool, FeedbackListTool, ReleaseQueryTool,
        WorkloadQueryTool,
        MissionListTool, SaveMissionTool, DeleteMissionTool,
                MissionGetTool,
                MissionActTool,
                ProjectListTool,
                TemplateListTool,
                SpaceListTool,
                BusinessListTool,
                IterationListTool,
                RequirementArtifactsTool,
                LarkDocumentBlocksTool,
                LarkBitableRecordsTool,
                LarkSpreadsheetSheetsTool,
                LarkSpreadsheetValuesTool,
                LarkWikiNodeTool,
                EntityResolveTool,
                UserSearchTool,
                ViewQueryTool,
                CurrentUserTool,
                LarkChatGetTool,
                AbeeDailySummariesTool,
                AbeeTodosTool,
                AbeeDailySubmitTool,
        SaveLarkChatTool,
        ProjectGetTool,
                WorkItemGetTool,
                WorkItemSearchTool,
                WorkbenchQueryTool,
                AuditListTool,
                BugSearchTool,
                BugGetTool,
                BugBatchGetTool,
                CaseFieldRuleListTool,
                CaseSetGetTool,
                CaseSetSaveTool,
                CaseWriteRequestGetTool,
                RequirementBatchGetTool,
                BugRemindCandidatesTool,
                ActivityListTool,
        ActivitySaveTool,
        ActivityAttachmentGetTool,
                EnumListTool,
                SaveBugTool,
                GrantBugBatchTool,
                RemindBugTool,
                SaveProjectTool,
                SaveRequirementTool,
                NodeAssignTool,
                NodeTransitionTool,
                StageAdvanceTool,
                GatePassTool,
                LinkProjectRequirementsTool,
                SaveWorkItemTool,
                DeleteWorkItemTool,
                ActionResultTool,
                // Context browse/search/read 同时进主目录。与下方 CONTEXT_MCP_TOOL_CANDIDATES
                // 注入的是同一批单例实例；context 端点只暴露 Context 能力。
                ContextV1BrowseTool,
                // ContextV1ReadTool, // Legacy 对象直读 Tool 不再公开。
                ContextV2SearchTool,
                ContextV2ReadTool,
            ],
        },
        {
            provide: CONTEXT_MCP_TOOL_CANDIDATES,
            useFactory: (...tools: McpTool[]) => tools,
            inject: [
                ContextV1BrowseTool,
                // ContextV1ReadTool, // Legacy 对象直读 Tool 不再公开。
                ContextV2SearchTool,
                ContextV2ReadTool,
            ],
        },
        {
            provide: VERIFIED_MCP_TOOL_CATALOGS,
            useFactory: verifyMcpToolCatalogs,
            inject: [AGENT_MCP_TOOL_CANDIDATES, CONTEXT_MCP_TOOL_CANDIDATES],
        },
        {
            provide: MCP_TOOL,
            useFactory: (catalogs: VerifiedMcpToolCatalogs) => catalogs.agentTools,
            inject: [VERIFIED_MCP_TOOL_CATALOGS],
        },
        {
            provide: CONTEXT_MCP_TOOL,
            useFactory: (catalogs: VerifiedMcpToolCatalogs) => catalogs.contextTools,
            inject: [VERIFIED_MCP_TOOL_CATALOGS],
        },
    ],
    exports: [MCP_TOOL, CONTEXT_MCP_TOOL],
})
export class ToolsModule {}
