import { useEffect, useMemo, useState } from "react"
import { IconChevronDown as ChevronDown, IconChevronRight as ChevronRight, IconFile as File, IconFolder as Folder, IconFolderOpen as FolderOpen, IconLoader2 as Loader2, IconPlus as Plus, IconTrash as Trash2 } from "@/components/ui/icons"

import { Button } from "@/components/ui/button"
import { Dialog } from "@/components/ui/dialog"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Markdown } from "@/pages/harness/conversation/reused/components/markdown/markdown"
import type { SkillFileEntry } from "./types"
import {
  buildFileTree,
  canDeleteSkillFile,
  defaultViewMode,
  normalizeSkillFilePath,
  previewKind,
  validateNewSkillFilePath,
  type FileTreeNode,
  type FileViewMode,
} from "./file-tree"
import { parseSkillMd } from "./skill-md"
import { cn } from "@/lib/utils"

function formatPreview(path: string, isText: boolean, content: string): string {
  const kind = previewKind(path, isText)
  if (kind === "json") {
    try {
      return "```json\n" + JSON.stringify(JSON.parse(content), null, 2) + "\n```"
    } catch {
      return content
    }
  }
  return content
}

function SkillDocumentPreview({ content }: { content: string }) {
  const doc = useMemo(() => parseSkillMd(content), [content])
  return (
    <ScrollArea label="Skill 文档预览" className="min-h-0 flex-1">
      <div className="mx-auto max-w-3xl px-7 py-7">
        {doc.hasFrontmatter && (doc.description || doc.extraFields.length > 0) ? (
          <header className="mb-5 pb-4">
            {doc.description ? (
              <p className="text-muted-foreground text-body leading-6">{doc.description}</p>
            ) : null}
            {doc.extraFields.length > 0 ? (
              <div className="mt-3 flex flex-wrap gap-1.5">
                {doc.extraFields.map((field) => (
                  <span
                    key={field.key}
                    className="bg-muted text-muted-foreground rounded-md px-1.5 py-0.5 font-mono text-caption"
                  >
                    {field.key}
                    {field.value ? ` · ${field.value}` : ""}
                  </span>
                ))}
              </div>
            ) : null}
          </header>
        ) : null}
        {doc.body.trim() ? (
          <div className="prose prose-sm dark:prose-invert max-w-none">
            <Markdown content={doc.body} />
          </div>
        ) : null}
      </div>
    </ScrollArea>
  )
}

function TreeNode({
  node,
  depth,
  selectedPath,
  collapsed,
  onToggle,
  onSelect,
}: {
  node: FileTreeNode
  depth: number
  selectedPath: string | null
  collapsed: Set<string>
  onToggle: (path: string) => void
  onSelect: (path: string) => void
}) {
  if (node.kind === "dir") {
    const open = !collapsed.has(node.path)
    return (
      <div>
        <button
          type="button"
          onClick={() => onToggle(node.path)}
          style={{ paddingLeft: 8 + depth * 12 }}
          className="text-muted-foreground hover:bg-muted flex w-full items-center gap-1 rounded-md py-1 pr-2 text-left text-ui"
        >
          {open ? <ChevronDown className="icon-small shrink-0" /> : <ChevronRight className="icon-small shrink-0" />}
          {open ? <FolderOpen className="icon-small shrink-0" /> : <Folder className="icon-small shrink-0" />}
          <span className="truncate">{node.name}</span>
        </button>
        {open
          ? node.children.map((child) => (
              <TreeNode
                key={child.path}
                node={child}
                depth={depth + 1}
                selectedPath={selectedPath}
                collapsed={collapsed}
                onToggle={onToggle}
                onSelect={onSelect}
              />
            ))
          : null}
      </div>
    )
  }
  return (
    <button
      type="button"
      onClick={() => onSelect(node.path)}
      style={{ paddingLeft: 24 + depth * 12 }}
      className={cn(
        "flex w-full items-center gap-1.5 rounded-md py-1 pr-2 text-left font-mono text-caption",
        node.path === selectedPath ? "bg-secondary text-foreground" : "text-muted-foreground hover:bg-muted",
      )}
    >
      <File className="icon-small shrink-0" />
      <span className="truncate">{node.name}</span>
    </button>
  )
}

export function SkillFileExplorer({
  files,
  selectedPath,
  draft,
  canEdit,
  dirty,
  saving,
  deleting,
  onSelect,
  onDraftChange,
  onSave,
  onCreate,
  onDelete,
  readOnly = false,
}: {
  files: SkillFileEntry[]
  selectedPath: string | null
  draft: string
  canEdit: boolean
  dirty: boolean
  saving: boolean
  deleting: boolean
  onSelect: (path: string) => void
  onDraftChange: (value: string) => void
  onSave: () => void
  onCreate: (path: string) => Promise<boolean>
  onDelete: (path: string) => void
  readOnly?: boolean
}) {
  const tree = useMemo(() => buildFileTree(files), [files])
  const selected = files.find((file) => file.path === selectedPath)
  const kind = selected ? previewKind(selected.path, selected.is_text) : null
  const [view, setView] = useState<FileViewMode>("raw")
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())
  const [createOpen, setCreateOpen] = useState(false)
  const [newPath, setNewPath] = useState("")
  const [createError, setCreateError] = useState<string | null>(null)

  useEffect(() => {
    setView(defaultViewMode(kind))
  }, [selectedPath, kind])

  function toggleDir(path: string) {
    setCollapsed((prev) => {
      const next = new Set(prev)
      if (next.has(path)) next.delete(path)
      else next.add(path)
      return next
    })
  }

  async function handleCreate() {
    const path = normalizeSkillFilePath(newPath)
    const err = validateNewSkillFilePath(path, files.map((file) => file.path))
    if (err) {
      setCreateError(err)
      return
    }
    const ok = await onCreate(path)
    if (ok) {
      setCreateOpen(false)
      setNewPath("")
      setCreateError(null)
    }
  }

  return (
    <div className="flex min-h-0 flex-1 overflow-hidden">
      <div className="skill-file-tree flex shrink-0 flex-col bg-muted/30">
        <div className="flex items-center justify-between px-2 py-1.5">
          <p className="text-muted-foreground text-caption">文件</p>
          <Button
            disabled={readOnly || saving}
            size="sm"
            variant="subtle"

            onClick={() => {
              setCreateOpen(true)
              setCreateError(null)
            }}
          >
            <Plus className="mr-1 icon-small" />
            新建
          </Button>
        </div>
        <ScrollArea label="Skill 文件树" className="min-h-0 flex-1" viewportClassName="px-1 pb-2">
          {tree.length === 0 ? (
            <p className="text-muted-foreground px-2 py-6 text-center text-caption">暂无文件</p>
          ) : (
            tree.map((node) => (
              <TreeNode
                key={node.path}
                node={node}
                depth={0}
                selectedPath={selectedPath}
                collapsed={collapsed}
                onToggle={toggleDir}
                onSelect={onSelect}
              />
            ))
          )}
        </ScrollArea>
      </div>
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex shrink-0 flex-wrap items-center gap-2 px-3 py-1.5">
          {kind ? (
            <div className="bg-muted flex rounded-md p-0.5">
              <button
                type="button"
                onClick={() => setView("raw")}
                className={cn(
                  "control-button button-compact rounded px-2 text-ui",
                  view === "raw" ? "bg-background text-foreground" : "text-muted-foreground",
                )}
              >
                源文件
              </button>
              <button
                type="button"
                onClick={() => setView("preview")}
                className={cn(
                  "control-button button-compact rounded px-2 text-ui",
                  view === "preview" ? "bg-background text-foreground" : "text-muted-foreground",
                )}
              >
                预览
              </button>
            </div>
          ) : null}
          <p className="text-muted-foreground min-w-0 flex-1 truncate font-mono text-caption">
            {selectedPath ?? "未选文件"}
          </p>
          <Button
            size="sm"

            disabled={readOnly || !canEdit || !dirty || saving}
            onClick={onSave}
          >
            {saving ? <Loader2 className="mr-1 icon-small animate-spin" /> : null}
            保存
          </Button>
          <Button
            size="sm"
            variant="secondary"
            className="text-destructive"
            disabled={readOnly || !selectedPath || !canDeleteSkillFile(selectedPath) || deleting || saving}
            title={selectedPath && !canDeleteSkillFile(selectedPath) ? "不能删除 SKILL.md" : "删除文件"}
            aria-label={selectedPath && !canDeleteSkillFile(selectedPath) ? "不能删除 SKILL.md" : "删除文件"}
            onClick={() => selectedPath && onDelete(selectedPath)}
          >
            <Trash2 className="icon-small" />
          </Button>
        </div>
        {canEdit ? (
          view === "preview" && kind ? (
            kind === "text" ? (
              <ScrollArea label="Skill 文本预览" className="min-h-0 flex-1" viewportClassName="px-5 py-4">
                <pre className="font-mono text-ui whitespace-pre-wrap">{draft}</pre>
              </ScrollArea>
            ) : selectedPath === "SKILL.md" ? (
              <SkillDocumentPreview content={draft} />
            ) : (
              <ScrollArea label="Skill 资源预览" className="min-h-0 flex-1">
                <div className="prose prose-sm dark:prose-invert mx-auto max-w-3xl px-7 py-7">
                  <Markdown content={formatPreview(selected?.path ?? selectedPath ?? "", true, draft)} />
                </div>
              </ScrollArea>
            )
          ) : (
            <div className="relative min-h-0 flex-1">
              <textarea
                aria-label="Skill 文件内容"
                readOnly={readOnly}
                value={draft}
                onChange={(e) => onDraftChange(e.target.value)}
                className="field absolute inset-0 h-full min-h-48 resize-none font-mono text-ui"
              />
            </div>
          )
        ) : (
          <p className="text-muted-foreground p-4 text-caption">二进制或不支持在线编辑的文件，请用 ZIP 覆盖。</p>
        )}
      </div>
      <Dialog open={createOpen} onOpenChange={setCreateOpen} title="新建文件" description="相对技能根目录的路径，例如 references/notes.md" nested>
          <input
            value={newPath}
            onChange={(e) => setNewPath(e.target.value)}
            placeholder="references/notes.md"
            aria-label="新建 Skill 文件路径" className="field font-mono"
          />
          {createError ? <p className="text-destructive text-caption">{createError}</p> : null}
          <div className="mt-4 flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setCreateOpen(false)}>
              取消
            </Button>
            <Button onClick={() => void handleCreate()}>创建</Button>
          </div>
      </Dialog>
    </div>
  )
}
