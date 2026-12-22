import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { larkChatGetResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const larkChatGetInput = {
    object_type: z.enum(['requirement', 'project']).describe('要查的是需求还是项目的协作群。'),
    object: z.string().describe(
        '对象引用：需求给稳定 ID 或 REQ-XXXX 编号，项目给稳定 ID 或 PRJ-XXXX 编号（都接受只给数字）。'
            + '不必先调 codrive.entity.resolve 换 ID。',
    ),
};

const larkChatGetSchema = z.object(larkChatGetInput).strict();

@Injectable()
export class LarkChatGetTool implements McpTool {
    readonly name = 'codrive.lark_chat.get';
    readonly description = '查这条需求 / 这个项目绑了哪个飞书协作群：群名、群链接、成员数、'
        + '是不是自动拉的群、Abee 在不在群里。'
        + '**没绑不是错误**——返回 bound=false，照实说"还没建群/还没绑群"即可，不要说查询失败。'
        + '要建群或改绑用 codrive.lark_chat.save；改之前先用本工具读一次现状，'
        + '否则会把"已经绑好的群"又建一个新的。';
    readonly inputSchema = larkChatGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = larkChatGetSchema.parse(args);
            const query = `?object_type=${encodeURIComponent(input.object_type)}`
                + `&object_id=${encodeURIComponent(input.object.trim())}`;
            const result = await this.agentApi.request('GET', `/api/agent/lark-chats${query}`);
            return toBackendReadToolResult(
                larkChatGetResult,
                result,
                this.name,
                // 返回的必须是请求指名的那个对象类型；对象 ID 后端已解析成 uuid，
                // 这里只校验类型别串（需求的群不能当成项目的群回给用户）。
                (value) => (value as Record<string, unknown>).object_type === input.object_type,
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
