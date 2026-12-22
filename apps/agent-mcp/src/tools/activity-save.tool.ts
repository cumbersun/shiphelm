import { Injectable, Optional } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { stableId, withConfirmToken } from './input-schema';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { confirmationDisplayFields } from './confirmation/display-names';

const attachmentInput = z.object({
    file_name: z.string().describe('带扩展名的文件名，例如 screenshot.png。'),
    content_base64: z.string().describe('文件内容的 base64。单个文件上限 5MB（编码前），更大的请从网页端上传。'),
    content_type: z.string().optional().describe('MIME 类型；省略时按文件名推断。'),
}).strict();

const activitySaveInput = {
    item_type: z.enum(['comment', 'topic', 'reply'])
        .describe('comment 普通评论、topic 带标题的话题、reply 对某条评论或话题的回复。系统事件贴由平台自动产生，不能写。'),
    id: stableId.optional()
        .describe('省略即新建；给出已有条目的 ID 即为编辑该条目。'),
    object_type: z.enum(['requirement', 'task', 'mission', 'feedback', 'project', 'bug']).optional()
        .describe('新建 comment/topic 时必填。task 指需求节点工作项；mission 指任务管理MIS独立任务；feedback 指反馈单FB编号。'),
    object_id: z.string().optional()
        .describe('新建 comment/topic 时必填；需求可直接给 REQ-XXXX、Bug 可直接给 BUG-XXXX。'),
    parent_item_id: stableId.optional().describe('新建 reply 时必填：要回复的那条评论或话题的 ID。'),
    parent_item_type: z.enum(['comment', 'topic']).optional().describe('配合 parent_item_id，默认 comment。'),
    title: z.string().optional().describe('话题标题，新建 topic 时必填。'),
    content: z.string().optional()
        .describe('markdown 正文。新建必填；编辑时除"仅把话题标记为已解决"外也必填。'),
    status: z.enum(['open', 'resolved']).optional()
        .describe('仅对话题有效：把话题标记为已解决或重新打开。'),
    mentioned_user_ids: z.array(z.string()).optional()
        .describe('要 @ 的用户 ID，会触发飞书通知。用 codrive.user.search 换取 ID，不要猜。'),
    attachments: z.array(attachmentInput).optional()
        .describe('随本条动态一起提交的附件，最多 10 个。'),
    retained_attachment_ids: z.array(z.string()).optional()
        .describe('仅编辑时有意义：列出要保留的既有附件 ID，未列出的会被移除；不传则保持原样。'),
};

const activitySaveSchema = z.object(activitySaveInput).strict();

const ITEM_TYPE_LABELS: Record<string, string> = {
    comment: '评论',
    topic: '话题',
    reply: '回复',
};

/** 确认卡上展示的正文摘要长度。整段正文会把卡片撑得没法读。 */
const CONTENT_PREVIEW_LIMIT = 80;

@Injectable()
export class ActivitySaveTool implements McpTool {
    readonly name = 'codrive.activity.save';
    readonly description =
        '在需求/任务/项目/Bug 的动态区（产品里也叫评论区）发表或编辑内容：评论、带标题的话题、'
        + '对某条的回复，也可把话题标记为已解决。**传 id 即为编辑该条，不传即新建。**'
        + '附件直接内联 base64，不需要先单独上传再引用。'
        + '注意：如果你此刻正是在动态区里被 @ 之后作答，你的回复会由平台直接发出，不要再调用本工具重复发一遍。';
    readonly inputSchema = withConfirmToken(activitySaveInput);

    constructor(private readonly executor: AgentWriteExecutor, @Optional() private readonly agentApi?: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = activitySaveSchema.parse(args);
            const label = ITEM_TYPE_LABELS[input.item_type] ?? input.item_type;
            const fields: Array<{ label: string; value: string }> = [];
            if (input.object_id) {
                const key = input.object_type === 'task' ? 'work_item_id' : `${input.object_type}_id`;
                const display = input.object_type
                    ? await confirmationDisplayFields({ [key]: input.object_id }, this.agentApi) : {};
                fields.push({ label: '对象', value: String(display[key] ?? input.object_id) });
            }
            if (input.parent_item_id) fields.push({ label: '回复目标', value: input.parent_item_id });
            if (input.title) fields.push({ label: '标题', value: input.title });
            if (input.content) fields.push({ label: '正文', value: previewContent(input.content) });
            if (input.status) fields.push({ label: '状态', value: input.status });
            if (input.mentioned_user_ids?.length) {
                fields.push({ label: '@ 提及', value: `${input.mentioned_user_ids.length} 人` });
            }
            // 确认卡只列文件名与大小：base64 正文动辄几 MB，整段塞进卡片会把它彻底撑爆。
            if (input.attachments?.length) {
                fields.push({
                    label: '附件',
                    value: input.attachments
                        .map((item) => `${item.file_name}（${formatBase64Size(item.content_base64)}）`)
                        .join('、'),
                });
            }
            return this.executor.execute({
                tool: this.name,
                target: {
                    type: 'activity',
                    id: input.id ?? input.object_id ?? input.parent_item_id ?? '',
                },
                arguments: input,
                method: 'POST',
                path: '/api/agent/activity/items',
                confirmSummary: {
                    action: `${input.id ? '编辑' : '发表'}${label}`,
                    fields,
                },
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, activitySaveSchema));
            throw error;
        }
    }
}

function previewContent(content: string): string {
    const collapsed = content.replace(/\s+/g, ' ').trim();
    return collapsed.length > CONTENT_PREVIEW_LIMIT
        ? `${collapsed.slice(0, CONTENT_PREVIEW_LIMIT)}…`
        : collapsed;
}

function formatBase64Size(base64: string): string {
    // base64 每 4 个字符编码 3 字节，末尾的 = 是补位不计入。
    const padding = base64.endsWith('==') ? 2 : base64.endsWith('=') ? 1 : 0;
    const bytes = Math.floor(base64.length / 4) * 3 - padding;
    if (bytes <= 0) return '0B';
    if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)}MB`;
    if (bytes >= 1024) return `${Math.round(bytes / 1024)}KB`;
    return `${bytes}B`;
}
