/**
 * 工具调用相关类型定义。
 */

export interface ToolCall {
  id: string
  name: string
  args: Record<string, unknown>
}

export interface ToolResult {
  id: string
  content: string
  status: "success" | "error"
}
