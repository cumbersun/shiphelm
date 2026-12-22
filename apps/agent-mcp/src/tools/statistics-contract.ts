import { AgentApiError } from '../backend/agent-api-error';
import { fromAgentApiError, type McpEnvelope } from './result';

// Shared with requirement statistics: independent questions must establish their own date basis.
export const STATISTICS_TIME_HINT = '【调用前确定时间口径】“近两周/本月”只给日期范围，没有指定按创建、更新、完成还是进入阶段统计。独立新问题缺少时间字段时，先询问用户，本轮不发统计查询；不能从本会话任何更早问题借用口径，再附“如果想换口径请告知”。只有用户明确延续同一统计（如“按刚才的创建时间继续”），或回答当前澄清问题时，才沿用该任务已确认的字段。';
export const STATISTICS_FRESHNESS_HINT = '明确要求实时/重新查询，或当前澄清后首次执行时，必须重新调用工具，以本次返回的as_of为准，不复用旧会话数字。只整理工具返回的小表；相互独立且口径明确的汇总可并行，但不能拆分失败查询、跨口径相加或把重叠分组相加当去重总量。';
export const STATISTICS_FAILURE_HINT = '统计超时即停止本轮自动重试，不拆空间、减维度或拉明细绕过；已有部分结果不能冒充全范围总数。';

export function statisticsFailure(error: AgentApiError, summary: boolean): McpEnvelope {
    const failure = fromAgentApiError(error);
    if (summary && error.code === 'MCP_TIMEOUT' && failure.error) {
        failure.error.message += '。统计未完成；不要自动重试、拆空间、降低维度或拉取明细绕过超时。向用户说明本次没有完整统计结果，停止本轮查询。';
        failure.error.details = {
            ...(error.details && typeof error.details === 'object' && !Array.isArray(error.details) ? error.details : { cause: error.details }),
            retryable: false,
        };
    }
    return failure;
}
