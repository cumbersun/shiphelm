import { Check, Copy } from "@/pages/harness/conversation/icons"
import { useState } from "react"

import { cn } from "@/pages/harness/conversation/reused/lib/utils"

/** result.content 能 JSON.parse 则美化，否则原样文本。 */
export function prettyResult(content: string): string {
  try {
    return JSON.stringify(JSON.parse(content), null, 2)
  } catch {
    return content
  }
}

/** 复制按钮：点击复制 text，短暂显示「已复制」。 */
export function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <button
      type="button"
      onClick={(e) => {
        e.stopPropagation()
        navigator.clipboard?.writeText(text).then(() => {
          setCopied(true)
          setTimeout(() => setCopied(false), 1100)
        })
      }}
      className={cn(
        "border-border bg-card text-muted-foreground hover:text-foreground hover:border-border/80",
        "inline-flex items-center gap-1 rounded-[5px] border px-2 py-px font-mono text-caption transition-colors",
      )}
    >
      {copied ? (
        <>
          <Check className="h-3 w-3 text-green-600" />
          已复制
        </>
      ) : (
        <>
          <Copy className="h-3 w-3" />
          复制
        </>
      )}
    </button>
  )
}

/** 灰底 mono JSON / curl 块，右上角带复制按钮。 */
export function CodeBlock({
  label,
  text,
  accent,
}: {
  label: string
  text: string
  accent?: boolean
}) {
  return (
    <div>
      <div className="mb-1 flex items-center justify-between">
        <span
          className={cn(
            "font-mono text-caption uppercase tracking-wider",
            accent ? "text-primary" : "text-muted-foreground/70",
          )}
        >
          {label}
        </span>
        <CopyButton text={text} />
      </div>
      <pre className="border-border bg-muted/40 text-muted-foreground overflow-x-auto rounded-lg border px-3 py-2.5 font-mono text-caption leading-relaxed">
        {text}
      </pre>
    </div>
  )
}
