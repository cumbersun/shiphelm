import { Injectable } from "@nestjs/common";
import { z, ZodError } from "zod";
import { AgentApiClient } from "../backend/agent-api-client.service";
import { AgentApiError } from "../backend/agent-api-error";
import type { McpTool, McpToolResult } from "./mcp-tool.interface";
import { fromAgentApiError, fromValidationError, toToolResult } from "./result";
import { bugSearchResult, toBackendReadToolResult } from "./read-result";

const bugSearchInput = {
  page: z.number().int().optional().describe('Page number, starting at 1. BUG-only credentials default to page 1.'),
  page_size: z.number().int().optional().describe('Rows per page, maximum 100; BUG-only credentials default to 50.'),
  requirement_id: z.string().optional().describe("Filter by requirement."),
  project_id: z.string().optional().describe("Filter by project."),
  statuses: z.array(z.string()).optional().describe(
    "Backend-validated bug statuses, for example new, handling, resolved, closed, reopened, suspended.",
  ),
  severities: z.array(z.string()).optional().describe(
    "Backend-validated severities, for example blocker, critical, major, minor, trivial; call codrive.enum.list for the current active set.",
  ),
  assignee_user_id: z.string().optional().describe("Filter by assignee."),
  // T28：这里原本写的是 "title/description"，但后端 SQL 只匹配 id / title / bug_no
  // （bugs_model.go 的 buildWhere），描述正文从不参与。模型采信这句错误说明后，
  // 会以为关键词能搜到描述尾部的"导入批次"标签，从而用它去重构批次——4-10 拿错成员的成因之一。
  keyword: z.string().optional().describe(
    "Case-insensitive substring filter over Bug id / title / bug number only — the description body is NOT searched. "
      + "To recall a batch by its 导入批次 id, use codrive.bug.batch_get; searching for it here always returns 0 results.",
  ),
  open_only: z.boolean().optional().describe(
    "When true, exclude closed bugs only (resolved bugs may still be returned). Leave it unset by default so the "
      + "returned count matches the requirement page's total Bug count — only pass true when the user explicitly "
      + "asks for open/unresolved Bugs only. The response's open_count field already tells you how many of the "
      + "returned Bugs are unresolved, so you don't need open_only just to report that number.",
  ),
  created_by: z.string().optional().describe(
    "Filter by creator. Pass the literal string \"me\" for the current user, or a user id for someone else.",
  ),
  created_at_start: z.string().optional().describe(
    "Inclusive lower bound on creation time. RFC3339 (e.g. 2026-08-25T00:00:00Z) or plain date (e.g. 2026-08-25).",
  ),
  created_at_end: z.string().optional().describe(
    "Inclusive upper bound on creation time. RFC3339, or plain date (treated as that day's 23:59:59 UTC).",
  ),
  order_by: z.enum(["created_at_desc", "created_at_asc", "updated_at_desc", "updated_at_asc"]).optional().describe(
    "Sort order; defaults to updated_at_desc when omitted. Use created_at_desc for \"my most recently created bug\".",
  ),
  // REQ-3774 G-2 R8：聚合统计。
  summary_only: z.boolean().optional().describe(
    "只要统计不要行：按状态、严重级别分组计数并给 open_count，其余过滤条件照常生效，items 返回空数组。"
      + "回答\"Bug 按严重级别分布\"\"各状态多少条\"这类问题用它——统计覆盖全部匹配数据，不受分页影响。",
  ),
};

const bugSearchSchema = z.object(bugSearchInput).strict();

@Injectable()
export class BugSearchTool implements McpTool {
  readonly name = "codrive.bug.search";
  readonly description =
    "查询当前凭证授权范围内的 Bug。调用上下文带有用户可访问的当前空间时，服务端自动按当前空间筛选，明细和总数都遵循该范围，无需传 space_id。没有有效空间上下文时，按凭证的可见范围查询。以本次返回的 applied_scope 为准：current_space 表示已限定返回的 space_id，credential_visible 表示凭证可见范围。需求、项目、负责人、创建人、创建时间范围、状态、严重级别、关键词和排序均为可选过滤条件。支持 page/page_size；BUG 专用凭证默认分页。total/open_count 是筛选范围总数，items 是当前页，has_more 表示可继续翻页。普通凭证未传分页参数时保留全量返回。" +
    "要按状态/严重级别分组统计，传 summary_only=true 一次拿到计数，不要拉全量行自己数。" +
    "问“我创建的/我最近创建的 Bug”传 created_by: \"me\" + order_by: \"created_at_desc\"。" +
    "注意 keyword 只匹配 id / 标题 / Bug 编号，不搜描述正文——想按批量导入的批次号找回整批，用 codrive.bug.batch_get，用本工具搜必然是 0 结果。";
  readonly inputSchema = bugSearchInput;

  constructor(private readonly agentApi: AgentApiClient) {}

  async handle(args: Record<string, unknown>): Promise<McpToolResult> {
    try {
      const input = bugSearchSchema.parse(args);
      const result = await this.agentApi.request(
        "POST",
        "/api/agent/bugs:search",
        input,
      );
      return toBackendReadToolResult(bugSearchResult, result, this.name);
    } catch (error) {
      if (error instanceof ZodError)
        return toToolResult(fromValidationError(error));
      if (error instanceof AgentApiError)
        return toToolResult(fromAgentApiError(error));
      throw error;
    }
  }
}
