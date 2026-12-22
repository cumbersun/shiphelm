export type FileTreeFile = {
  kind: "file"
  name: string
  path: string
  size: number
  is_text: boolean
}

export type FileTreeDir = {
  kind: "dir"
  name: string
  path: string
  children: FileTreeNode[]
}

export type FileTreeNode = FileTreeFile | FileTreeDir

export type PreviewKind = "markdown" | "json" | "text" | null
export type FileViewMode = "raw" | "preview"

const TEXT_SUFFIXES = new Set([
  ".md",
  ".json",
  ".env",
  ".txt",
  ".csv",
  ".yaml",
  ".yml",
  ".j2",
  ".sh",
  ".py",
  ".js",
  ".ts",
])
const TEXT_NAMES = new Set(["SKILL.md", "api.json", "skill.env", "display.json"])

export function isTextSkillFile(path: string): boolean {
  const name = path.split("/").pop() ?? path
  if (TEXT_NAMES.has(name)) return true
  const dot = name.lastIndexOf(".")
  if (dot < 0) return false
  return TEXT_SUFFIXES.has(name.slice(dot).toLowerCase())
}

export function buildFileTree(files: readonly Pick<FileTreeFile, "path" | "size" | "is_text">[]): FileTreeNode[] {
  type DirAcc = { kind: "dir"; name: string; path: string; children: Map<string, DirAcc | FileTreeFile> }
  const root = new Map<string, DirAcc | FileTreeFile>()

  function ensureDir(parent: Map<string, DirAcc | FileTreeFile>, name: string, path: string): DirAcc {
    const existing = parent.get(name)
    if (existing && existing.kind === "dir") return existing
    const dir: DirAcc = { kind: "dir", name, path, children: new Map() }
    parent.set(name, dir)
    return dir
  }

  for (const file of files) {
    const parts = file.path.split("/").filter(Boolean)
    let cursor = root
    let prefix = ""
    for (let i = 0; i < parts.length; i++) {
      const name = parts[i]!
      prefix = prefix ? `${prefix}/${name}` : name
      if (i === parts.length - 1) {
        cursor.set(name, {
          kind: "file",
          name,
          path: file.path,
          size: file.size,
          is_text: file.is_text,
        })
      } else {
        cursor = ensureDir(cursor, name, prefix).children
      }
    }
  }

  function freeze(nodes: Map<string, DirAcc | FileTreeFile>): FileTreeNode[] {
    const dirs: FileTreeDir[] = []
    const filesOut: FileTreeFile[] = []
    for (const node of nodes.values()) {
      if (node.kind === "dir") {
        dirs.push({ kind: "dir", name: node.name, path: node.path, children: freeze(node.children) })
      } else {
        filesOut.push(node)
      }
    }
    dirs.sort((a, b) => a.name.localeCompare(b.name))
    filesOut.sort((a, b) => a.name.localeCompare(b.name))
    return [...dirs, ...filesOut]
  }

  return freeze(root)
}

export function previewKind(path: string, isText: boolean): PreviewKind {
  if (!isText) return null
  const lower = path.toLowerCase()
  if (lower.endsWith(".md")) return "markdown"
  if (lower.endsWith(".json")) return "json"
  return "text"
}

export function defaultViewMode(kind: PreviewKind): FileViewMode {
  if (kind === "markdown" || kind === "json") return "preview"
  return "raw"
}

export function canDeleteSkillFile(path: string): boolean {
  return path !== "SKILL.md"
}

export function normalizeSkillFilePath(raw: string): string {
  return raw.trim().replace(/\\/g, "/").replace(/^\/+/, "")
}

export function validateNewSkillFilePath(raw: string, existing: readonly string[]): string | null {
  const path = normalizeSkillFilePath(raw)
  if (!path) return "请填写文件路径"
  if (path.includes("..") || path.includes("//") || path.endsWith("/")) return "路径不合法"
  if (existing.includes(path)) return "文件已存在"
  if (!isTextSkillFile(path)) return "只支持在线文本文件"
  return null
}

export function newFileSeed(path: string): string {
  return path.toLowerCase().endsWith(".json") ? "{}\n" : ""
}
