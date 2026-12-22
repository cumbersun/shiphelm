import { ChevronRight } from "@/pages/harness/conversation/icons"
import { memo, useState } from "react"
import { CodeBlock, prettyResult } from "./code-block"
import type { LoopUsage, ToolStep, TurnStep } from "@/pages/harness/conversation/reused/core/types/turn"
import { sameStep } from "@/pages/harness/conversation/reused/core/utils/step-equal"
import { cacheRatePct, formatTokens } from "@/pages/harness/conversation/reused/core/utils/usage"
import { cn } from "@/pages/harness/conversation/reused/lib/utils"

/** 工具步显示名：优先 args.description（非空字符串），否则用 toolCall.name。 */
function toolDisplayName(step: ToolStep): string {
  const desc = step.toolCall.args?.description
  if (typeof desc === "string" && desc.trim()) return desc.trim()
  return step.toolCall.name
}

/** 耗时格式化为 "Ns"；无 durationMs 返回 undefined。 */
export function formatDuration(ms?: number): string | undefined {
  if (ms == null) return undefined
  return `${(ms / 1000).toFixed(1)}s`
}

/** 工具步一行：显示名 + mono 工具名 + 右侧耗时 pill。 */
export const ToolStepLine = memo(function ToolStepLine({ step }: { step: ToolStep }) {
  const dur = formatDuration(step.durationMs)
  return (
    <div className="flex items-baseline gap-2.5">
      <span className="text-foreground/80 font-medium">{toolDisplayName(step)}</span>
      <span className="text-muted-foreground/60 font-mono text-caption">
        {toolDisplayName(step)!==step.toolCall.name ? step.toolCall.name : null}
      </span>
      {dur && (
        <span className="text-muted-foreground/70 bg-muted ml-auto rounded-md px-1.5 py-px font-mono text-caption whitespace-nowrap">
          {dur}
        </span>
      )}
    </div>
  )
}, (a, b) => sameStep(a.step, b.step))

/** debug 模式下可点击展开的工具步（行 + 详情面板）。 */
export const DebugToolStep = memo(function DebugToolStep({
  step,
  curl,
}: {
  step: ToolStep
  curl?: string
}) {
  const [open, setOpen] = useState(false)
  const resultContent = step.result?.content
  const showCurl = typeof curl === "string" && curl.length > 0

  return (
    <div className="relative py-1.5 text-caption">
      <Dot />
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        className="group flex w-full items-baseline gap-2.5 text-left"
      >
        <span className="text-foreground/80 group-hover:text-foreground font-medium transition-colors">
          {toolDisplayName(step)}
        </span>
        <span className="text-muted-foreground/60 font-mono text-caption">
          {toolDisplayName(step)!==step.toolCall.name ? step.toolCall.name : null}
        </span>
        <ChevronRight
          className={cn(
            "text-muted-foreground/60 h-3 w-3 self-center transition-transform",
            open && "rotate-90",
          )}
        />
        {formatDuration(step.durationMs) && (
          <span className="text-muted-foreground/70 bg-muted ml-auto rounded-md px-1.5 py-px font-mono text-caption whitespace-nowrap">
            {formatDuration(step.durationMs)}
          </span>
        )}
      </button>
      {open && (
        <div className="mt-2.5 flex flex-col gap-2.5">
          <CodeBlock label="params" text={JSON.stringify(step.toolCall.args, null, 2)} />
          {resultContent != null && (
            <CodeBlock label="result · object" text={prettyResult(resultContent)} />
          )}
          {showCurl && <CodeBlock label="curl" text={curl} accent />}
        </div>
      )}
    </div>
  )
}, (a, b) => a.curl === b.curl && sameStep(a.step, b.step))

/** loop / subagent 用量行：极淡 mono 微行，挂在对应步骤下方（仅 debug）。 */
export function UsageLine({ label, usage }: { label: string; usage: LoopUsage }) {
  const rate = cacheRatePct(usage.cacheRead, usage.input)
  return (
    <div className="text-muted-foreground/55 flex items-center gap-1.5 py-0.5 pl-1 font-mono text-caption whitespace-nowrap">
      <span className="text-muted-foreground/35">⎿</span>
      <span className="text-muted-foreground/75">{label}</span>
      <span>· in {formatTokens(usage.input)} out {formatTokens(usage.output)}</span>
      <span>· cacheR {formatTokens(usage.cacheRead)}/W {formatTokens(usage.cacheCreation)}</span>
      <span>· {rate}%</span>
    </div>
  )
}

/**
 * 子 agent 业务语义事件薄行（DR 轻量特化）：小圆点 + 一行文案。
 * search.* → 检索 · query · 命中 N；source.* → 来源 · title|url；
 * plan.updated → 计划更新 · N 项；其余 eventType 原样一行。
 */
export function SubagentBizRow({ step }: { step: Extract<TurnStep, { kind: "biz" }> }) {
  const d = step.data
  let label = step.eventType
  if (step.eventType.startsWith("search.")) {
    label = `检索 · ${String(d.query ?? "")}${d.result_count != null ? ` · 命中 ${String(d.result_count)}` : ""}`
  } else if (step.eventType.startsWith("source.")) {
    label = `来源 · ${String(d.title ?? d.url ?? "")}`
  } else if (step.eventType === "plan.updated") {
    label = `计划更新 · ${Array.isArray(d.items) ? d.items.length : 0} 项`
  }
  return (
    <div className="text-muted-foreground flex items-center gap-2 py-0.5 text-caption">
      <span className="bg-muted-foreground size-1 rounded-full" />
      {label}
    </div>
  )
}

/** 时间线圆点（绝对定位到竖轨上）。 */
export function Dot({ small }: { small?: boolean }) {
  return (
    <span
      className={cn(
        "bg-background absolute top-[13px] rounded-full",
        small
          ? "border-border left-[-25px] h-1 w-1 border-2"
          : "border-border left-[-27px] h-2 w-2 border-2",
      )}
      aria-hidden
    />
  )
}
