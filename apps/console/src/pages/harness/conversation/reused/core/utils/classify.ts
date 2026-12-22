const TERMINAL_TOOLS = new Set(["present_files", "widget_show"])
const HIDDEN_TOOLS = new Set(["widget_read_me", "widget_update"])
const NON_FOLDABLE_TOOLS = new Set(["task_tool", "ask_user_input", "ask_clarification"])
// plan 工具聚合成独立计划卡渲染；render 模式从过程区隐藏其原始工具行，debug 模式保留。
const PLAN_TOOLS = new Set(["plan_create", "plan_update"])

export function isTerminalTool(name: string): boolean { return TERMINAL_TOOLS.has(name) }
export function isHiddenTool(name: string): boolean { return HIDDEN_TOOLS.has(name) }
export function isNonFoldableTool(name: string): boolean { return NON_FOLDABLE_TOOLS.has(name) }
export function isPlanTool(name: string): boolean { return PLAN_TOOLS.has(name) }
export function isProcessTool(name: string): boolean {
  return !isTerminalTool(name) && !isHiddenTool(name) && !isNonFoldableTool(name)
}

const STRUCTURED_RE = /(```|~~~|^#{1,6}\s|\|.*\|)/m

/** 短又纯：< limit 可见字、无代码块/表格/标题/多项列表 */
export function isShortPlain(text: string, limit = 200): boolean {
  const t = text.trim()
  if (t.length === 0 || t.length >= limit) return false
  if (STRUCTURED_RE.test(t)) return false
  const listItems = (t.match(/^\s*[-*]\s+/gm) ?? []).length
  if (listItems >= 2) return false
  return true
}

export function isNarration(opts: {
  isTerminalText: boolean
  betweenProcess: boolean
  outputKind?: string
  text: string
}): boolean {
  if (opts.isTerminalText) return false
  if (opts.outputKind === "narration") return true
  return opts.betweenProcess && isShortPlain(opts.text)
}
