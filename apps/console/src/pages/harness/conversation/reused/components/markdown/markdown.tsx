import type { ComponentPropsWithoutRef } from "react"
import ReactMarkdown, { type Components } from "react-markdown"
import remarkGfm from "remark-gfm"
import remarkMath from "remark-math"
import rehypeKatex from "rehype-katex"
import "katex/dist/katex.min.css"

import { cn } from "@/pages/harness/conversation/reused/lib/utils"
import { CodeBlock } from "./code-block"
import { MermaidBlock } from "./mermaid-block"

interface MarkdownProps {
  content: string
}

const remarkPlugins = [remarkGfm, remarkMath]
const rehypePlugins: import("unified").PluggableList = [[rehypeKatex, { trust: false, strict: "error" }]]

const components: Components = {
  img({ alt }) { return <span className="text-muted-foreground">[图片：{alt || "附件"}]</span> },
  code({ className, children, ...props }) {
    const match = /language-(\w+)/.exec(className ?? "")
    const lang = match?.[1]
    const codeStr = String(children).replace(/\n$/, "")

    // Fenced code blocks always receive a className like "language-xxx"
    // Also treat multi-line content as block code
    const isBlock = !!lang || codeStr.includes("\n")

    if (lang === "mermaid") {
      return <MermaidBlock code={codeStr} />
    }

    if (isBlock) {
      return <CodeBlock code={codeStr} language={lang} />
    }

    // Inline code
    return (
      <code
        className={cn(
          "rounded bg-muted px-1.5 py-0.5 font-mono text-body text-primary",
          className,
        )}
        {...props}
      >
        {children}
      </code>
    )
  },

  a({ href, children, ...props }: ComponentPropsWithoutRef<"a">) {
    return (
      <a
        href={href}
        target="_blank"
        rel="noopener noreferrer"
        className="text-primary underline hover:opacity-80"
        {...props}
      >
        {children}
      </a>
    )
  },

  table({ children, ...props }: ComponentPropsWithoutRef<"table">) {
    return (
      <div className="my-4 overflow-x-auto">
        <table
          className="min-w-full border-collapse border text-body"
          {...props}
        >
          {children}
        </table>
      </div>
    )
  },

  th({ children, ...props }: ComponentPropsWithoutRef<"th">) {
    return (
      <th
        className="border bg-muted px-3 py-2 text-left font-semibold"
        {...props}
      >
        {children}
      </th>
    )
  },

  td({ children, ...props }: ComponentPropsWithoutRef<"td">) {
    return (
      <td className="border px-3 py-2" {...props}>
        {children}
      </td>
    )
  },

  blockquote({
    children,
    ...props
  }: ComponentPropsWithoutRef<"blockquote">) {
    return (
      <blockquote
        className="my-4 border-l-4 border-primary/40 pl-4 italic text-muted-foreground"
        {...props}
      >
        {children}
      </blockquote>
    )
  },

  pre({ children }: ComponentPropsWithoutRef<"pre">) {
    // react-markdown wraps fenced code in <pre><code>...</code></pre>
    // Our code component already handles the block rendering,
    // so we just pass children through without adding another <pre>
    return <>{children}</>
  },
}

export function Markdown({ content }: MarkdownProps) {
  return (
    <ReactMarkdown
      remarkPlugins={remarkPlugins}
      rehypePlugins={rehypePlugins}
      components={components}
    >
      {content}
    </ReactMarkdown>
  )
}
