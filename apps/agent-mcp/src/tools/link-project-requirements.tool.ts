import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { stableId, withConfirmToken } from './input-schema';

const requirementIds = z.array(stableId)
    .describe('1 to 50 unique requirement IDs; backend validates cardinality and uniqueness.');

const linkProjectRequirementsInput = {
    project_id: stableId.describe(
        '目标项目：稳定 ID 或 PRJ-XXXX 编号（如 PRJ-0853，也接受 PRJ-853 与只给数字），与 codrive.project.get 同一口径。',
    ),
    requirement_ids: requirementIds,
    requirement_versions: z.record(z.string(), z.string()).optional()
        .describe('Confirmed version for each requirement, keyed by requirement ID.'),
};
const linkProjectRequirementsSchema = z.object(linkProjectRequirementsInput).strict();

@Injectable()
export class LinkProjectRequirementsTool implements McpTool {
    readonly name = 'codrive.project.requirements.link';
    readonly description = '将 1 到 50 条已存在需求批量移动到同一个项目；需求仍为单项目归属，整批只生成一个确认 Action。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(linkProjectRequirementsInput);

    constructor(private readonly executor: AgentWriteExecutor) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = linkProjectRequirementsSchema.parse(args);
            return this.executor.execute({
                tool: this.name,
                target: { type: 'project', id: input.project_id },
                arguments: input,
                method: 'POST',
                path: `/api/agent/projects/${encodeURIComponent(input.project_id)}/requirements:link`,
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, linkProjectRequirementsSchema));
            throw error;
        }
    }
}
