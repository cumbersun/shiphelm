import { useCallback, useEffect, useState } from "react"
import { getSingletonHighlighter, bundledLanguages, type BundledLanguage } from "shiki/bundle/web"
import { createJavaScriptRegexEngine } from "shiki/engine/javascript"
const engine = createJavaScriptRegexEngine()
async function codeToHtml(code: string, options: {lang: string; theme: "github-light" | "github-dark"}) {
  const lang = Object.hasOwn(bundledLanguages,options.lang) ? options.lang as BundledLanguage : "text"
  const highlighter = await getSingletonHighlighter({engine,langs:[lang],themes:[options.theme]})
  return highlighter.codeToHtml(code,{lang,theme:options.theme})
}
import { Check, Copy } from "@/pages/harness/conversation/icons"

import { cn } from "@/pages/harness/conversation/reused/lib/utils"
import { useTheme } from "@/pages/harness/conversation/reused/providers/theme-provider"

interface CodeBlockProps {
  code: string
  language?: string
}

const PRELOAD_LANGS = ["text", "json", "python", "typescript", "bash", "sql"]

// 空闲时预热 Shiki 的语言包与主题，避免第一个代码块出现时才异步加载而闪一下。
if (typeof window !== "undefined") {
  const warmup = () => {
    for (const theme of ["github-light", "github-dark"] as const) {
      for (const lang of PRELOAD_LANGS) {
        void codeToHtml("", { lang, theme }).catch(() => {})
      }
    }
  }
  if ("requestIdleCallback" in window) window.requestIdleCallback(warmup)
  else setTimeout(warmup, 2000)
}

export function CodeBlock({ code, language }: CodeBlockProps) {
  const { resolvedTheme } = useTheme()
  const [html, setHtml] = useState("")
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    let cancelled = false
    codeToHtml(code, {
      lang: language ?? "text",
      theme: resolvedTheme === "dark" ? "github-dark" : "github-light",
    })
      .then((result) => {
        if (!cancelled) setHtml(result)
      })
      .catch(() => {
        // Shiki loading failed — fallback to plain pre
      })
    return () => {
      cancelled = true
    }
  }, [code, language, resolvedTheme])

  const handleCopy = useCallback(() => {
    navigator.clipboard.writeText(code).then(() => {
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    })
  }, [code])

  const header = (
    <div className="flex items-center justify-between px-4 py-1.5 text-caption">
      <span className="text-muted-foreground select-none">
        {language ?? "text"}
      </span>
      <button
        type="button"
        onClick={handleCopy}
        className={cn(
          "flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors",
          "text-muted-foreground hover:text-foreground hover:bg-muted",
        )}
        aria-label={copied ? "Copied" : "Copy code"}
      >
        {copied ? (
          <>
            <Check className="size-3.5" />
            <span>Copied</span>
          </>
        ) : (
          <>
            <Copy className="size-3.5" />
            <span>Copy</span>
          </>
        )}
      </button>
    </div>
  )

  if (!html) {
    return (
      <div className="my-4 overflow-hidden rounded-lg border bg-card">
        {header}
        <pre className="overflow-x-auto !rounded-none !bg-transparent p-4 text-body leading-relaxed !text-foreground">
          <code>{code}</code>
        </pre>
      </div>
    )
  }

  return (
    <div className="my-4 overflow-hidden rounded-lg border bg-card">
      {header}
      <div
        className="overflow-x-auto [&_pre]:!m-0 [&_pre]:!rounded-none [&_pre]:!border-0 [&_pre]:p-4 [&_pre]:text-body [&_pre]:leading-relaxed"
        dangerouslySetInnerHTML={{ __html: html }}
      />
    </div>
  )
}
