import { describe, expect, it } from 'vitest';
import { AGENT_MCP_WRITE_TOOL_NAMES } from '../tool-catalog';
import { SaveFeedbackTool,ActFeedbackTool } from '../feedback-write.tools';
import { TopicListTool,TopicGetTool,SaveTopicTool,SaveDiscussionTool } from '../collaboration.tools';
import { SaveIterationTool } from '../iteration-write.tools';
import { SaveArtifactTool } from '../artifact-save.tool';
import { SaveMissionTool, DeleteMissionTool } from '../mission.tools';
import { MissionActTool } from '../mission-act.tool';
import { ActivitySaveTool } from '../activity-save.tool';
import { createCaseManagementTools } from '../case-management.tools';
import { CaseSetSaveTool } from '../case-set-save.tool';
import { DeleteWorkItemTool } from '../delete-work-item.tool';
import { GatePassTool } from '../gate-pass.tool';
import { GrantBugBatchTool } from '../grant-bug-batch.tool';
import { LinkProjectRequirementsTool } from '../link-project-requirements.tool';
import { NodeAssignTool } from '../node-assign.tool';
import { NodeTransitionTool } from '../node-transition.tool';
import { RemindBugTool } from '../remind-bug.tool';
import { ReviewActTool } from '../review-act.tool';
import { SaveBugTool } from '../save-bug.tool';
import { SaveLarkChatTool } from '../save-lark-chat.tool';
import { SaveProjectTool } from '../save-project.tool';
import { SaveRequirementTool } from '../save-requirement.tool';
import { SaveWorkItemTool } from '../save-work-item.tool';
import { StageAdvanceTool } from '../stage-advance.tool';
import { ArtifactUploadCompleteTool } from '../artifact-upload-complete.tool';

// T29 验收标准 4：写目录里的工具**全部**要能收确认票，一个都不能漏。
// 此前"写前要确认"只有 6/13 个工具的 describe 提过，剩下 7 个只字未提——
// 这条守门测试就是防止那种不一致再次出现，也防止将来新增写工具时漏挂。

const executor = { execute: () => Promise.resolve({ content: [] }) } as never;
// node.assign 还要读一次需求上下文把 node_code 翻成稳定 ID，因此比别的写工具多注入一个客户端。
const agentApi = { request: () => Promise.resolve({ nodes: [] }) } as never;
const confirmationService = { inspect: () => undefined, grantBatch: () => undefined } as never;

const WRITE_TOOLS = [
    new SaveTopicTool(executor,agentApi),new SaveDiscussionTool(executor),
    new ActivitySaveTool(executor),
    new SaveIterationTool(executor,agentApi),
    new SaveFeedbackTool(executor,agentApi),new ActFeedbackTool(executor,agentApi),
    new SaveArtifactTool(executor,agentApi),
    new SaveMissionTool(executor, agentApi),
    new DeleteMissionTool(executor, agentApi),
    new MissionActTool(executor),
    // F25：授权工具不写库，注入的是确认服务而不是写执行器——但它同样要能收确认票，
    // 而且正因为它铸的是批量写授权，漏挂确认票的后果比普通写工具更重。
    new GrantBugBatchTool(confirmationService),
    // 用例管理（§8）：backend 端点收原始载荷（幂等靠 request_id），不走写执行器，
    // 确认门禁在工具体内走确认服务——但确认票的口径与其他写工具完全一致。
    ...createCaseManagementTools(agentApi, confirmationService).filter(tool => 'confirm_token' in tool.inputSchema),
    new CaseSetSaveTool(confirmationService, agentApi),
    new DeleteWorkItemTool(executor),
    new GatePassTool(executor),
    new LinkProjectRequirementsTool(executor),
    new NodeAssignTool(executor, agentApi),
    new NodeTransitionTool(executor),
    new RemindBugTool(executor),
    new ReviewActTool(executor),
    new SaveBugTool(executor),
    // 协作群：create 会真的在飞书建群拉人、unbind 不可逆，是本目录里外部后果最重的一个。
    new SaveLarkChatTool(executor),
    new SaveProjectTool(executor),
    new SaveRequirementTool(executor),
    new SaveWorkItemTool(executor),
    new StageAdvanceTool(executor),
    new ArtifactUploadCompleteTool(executor),
];

/**
 * REQ-3560：写目录里唯一不挂确认票的工具。
 *
 * codrive.artifact.upload.prepare 归 WRITE 目录是因为它发放的是一枚可写对象存储的临时凭证
 * ——归到 read 就等于让 codrive:read 凭据换出写存储的能力。但按已批准的技术设计（§10.4、§13.3），
 * 它只建 DRAFT、不产生任何用户可见记录，用户可见的写入发生在 .complete，确认卡挂在那一步。
 *
 * 这条豁免是刻意写在明处的，不是把守卫放宽：
 * 已知代价是"未经用户确认即发放写存储凭证"，其量化闸门是后端的每用户 10 个未过期 DRAFT
 * 上限 + 300 秒 TTL + 对象 Key 只由后端生成 + 签名锁死 Content-Type/Content-Length。
 * 若日后要收紧，改法是给 prepare 也挂确认票并把它从本清单移除。
 */
/**
 * REQ-5209：写目录里第二个不挂确认票的工具。
 *
 * codrive.image.upload 归 WRITE 目录同样是因为它确实写存储——codrive:read 凭据不该换出
 * 上传能力。但它只把字节换成一个 URL，不创建、不修改任何用户可见的对象；用户能看到这张图，
 * 是因为随后那次 bug.save / requirement.save 把 URL 作为 <img> 写进了正文，**确认卡挂在那一步**。
 * 每贴一张截图先弹一次确认卡，会把"说明一个问题"变成一场问答，而真正该被确认的是那条 Bug 的内容。
 *
 * 这条豁免同样写在明处，不是把守卫放宽：
 * 已知代价是"未经用户确认即写入一个存储对象"，其量化闸门是
 *   5 MiB 单图上限 + 只收 image/*（按真实字节的魔数判，不信调用方给的 content_type）
 *   + 对象 Key 只由后端生成 + 权限复用富文本物料上传那条平台边界（网页上能往富文本贴图的人才能用）。
 * 若日后要收紧，改法是给它也挂确认票并把它从本清单移除。
 */
const WRITE_TOOLS_WITHOUT_CONFIRMATION: readonly string[] = [
    'codrive.artifact.upload.prepare',
    'codrive.image.upload',
];

describe('write tools expose confirm_token', () => {
    it('covers every tool in the write catalog — no more, no less', () => {
        // save-bug / save-project / save-requirement / save-work-item 内部会按有没有 id
        // 分流成 create/update 两个 tool 名，所以这里比对的是各工具自报的主名。
        const covered = new Set<string>(WRITE_TOOLS.map((tool) => tool.name));
        const exempt = new Set(WRITE_TOOLS_WITHOUT_CONFIRMATION);
        for (const name of AGENT_MCP_WRITE_TOOL_NAMES) {
            if (exempt.has(name)) continue;
            expect(covered.has(name), `write tool ${name} is missing from this guard`).toBe(true);
        }
        // 豁免清单只允许列出确实在写目录里的工具名，防止它变成挡住笔误的橡皮图章。
        for (const name of WRITE_TOOLS_WITHOUT_CONFIRMATION) {
            expect(
                (AGENT_MCP_WRITE_TOOL_NAMES as readonly string[]).includes(name),
                `exempt tool ${name} is not in the write catalog`,
            ).toBe(true);
            expect(covered.has(name), `exempt tool ${name} must not be listed in WRITE_TOOLS`).toBe(false);
        }
        expect(WRITE_TOOLS).toHaveLength(AGENT_MCP_WRITE_TOOL_NAMES.length - WRITE_TOOLS_WITHOUT_CONFIRMATION.length);
    });

    it.each(WRITE_TOOLS.map((tool) => [tool.name, tool] as const))(
        '%s advertises an optional confirm_token with the shared wording',
        (_name, tool) => {
            const field = (tool.inputSchema as Record<string, { isOptional?: () => boolean; description?: string }>).confirm_token;

            expect(field).toBeDefined();
            // 必须是可选的：第一次调用本来就不该带，设成必填会把整条链路卡死。
            expect(field.isOptional?.()).toBe(true);
            // 口径必须来自共享常量，不许各工具自己写一套说法。
            expect(field.description).toContain('第一次调用本工具时不要传这个字段');
            const controls = tool.inputSchema as Record<string, { isOptional?: () => boolean }>;
            expect(controls.confirmation_mode?.isOptional?.()).toBe(true);
            expect(controls.authorization_note?.isOptional?.()).toBe(true);
        },
    );
});
