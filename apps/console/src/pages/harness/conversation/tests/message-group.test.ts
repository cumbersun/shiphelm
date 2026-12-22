/**
 * 失败边界：摘要漏识别、多个摘要顺序/空格丢失、空值或加密内容误展示、
 * SDK 不同输出格式重复展示、非 AI 消息误判、原有 thinking 格式回归。
 * 流式合并与历史回显在 build-turns.test.ts 使用真实 SDK 验证。
 */
import { describe, expect, it } from "vitest"
import type { Message } from "@/pages/harness/conversation/reused/core/types/thread"
import { extractReasoningContent, extractTextFromMessage, hasReasoning } from "../reused/core/utils/message-group"

function ai(content: unknown, additional_kwargs?: Record<string, unknown>): Message {
  return { type: "ai", id: "a", content, additional_kwargs } as Message
}

describe("Responses reasoning content", () => {
  it("按顺序显示多个摘要，保留正文和原始消息", () => {
    const message = ai([
      {
        type: "reasoning", id: "rs_1", encrypted_content: "opaque-state",
        summary: [
          { type: "summary_text", text: "Check the constraints." },
          { type: "summary_text", text: "Count the cases." },
        ],
      },
      { type: "reasoning", id: "rs_2", summary: [{ type: "summary_text", text: "Verify the result." }] },
      { type: "text", text: "120" },
    ])
    const before = structuredClone(message)

    expect(hasReasoning(message)).toBe(true)
    expect(extractReasoningContent(message)).toBe("Check the constraints.\n\nCount the cases.\n\nVerify the result.")
    expect(extractTextFromMessage(message)).toBe("120")
    expect(message).toEqual(before)
  })

  it("识别 LangChain v1 标准 reasoning 块", () => {
    const message = ai([{ type: "reasoning", reasoning: "Check constraints." }])
    expect(hasReasoning(message)).toBe(true)
    expect(extractReasoningContent(message)).toBe("Check constraints.")
  })

  it("兼容旧 SDK 将 Responses 摘要保存在 additional_kwargs.reasoning 的历史消息", () => {
    const reasoning = { type: "reasoning", summary: [{ type: "summary_text", text: "历史摘要" }] }
    const message = ai("答案", { reasoning })
    expect(hasReasoning(message)).toBe(true)
    expect(extractReasoningContent(message)).toBe("历史摘要")
    expect(extractTextFromMessage(message)).toBe("答案")
    expect(extractReasoningContent(ai([reasoning], { reasoning }))).toBe("历史摘要")
  })

  // 失败边界：空旧字段提前返回，截断新的 Responses 摘要回退。
  it.each(["", " \n "])("空 reasoning_content 不遮挡有效摘要：%j", (reasoning_content) => {
    const message = ai("答案", {
      reasoning_content,
      reasoning: { summary: [{ type: "summary_text", text: "有效摘要" }] },
    })
    expect(hasReasoning(message)).toBe(true)
    expect(extractReasoningContent(message)).toBe("有效摘要")
    expect(extractTextFromMessage(message)).toBe("答案")
  })

  it.each([undefined, null, "wrong", [], [null, 1, {}, { type: "summary_text", text: 42 }], [
    { type: "summary_text", text: "  " },
    { type: "other", text: "非摘要" },
  ]].map((summary) => ({ summary })))("空或异常摘要不展示内部状态：$summary", ({ summary }) => {
    const message = ai([{ type: "reasoning", summary, encrypted_content: "opaque-state", id: "rs_1" }])
    expect(hasReasoning(message)).toBe(true)
    expect(extractReasoningContent(message)).toBeNull()
    expect(extractTextFromMessage(message)).toBe("")
  })

  it("非 AI 消息不被识别为思考", () => {
    const message = { ...ai([{ type: "reasoning", reasoning: "用户内容" }]), type: "human" } as Message
    expect(hasReasoning(message)).toBe(false)
    expect(extractReasoningContent(message)).toBeNull()
  })
})

describe("已有思考格式", () => {
  it.each([
    ai([{ type: "thinking", thinking: "Check " }, { type: "thinking", thinking: "constraints." }]),
    ai([{ type: "thinking", text: "Check constraints." }]),
    ai([{ type: "reasoning_content", reasoning_content: { text: "Check " } },
      { type: "reasoning_content", reasoningContent: { text: "constraints." } }]),
    ai("答案", { reasoning_content: "Check constraints." }),
    ai("答案", { reasoning_content: { text: "Check constraints." } }),
    ai("<think>Check constraints.</think>答案"),
    ai("<redacted_thinking>Check constraints.</redacted_thinking>答案"),
  ])("保持原有提取结果 %#", (message) => {
    expect(hasReasoning(message)).toBe(true)
    expect(extractReasoningContent(message)).toBe("Check constraints.")
  })
})
