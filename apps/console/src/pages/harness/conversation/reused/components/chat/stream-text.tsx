import { useSmoothText } from "@/pages/harness/conversation/reused/core/hooks/use-smooth-text"
import { StreamingMarkdown } from "@/pages/harness/conversation/reused/components/markdown/streaming-markdown"

interface StreamTextProps {
  text: string
  /** render 模式终态正文：放大字号 + 衬线阅读体（CJK 行高 1.85）。 */
  reading?: boolean
  streaming?: boolean
}

export function StreamText({ text, reading, streaming }: StreamTextProps) {
  const shown = useSmoothText(text, Boolean(streaming))
  return (
    <div
      className="prose prose-base max-w-none dark:prose-invert"
      style={
        reading
          ? {
              fontFamily: "var(--font-reading-serif)",
              fontSize: "var(--text-reading)",
              lineHeight: 1.85,
              letterSpacing: "0.003em",
            }
          : { fontFamily: "var(--font-ai-response)" }
      }
    >
      <StreamingMarkdown text={shown} streaming={Boolean(streaming)} />
    </div>
  )
}
