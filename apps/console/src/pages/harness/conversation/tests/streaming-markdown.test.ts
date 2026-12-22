import { describe, expect, it } from "vitest"

import { splitStreamingMarkdown } from "../reused/core/utils/streaming-markdown"

describe("splitStreamingMarkdown", () => {
  it("单段未结束正文是 plain 尾巴（不跑完整 Markdown）", () => {
    expect(splitStreamingMarkdown("金叉买入")).toEqual([{ mode: "plain", text: "金叉买入" }])
  })

  it("空行分开的完成段是 markdown，最后未结束段是 plain", () => {
    expect(splitStreamingMarkdown("第一段\n\n第二段还在")).toEqual([
      { mode: "markdown", text: "第一段" },
      { mode: "plain", text: "第二段还在" },
    ])
  })

  it("已闭合的围栏是 markdown 块，随后正文另块", () => {
    const source = "前言\n\n```json\n{\"a\":1}\n```\n\n后记"
    expect(splitStreamingMarkdown(source)).toEqual([
      { mode: "markdown", text: "前言" },
      { mode: "markdown", text: "```json\n{\"a\":1}\n```" },
      { mode: "plain", text: "后记" },
    ])
  })

  it("未闭合围栏整段是 plain，前面的完成正文仍是 markdown", () => {
    const source = "说明\n\n```json\n{\"nodes\":["
    expect(splitStreamingMarkdown(source)).toEqual([
      { mode: "markdown", text: "说明" },
      { mode: "plain", text: "```json\n{\"nodes\":[" },
    ])
  })

  it("从围栏开始且未闭合时只有一块 plain", () => {
    expect(splitStreamingMarkdown("```ts\nconst x =")).toEqual([
      { mode: "plain", text: "```ts\nconst x =" },
    ])
  })

  it("波浪线围栏未闭合也是 plain", () => {
    expect(splitStreamingMarkdown("~~~python\nprint(")).toEqual([
      { mode: "plain", text: "~~~python\nprint(" },
    ])
  })

  it("无空行的列表在流式中整段是 plain 尾巴", () => {
    expect(splitStreamingMarkdown("- a\n- b\n- c")).toEqual([
      { mode: "plain", text: "- a\n- b\n- c" },
    ])
  })
})
