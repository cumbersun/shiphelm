export type StreamingMarkdownBlock =
  | { mode: "markdown"; text: string }
  | { mode: "plain"; text: string }

const OPEN_FENCE = /^( {0,3})(`{3,}|~{3,})(.*)$/
const CLOSE_FENCE = /^( {0,3})(`{3,}|~{3,})\s*$/

function isFenceCloser(line: string, fenceChar: string, fenceLen: number): boolean {
  const m = CLOSE_FENCE.exec(line)
  if (!m) return false
  const marker = m[2]!
  return marker[0] === fenceChar && marker.length >= fenceLen
}

function flushParagraph(blocks: StreamingMarkdownBlock[], lines: string[]): void {
  if (lines.length === 0) return
  blocks.push({ mode: "markdown", text: lines.join("\n") })
  lines.length = 0
}

/**
 * 把流式 Markdown 切成稳定块 + 尾巴。
 * 已闭合围栏/段落是 markdown（可走完整渲染与高亮）；
 * 未闭合围栏是 plain（只追加文本，不高亮）。
 */
export function splitStreamingMarkdown(source: string): StreamingMarkdownBlock[] {
  return splitWithTail(source).blocks
}

interface SplitResult {
  blocks: StreamingMarkdownBlock[]
  /** 末尾 plain 块在 source 中的起始偏移；没有 plain 尾块时为 source.length。 */
  tailStart: number
}

function splitWithTail(source: string): SplitResult {
  if (source.length === 0) return { blocks: [], tailStart: 0 }

  const blocks: StreamingMarkdownBlock[] = []
  const prose: string[] = []
  let proseStart = 0
  let fence: string[] | null = null
  let fenceStart = 0
  let fenceChar = ""
  let fenceLen = 0
  let offset = 0

  for (const line of source.split("\n")) {
    const lineStart = offset
    offset += line.length + 1
    if (fence) {
      fence.push(line)
      if (isFenceCloser(line, fenceChar, fenceLen)) {
        blocks.push({ mode: "markdown", text: fence.join("\n") })
        fence = null
      }
      continue
    }

    const open = OPEN_FENCE.exec(line)
    if (open) {
      flushParagraph(blocks, prose)
      fence = [line]
      fenceStart = lineStart
      const marker = open[2]!
      fenceChar = marker[0]!
      fenceLen = marker.length
      continue
    }

    if (line === "") {
      flushParagraph(blocks, prose)
      continue
    }
    if (prose.length === 0) proseStart = lineStart
    prose.push(line)
  }

  if (fence) {
    blocks.push({ mode: "plain", text: fence.join("\n") })
    return { blocks, tailStart: fenceStart }
  }
  if (prose.length > 0) {
    blocks.push({ mode: "plain", text: prose.join("\n") })
    return { blocks, tailStart: proseStart }
  }
  return { blocks, tailStart: source.length }
}

export interface StreamingSplitState {
  /** source 中已稳定部分（tailStart 之前）的文本。 */
  head: string
  /** 稳定部分对应的块（不含 plain 尾块）。 */
  stable: StreamingMarkdownBlock[]
}

/**
 * 增量切块：尾块起点一定在块边界（围栏外、段落起始），
 * 只要 source 仍以上次的稳定前缀开头，就只对尾部重新切分，稳定块沿用。
 * 结果与 splitStreamingMarkdown(source) 一致。
 */
export function splitStreamingMarkdownIncremental(
  source: string,
  prev: StreamingSplitState | undefined,
): { blocks: StreamingMarkdownBlock[]; state: StreamingSplitState } {
  const reuse = prev !== undefined && prev.head.length > 0 && source.startsWith(prev.head)
  const base = reuse ? prev.head.length : 0
  const stableBefore = reuse ? prev.stable : []
  const { blocks: tailBlocks, tailStart } = splitWithTail(reuse ? source.slice(base) : source)

  const last = tailBlocks[tailBlocks.length - 1]
  const hasPlainTail = last?.mode === "plain"
  const stableTail = hasPlainTail ? tailBlocks.slice(0, -1) : tailBlocks
  const stable = stableBefore.length === 0 ? stableTail : [...stableBefore, ...stableTail]
  // 没有 plain 尾块时，最后一行可能还未写完（如围栏收尾行继续变长），不复用，下一帧整体重切。
  const head = hasPlainTail ? source.slice(0, base + tailStart) : ""
  return {
    blocks: hasPlainTail ? [...stable, last] : stable,
    state: { head, stable },
  }
}
