import { memo, useRef } from "react"

import { Markdown } from "@/pages/harness/conversation/reused/components/markdown/markdown"
import {
  splitStreamingMarkdownIncremental,
  type StreamingSplitState,
} from "@/pages/harness/conversation/reused/core/utils/streaming-markdown"

const FrozenMarkdown = memo(function FrozenMarkdown({ text }: { text: string }) {
  return <Markdown content={text} />
})

/**
 * 流式 Markdown：已闭合块冻结；未闭合围栏/未结束段落走纯文本，不跑 Shiki/mermaid。
 * 流式结束（streaming=false）后尾块按 markdown 渲染，前面已冻结的块不会重建。
 * 未结束段落沿用正文的字体与排版；未闭合围栏使用与 CodeBlock 一致的容器，避免样式跳变。
 */
export function StreamingMarkdown({
  text,
  streaming = true,
}: {
  text: string
  streaming?: boolean
}) {
  const stateRef = useRef<StreamingSplitState | undefined>(undefined)
  const { blocks, state } = splitStreamingMarkdownIncremental(text, stateRef.current)
  stateRef.current = state
  return (
    <>
      {blocks.map((block, i) => {
        if (block.mode === "markdown" || !streaming) {
          return <FrozenMarkdown key={i} text={block.text} />
        }
        if (isFenceText(block.text)) {
          return (
            <div key={i} className="not-prose my-4 overflow-hidden rounded-lg border bg-card">
              <pre className="overflow-x-auto p-4 text-body leading-relaxed whitespace-pre-wrap">
                <code>{block.text}</code>
              </pre>
            </div>
          )
        }
        return (
          <p key={i} className="whitespace-pre-wrap">
            {block.text}
          </p>
        )
      })}
    </>
  )
}

function isFenceText(text: string): boolean {
  return /^ {0,3}(`{3,}|~{3,})/.test(text)
}
