import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { caseFieldRuleListResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const caseFieldRuleListInput = {
    business_id: z.string().trim().nonempty().describe(
        '业务线稳定 ID。必须在会话 case_capabilities.available_business_ids 放量名单内，'
            + '否则返回 CASE_BUSINESS_NOT_ENABLED。',
    ),
};

const caseFieldRuleListSchema = z.object(caseFieldRuleListInput).strict();

@Injectable()
export class CaseFieldRuleListTool implements McpTool {
    readonly name = 'codrive.case_field_rule.list';
    readonly description = '查询一条业务线的用例字段与标签规则（写用例前的能力发现）：'
        + 'fields 是字段定义（field_key/类型/是否必填/可选值/填写指引），tags 是现有标签清单，'
        + 'unknown_tag_policy 说明未知标签会被怎样处理，template 汇总逐字段填写指引，'
        + 'max_cases_per_set 是单集合用例数上限。'
        + '组织 codrive.case_set.save 的结构化 cases 前读这里，按规则组织 custom_fields 与 tags，能避免整批被字段校验拒绝。';
    readonly inputSchema = caseFieldRuleListInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = caseFieldRuleListSchema.parse(args);
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/case-field-rules?business_id=${encodeURIComponent(input.business_id)}`,
            );
            return toBackendReadToolResult(
                caseFieldRuleListResult,
                result,
                this.name,
                // 返回的必须就是请求指名的那条业务线的规则。
                (value) => (value as { business_id: string }).business_id === input.business_id,
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, caseFieldRuleListSchema, args));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
