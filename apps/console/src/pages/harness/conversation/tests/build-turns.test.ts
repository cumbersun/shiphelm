import { describe, it, expect } from "vitest"
import { MessageTupleManager, toMessageDict } from "@langchain/langgraph-sdk/ui"
import { buildLeadingAiMessages, buildTurns } from "@/pages/harness/conversation/reused/core/utils/build-turns"
import type { Message } from "@/pages/harness/conversation/reused/core/types/thread"

function ai(partial: Record<string, unknown>): Message {
  return { type: "ai", id: partial.id as string, content: "", ...partial } as unknown as Message
}
function human(id: string, text: string): Message {
  return { type: "human", id, content: [{ type: "text", text }] } as unknown as Message
}
function tool(id: string, callId: string, content: string): Message {
  return { type: "tool", id, tool_call_id: callId, content, name: "x" } as unknown as Message
}

describe("buildLeadingAiMessages", () => {
  it("提问和流式回答追加后报告不重复、不被修改，清空历史后不残留", () => {
    const report = ai({ id: "report", content: "# BTC 报告" })
    const original = structuredClone(report)
    const expected = [{ id: "report", text: "# BTC 报告" }]
    expect(buildLeadingAiMessages([report])).toEqual(expected)
    const question = human("h1", "继续分析")
    expect(buildLeadingAiMessages([report, question])).toEqual(expected)
    for (const content of ["", "支撑", "支撑位分析完成"]) {
      const messages = [report, question, ai({ id: "reply", content })]
      expect(buildLeadingAiMessages(messages)).toEqual(expected)
      expect(buildTurns(messages)).toEqual(buildTurns(messages.slice(1)))
    }
    expect(report).toEqual(original)
    expect(buildLeadingAiMessages([])).toEqual([])
  })

  it("保留报告，后续用户与回答仍属于正常轮次", () => {
    const report = ai({ id: "report", content: "# BTC 报告" })
    const messages = [report, human("h1", "分析支撑位"), ai({ id: "a1", content: "回答" })]
    expect(buildLeadingAiMessages(messages)).toEqual([{ id: "report", text: "# BTC 报告" }])
    expect(buildTurns(messages)).toEqual(buildTurns(messages.slice(1)))
  })

  it("尚无用户消息时按顺序保留多条报告，支持内容块及无 id", () => {
    expect(buildLeadingAiMessages([
      ai({ id: "r1", content: "报告一" }),
      ai({ content: [{ type: "text", text: "报告二" }] }),
    ])).toEqual([{ id: "r1", text: "报告一" }, { id: undefined, text: "报告二" }])
  })

  it("不展示系统、工具、空正文或隐藏思考", () => {
    expect(buildLeadingAiMessages([
      { type: "system", content: "系统内容" },
      tool("t", "c", "工具内容"),
      ai({ content: "  " }),
      ai({ content: "<think>隐藏内容</think>正文" }),
      ai({ content: [{ type: "thinking", thinking: "隐藏思考" }] }),
    ])).toEqual([{ id: undefined, text: "正文" }])
  })

  it("普通对话与空历史不增加报告；第一条 human 后的 AI 不重复展示", () => {
    expect(buildLeadingAiMessages([])).toEqual([])
    expect(buildLeadingAiMessages([human("h", "你好"), ai({ content: "回答" })])).toEqual([])
  })
})

describe("buildTurns", () => {
  // 失败边界：流式摘要漏显示/重复、片段空格丢失、摘要混入答案、刷新回显不一致、工具轮漏摘要。
  it("真实 SDK 合并 Responses 流式摘要，历史回显得到相同的思考和正文", () => {
    const manager = new MessageTupleManager()
    const push = (content: unknown[]) => {
      manager.add(ai({ id: "a", content }), undefined)
      const message = toMessageDict(manager.get("a")!.chunk!)
      return buildTurns([human("h", "计算合法排法"), message])[0]!
    }
    const summary = (text: string, index = 0) => ({
      type: "reasoning", index: 0,
      summary: [{ type: "summary_text", index, text }],
    })

    const empty = push([{ type: "reasoning", id: "rs_1", index: 0, summary: [] }])
    expect(empty.steps).toEqual([])
    expect(empty.terminal).toEqual([])
    expect(push([summary("Check ")]).steps).toEqual([{ kind: "thinking", text: "Check", loopIndex: 0 }])
    expect(push([summary("constraints.")]).steps).toEqual([
      { kind: "thinking", text: "Check constraints.", loopIndex: 0 },
    ])
    push([summary("Count ", 1)])
    const thinking = push([summary("cases.", 1)])
    expect(thinking.steps).toEqual([
      { kind: "thinking", text: "Check constraints.\n\nCount cases.", loopIndex: 0 },
    ])
    expect(thinking.terminal).toEqual([])
    const completed = push([{ type: "text", index: 1, text: "120" }])
    expect(completed.steps).toEqual(thinking.steps)
    expect(completed.terminal).toEqual([{ kind: "text", text: "120", loopIndex: 0 }])

    const historical = JSON.parse(JSON.stringify([
      human("h", "计算合法排法"),
      ai({ id: "a", content: [
        { type: "reasoning", id: "rs_1", summary: [
          { type: "summary_text", text: "Check constraints." },
          { type: "summary_text", text: "Count cases." },
        ] },
        { type: "text", text: "120" },
      ] }),
    ])) as Message[]
    const restored = buildTurns(historical)[0]!
    expect(restored.steps).toEqual(completed.steps)
    expect(restored.terminal).toEqual(completed.terminal)
  })

  it("Responses 工具调用轮的摘要保留在对应思考步骤中", () => {
    const turns = buildTurns([
      human("h", "验证结果"),
      ai({ id: "a1", content: [
        { type: "reasoning", summary: [{ type: "summary_text", text: "先用工具验证。" }] },
      ], tool_calls: [{ id: "c1", name: "bash", args: {} }] }),
      tool("t1", "c1", "120"),
      ai({ id: "a2", content: [
        { type: "reasoning", summary: [{ type: "summary_text", text: "核对结果。" }] },
        { type: "text", text: "结果为 120。" },
      ] }),
    ])
    expect(turns[0]!.steps.map((s) => s.kind)).toEqual(["thinking", "tool", "thinking"])
    expect(turns[0]!.steps.filter((s) => s.kind === "thinking")).toEqual([
      { kind: "thinking", text: "先用工具验证。", loopIndex: 0 },
      { kind: "thinking", text: "核对结果。", loopIndex: 1 },
    ])
    expect(turns[0]!.terminal).toEqual([{ kind: "text", text: "结果为 120。", loopIndex: 1 }])
  })

  it("过程工具 + 短旁白 + 终态 widget + 终态正文", () => {
    const msgs: Message[] = [
      human("h1", "推荐杠杆网格"),
      ai({ id: "a1", tool_calls: [{ id: "c1", name: "capability_load", args: {} }] }),
      tool("t1", "c1", "{}"),
      ai({ id: "a2", content: [{ type: "text", text: "我再试一次。" }], tool_calls: [{ id: "c2", name: "capability_action", args: {} }] }),
      tool("t2", "c2", "{}"),
      ai({ id: "a3", tool_calls: [{ id: "c3", name: "widget_show", args: { widget_code: "‹code›" } }] }),
      tool("t3", "c3", "{}"),
      ai({ id: "a4", content: [{ type: "text", text: "已为你准备好入口。" }] }),
    ]
    const turns = buildTurns(msgs)
    expect(turns).toHaveLength(1)
    const t = turns[0]!
    expect(t.steps.filter((s) => s.kind === "tool")).toHaveLength(2)
    expect(t.steps.find((s) => s.kind === "narration")).toMatchObject({ collapsible: true })
    expect(t.terminal.some((b) => b.kind === "widget")).toBe(true)
    expect(t.terminal.some((b) => b.kind === "text" && b.text.includes("已为你准备好入口"))).toBe(true)
  })

  it("纯文本无工具 → 仅终态正文", () => {
    const turns = buildTurns([human("h", "你好"), ai({ id: "a", content: [{ type: "text", text: "在的" }] })])
    expect(turns[0]!.steps).toHaveLength(0)
    expect(turns[0]!.terminal).toEqual([{ kind: "text", text: "在的", loopIndex: 0 }])
  })

  it("隐藏 widget 工具不进 steps", () => {
    const turns = buildTurns([
      human("h", "x"),
      ai({ id: "a", tool_calls: [{ id: "c", name: "widget_read_me", args: {} }] }),
      ai({ id: "a2", content: [{ type: "text", text: "ok" }] }),
    ])
    expect(turns[0]!.steps.filter((s) => s.kind === "tool")).toHaveLength(0)
  })

  it("present_files → terminal artifact", () => {
    const turns = buildTurns([
      human("h", "x"),
      ai({ id: "a", tool_calls: [{ id: "c", name: "present_files", args: { paths: ["a.md"] } }] }),
      tool("t", "c", "{}"),
    ])
    expect(turns[0]!.terminal.some((b) => b.kind === "artifact")).toBe(true)
  })

  it("长旁白（≥200）不可折叠但仍是 narration", () => {
    const long = "一".repeat(220)
    const turns = buildTurns([
      human("h", "x"),
      ai({ id: "a", content: [{ type: "text", text: long }], tool_calls: [{ id: "c", name: "bash", args: {} }] }),
      tool("t", "c", "{}"),
      ai({ id: "a2", content: [{ type: "text", text: "结论" }] }),
    ])
    const n = turns[0]!.steps.find((s) => s.kind === "narration")
    expect(n).toMatchObject({ collapsible: false })
  })

  it("无 id 的多条 AI 正文：仅最后一条进 terminal，前一条进 narration", () => {
    const turns = buildTurns([
      human("h", "x"),
      // 前一条：无 id + 带 tool_calls + 短文本 → 应为 narration step
      ai({ id: undefined, content: [{ type: "text", text: "先查一下。" }], tool_calls: [{ id: "c1", name: "bash", args: {} }] }),
      tool("t1", "c1", "{}"),
      // 后一条：无 id + 纯文本 → 应为 terminal text
      ai({ id: undefined, content: [{ type: "text", text: "这是最终结论。" }] }),
    ])
    const t = turns[0]!
    expect(t.terminal).toEqual([{ kind: "text", text: "这是最终结论。", loopIndex: 1 }])
    const narrations = t.steps.filter((s) => s.kind === "narration")
    expect(narrations).toHaveLength(1)
    expect(narrations[0]).toMatchObject({ kind: "narration", text: "先查一下。" })
  })

  it("多轮 loop 用量累加为 total，并计算整轮 cacheRate", () => {
    const u = (i: number, o: number, cr: number, cc: number) => ({
      input_tokens: i,
      output_tokens: o,
      total_tokens: i + o,
      input_token_details: { cache_read: cr, cache_creation: cc },
    })
    const turns = buildTurns([
      human("h", "x"),
      ai({ id: "a1", tool_calls: [{ id: "c1", name: "bash", args: {} }], usage_metadata: u(9821, 105, 9216, 0), response_metadata: { model_name: "claude" } }),
      tool("t1", "c1", "{}"),
      ai({ id: "a2", content: [{ type: "text", text: "结论" }], usage_metadata: u(12300, 240, 11000, 300) }),
    ])
    const tk = turns[0]!.meta.tokens!
    expect(tk.loops).toHaveLength(2)
    expect(tk.total.input).toBe(9821 + 12300)
    expect(tk.total.output).toBe(105 + 240)
    expect(tk.total.cacheRead).toBe(9216 + 11000)
    expect(tk.total.cacheCreation).toBe(300)
    expect(tk.total.newInput).toBe((9821 - 9216) + (12300 - 11000 - 300))
    expect(tk.cacheRate).toBeCloseTo((9216 + 11000) / (9821 + 12300))
  })

  it("每个 step 标注其来源 AIMessage 的 loopIndex", () => {
    const u = (i: number, o: number) => ({ input_tokens: i, output_tokens: o, total_tokens: i + o })
    const turns = buildTurns([
      human("h", "x"),
      ai({ id: "a1", tool_calls: [{ id: "c1", name: "bash", args: {} }], usage_metadata: u(100, 10) }),
      tool("t1", "c1", "{}"),
      ai({ id: "a2", tool_calls: [{ id: "c2", name: "web_fetch", args: {} }], usage_metadata: u(200, 20) }),
      tool("t2", "c2", "{}"),
      ai({ id: "a3", content: [{ type: "text", text: "done" }], usage_metadata: u(300, 30) }),
    ])
    const toolSteps = turns[0]!.steps.filter((s) => s.kind === "tool")
    expect(toolSteps.map((s) => s.loopIndex)).toEqual([0, 1])
    expect(turns[0]!.meta.tokens!.loops.map((l) => l.loopIndex)).toEqual([0, 1, 2])
  })

  it("subagent 用量从 task_tool 的 tool message additional_kwargs 读取并计入 total", () => {
    const u = (i: number, o: number, cr: number) => ({
      input_tokens: i,
      output_tokens: o,
      total_tokens: i + o,
      input_token_details: { cache_read: cr, cache_creation: 0 },
    })
    const toolMsg = {
      type: "tool",
      id: "t1",
      tool_call_id: "c1",
      content: "{}",
      name: "task_tool",
      additional_kwargs: {
        limen_subagent_usage: { input_tokens: 88000, output_tokens: 2100, total_tokens: 90100, input_token_details: { cache_read: 80000, cache_creation: 1000 } },
      },
    } as unknown as Message
    const turns = buildTurns([
      human("h", "x"),
      ai({ id: "a1", tool_calls: [{ id: "c1", name: "task_tool", args: { description: "deep-research" } }], usage_metadata: u(5000, 100, 4000) }),
      toolMsg,
      ai({ id: "a2", content: [{ type: "text", text: "done" }], usage_metadata: u(6000, 200, 5000) }),
    ])
    const t = turns[0]!
    const toolStep = t.steps.find((s) => s.kind === "tool")!
    expect(toolStep.subagentUsage).toMatchObject({ kind: "subagent", input: 88000, output: 2100, cacheRead: 80000, cacheCreation: 1000 })
    expect(t.meta.tokens!.total.input).toBe(5000 + 6000 + 88000)
    expect(t.meta.tokens!.total.cacheRead).toBe(4000 + 5000 + 80000)
  })

  it("无任何 usage_metadata 时 tokens 为 undefined", () => {
    const turns = buildTurns([human("h", "x"), ai({ id: "a", content: [{ type: "text", text: "hi" }] })])
    expect(turns[0]!.meta.tokens).toBeUndefined()
  })

  it("interruptData 从 tool message 的 additional_kwargs 填充到 tool step", () => {
    const toolMsg = {
      type: "tool",
      id: "t1",
      tool_call_id: "c1",
      content: "{}",
      name: "ask_user_input",
      additional_kwargs: { interrupt_data: { type: "tool_approval", user_response: "yes" } },
    } as unknown as Message
    const turns = buildTurns([
      human("h", "x"),
      ai({ id: "a1", tool_calls: [{ id: "c1", name: "ask_user_input", args: {} }] }),
      toolMsg,
      ai({ id: "a2", content: [{ type: "text", text: "好的。" }] }),
    ])
    const toolSteps = turns[0]!.steps.filter((s) => s.kind === "tool")
    expect(toolSteps).toHaveLength(1)
    expect(toolSteps[0]).toMatchObject({
      kind: "tool",
      toolCall: { name: "ask_user_input" },
      interruptData: { type: "tool_approval", user_response: "yes" },
    })
  })

  it("task_tool step 带 subagentRef（来自 ToolMessage limen_subagent_ref）", () => {
    const messages = [
      { id: "h", type: "human", content: "调研" },
      { id: "a", type: "ai", content: "", tool_calls: [{ id: "tc_1", name: "task_tool", args: {} }] },
      { id: "t", type: "tool", tool_call_id: "tc_1", content: "ok",
        additional_kwargs: { limen_subagent_ref: { task_id: "ra_1", child_thread_id: "ct", agent_name: "research-analyst", depth: 1, status: "completed" } } },
    ] as unknown as Parameters<typeof buildTurns>[0]
    const turn = buildTurns(messages)[0]!
    const step = turn.steps.find((s) => s.kind === "tool" && s.toolCall.name === "task_tool")
    expect(step && "subagentRef" in step && step.subagentRef?.task_id).toBe("ra_1")
  })
})
