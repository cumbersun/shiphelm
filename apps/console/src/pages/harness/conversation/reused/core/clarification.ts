/**
 * 澄清卡片协议常量与 Q:/A 正文拼接（与后端 ToolMessage 文案、用户 dismiss 句对齐）。
 */

export const USER_DISMISS_CARD_MESSAGE =
  "[User dismissed — do not proceed, wait for next instruction]"

export type ClarificationQuestionType =
  | "single_select"
  | "multi_select"
  | "rank_priorities"
  | "text_input"

export interface ClarificationQuestion {
  question: string
  type: ClarificationQuestionType
  options?: string[]
  placeholder?: string
}

/** 从 messages 中 ask_user_input tool_call 解析出的澄清卡片数据 */
export interface ClarificationCardPayload {
  type: "clarification_card"
  card_id: string
  tool_call_id: string
  questions: ClarificationQuestion[]
  clarification_type?: string
  context?: string
}

export interface ClarificationAnswer {
  question: string
  selected?: string[]
  text?: string
}

const VALID_QUESTION_TYPES: Set<ClarificationQuestionType> = new Set([
  "single_select",
  "multi_select",
  "rank_priorities",
  "text_input",
])

/**
 * 把 LLM 偶尔返回的对象型 option（如 {label, value, description}）压成字符串。
 * 仅按已知文本字段优先取值，避免 React #31（对象当 child 渲染）。
 */
function normalizeOption(opt: unknown): string | null {
  if (typeof opt === "string") return opt.trim() || null
  if (typeof opt === "number" || typeof opt === "boolean") return String(opt)
  if (opt && typeof opt === "object") {
    const o = opt as Record<string, unknown>
    for (const key of ["label", "value", "title", "name", "text"]) {
      const v = o[key]
      if (typeof v === "string" && v.trim()) return v
      if (typeof v === "number" || typeof v === "boolean") return String(v)
    }
  }
  return null
}

/**
 * 把任意来源（tool_call args / interrupt_data）的 questions 归一化为合法 ClarificationQuestion[]。
 * 单条 question 兜底为 single_select；options 元素被 normalizeOption 压回字符串。
 */
export function normalizeClarificationQuestions(raw: unknown): ClarificationQuestion[] {
  const list = Array.isArray(raw) ? raw : []
  const result: ClarificationQuestion[] = []
  for (const item of list) {
    if (!item || typeof item !== "object") continue
    const q = item as Record<string, unknown>
    const question = typeof q.question === "string" ? q.question.trim() : ""
    if (!question) continue
    const rawType = q.type as ClarificationQuestionType | undefined
    const qType: ClarificationQuestionType =
      rawType && VALID_QUESTION_TYPES.has(rawType) ? rawType : "single_select"
    if (qType === "text_input") {
      const placeholder = typeof q.placeholder === "string" ? q.placeholder : undefined
      result.push({ question, type: qType, placeholder })
      continue
    }
    const rawOpts = Array.isArray(q.options) ? q.options : []
    const options: string[] = []
    for (const opt of rawOpts) {
      const normalized = normalizeOption(opt)
      if (normalized && !options.includes(normalized)) options.push(normalized)
    }
    if (options.length < 2) continue
    result.push({ question, type: qType, options })
  }
  return result
}

/** 将表单答案格式化为 Q:/A: 多段正文 */
export function formatClarificationAnswersToQA(
  questions: ClarificationQuestion[],
  answers: ClarificationAnswer[],
): string {
  const lines: string[] = []
  questions.forEach((q, i) => {
    const a = answers[i]
    let aLine = ""
    if (q.type === "text_input") {
      aLine = (a?.text ?? "").trim() || "[No preference]"
    } else if (q.type === "rank_priorities") {
      const order = a?.selected?.length ? a.selected : q.options ?? []
      if (!order.length) {
        aLine = "[No preference]"
      } else {
        aLine = `Ranked: ${order.map((opt, idx) => `${idx + 1}. ${opt}`).join(", ")}`
      }
    } else if (q.type === "multi_select") {
      const sel = a?.selected ?? []
      aLine = sel.length ? sel.join(", ") : "[No preference]"
    } else {
      const sel = a?.selected?.[0]
      aLine = sel?.trim() ? sel : "[No preference]"
    }
    lines.push(`Q: ${q.question}`)
    lines.push(`A: ${aLine}`)
    lines.push("")
  })
  return lines.join("\n").trimEnd()
}
