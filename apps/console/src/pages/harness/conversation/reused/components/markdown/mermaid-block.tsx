import { useEffect, useState } from "react"
import DOMPurify from "dompurify"
import { useTheme } from "@/pages/harness/conversation/reused/providers/theme-provider"

interface MermaidBlockProps {
  code: string
}

export function MermaidBlock({ code }: MermaidBlockProps) {
  const { resolvedTheme } = useTheme()
  const [source, setSource] = useState("")
  const [error, setError] = useState("")

  useEffect(() => {
    let cancelled = false
    let objectUrl: string | undefined
    setSource("");setError("")

    void import("mermaid").then(async ({ default: mermaid }) => {
      if (cancelled) return
      mermaid.initialize({
        startOnLoad: false,
        securityLevel: "strict",
        htmlLabels: false,
        maxTextSize: 50000,
        suppressErrorRendering: true,
        secure: ["secure", "securityLevel", "startOnLoad", "maxTextSize", "maxEdges", "suppressErrorRendering", "htmlLabels", "flowchart", "theme", "themeCSS", "themeVariables", "fontFamily", "altFontFamily", "dompurifyConfig"],
        theme: resolvedTheme === "dark" ? "dark" : "default",
      })
      const id = `mermaid-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
      const { svg } = await mermaid.render(id, code)
      if (cancelled) return
      const clean = DOMPurify.sanitize(svg, { USE_PROFILES: { svg: true, svgFilters: true }, FORBID_TAGS: ["foreignObject", "script"], RETURN_DOM_FRAGMENT: true })
      const image = clean.querySelector("svg")
      if (!image) throw new Error("图表未生成有效图片")
      const box = image.getAttribute("viewBox")?.trim().split(/[\s,]+/).map(Number)
      if (box?.length === 4 && box.every(Number.isFinite) && box[2]! > 0 && box[3]! > 0) {
        image.setAttribute("width", String(box[2]))
        image.setAttribute("height", String(box[3]))
      }
      // SVG is an image document: its CSS cannot enter the management DOM.
      objectUrl = URL.createObjectURL(new Blob([new XMLSerializer().serializeToString(image)], { type: "image/svg+xml" }))
      setSource(objectUrl)
    }).catch((e: unknown) => {
      if (!cancelled) setError(String(e))
    })

    return () => {
      cancelled = true
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [code, resolvedTheme])

  if (error) {
    return (
      <div role="alert" className="mermaid-error my-4 rounded-lg border bg-card p-4 text-body">
        <p>图表无法显示，可复制原回答中的图表代码重试</p>
        <details><summary>查看原因</summary><pre>{error}</pre></details>
      </div>
    )
  }

  if (!source) {
    return (
      <div className="my-4 h-32 animate-pulse rounded-lg bg-muted" />
    )
  }

  return (
    <div className="my-4 overflow-x-auto mermaid-diagram">
      <img src={source} alt="Mermaid 图表" onError={() => setError("图表加载失败，可复制原回答中的图表代码重试")} />
    </div>
  )
}
