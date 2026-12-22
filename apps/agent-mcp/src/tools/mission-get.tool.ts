import { missionResult } from './mission-schema';
import { entityRefMatches } from './entity-ref';
import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { missionGetResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const input = { id: z.string().trim().optional().describe('任务UUID或MIS-编号；与mission_id二选一。'), include_sections: z.array(z.enum(['documents'])).optional(), mission_id: z.string().trim().describe('任务管理 Mission 的稳定 UUID。不是工作项执行记录的 TASK 编号；从页面链接或 Mission 查询结果取得。').optional() };
const schema = z.object(input).strict().refine(x => Boolean(x.id) !== Boolean(x.mission_id), 'id或mission_id必须且只能提供一个');

@Injectable()
export class MissionGetTool implements McpTool {
    readonly name = 'codrive.mission.get';
    readonly description = '读取任务管理中的普通或验收 Mission。返回当前验收结果、结果版本及当前调用者的操作能力。点选结果会同时完成任务；写操作前重读，不用执行任务结果代替验收结果。没有候选、未建角色或抽选诊断。';
    readonly inputSchema = input;
    constructor(private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const value = schema.parse(args);
            const ref = value.id ?? value.mission_id!;
            const suffix = value.include_sections?.length ? `?include_sections=${value.include_sections.join(',')}` : '';
            const response = await this.api.request('GET', `/api/agent/missions/${encodeURIComponent(ref)}${suffix}`);
            return toBackendReadToolResult(z.union([missionResult, missionGetResult]), response, this.name, data => entityRefMatches(ref, data.id, data.missionNo));
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
