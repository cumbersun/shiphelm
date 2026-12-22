import { X, FileText, Loader2 } from "@/pages/harness/conversation/icons"

import type { PendingFile } from "@/pages/harness/conversation/reused/core/hooks/use-file-upload"
import { cn } from "@/pages/harness/conversation/reused/lib/utils"

interface FilePreviewBarProps {
  files: PendingFile[]
  onRemove: (id: string) => void
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

function FilePreviewItem({ file, onRemove }: { file: PendingFile; onRemove: () => void }) {
  const isImage = file.previewUrl !== null
  const isProcessing = file.status === "processing"

  return (
    <div
      className={cn(
        "group relative flex h-16 shrink-0 items-center gap-2 rounded-lg border bg-muted/50 px-2",
        isImage ? "w-16 justify-center" : "max-w-[180px]",
        file.status === "error" && "border-destructive/50",
      )}
    >
      {/* 内容 */}
      {isImage ? (
        <img
          src={file.previewUrl!}
          alt={file.name}
          className="h-full w-full rounded-md object-cover"
        />
      ) : (
        <>
          <FileText className="h-5 w-5 shrink-0 text-muted-foreground" />
          <div className="min-w-0 flex-1">
            <p className="truncate text-caption font-medium" title={file.name}>{file.name}</p>
            <p className="text-caption text-muted-foreground">{formatSize(file.size)}</p>
          </div>
        </>
      )}

      {/* 加载指示 */}
      {isProcessing && (
        <div className="absolute inset-0 flex items-center justify-center rounded-lg bg-background/60">
          <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
        </div>
      )}

      {/* 移除按钮 */}
      <button
        type="button"
        aria-label={`移除附件 ${file.name}`}
        onClick={onRemove}
        className="absolute -right-1.5 -top-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-foreground/80 text-background"
      >
        <X className="h-3 w-3" />
      </button>
    </div>
  )
}

export function FilePreviewBar({ files, onRemove }: FilePreviewBarProps) {
  if (files.length === 0) return null

  return (
    <div className="flex gap-2 overflow-x-auto px-3.5 pt-3 pb-1">
      {files.map((file) => (
        <FilePreviewItem key={file.id} file={file} onRemove={() => onRemove(file.id)} />
      ))}
    </div>
  )
}
