import { createContext, useContext, useEffect, useState } from "react"
import { createPortal } from "react-dom"
import { useQuery } from "@tanstack/react-query"
import { ImageOff, Loader2, X } from "@/pages/harness/conversation/icons"

import type {UploadContent} from "@/pages/harness/conversation/reused/core/api/uploads"
import { cn } from "@/pages/harness/conversation/reused/lib/utils"

const EXT_MIME: Record<string, string> = {
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".png": "image/png",
  ".gif": "image/gif",
  ".webp": "image/webp",
}

function mimeFromName(filename: string): string {
  const ext = "." + (filename.split(".").pop()?.toLowerCase() ?? "")
  return EXT_MIME[ext] ?? "image/jpeg"
}

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

/**
 * 拉取 human 附件图片内容并生成可渲染 data URL。
 * 走网关 GET /threads/{threadId}/files/content?path=&file_id= —— 该端点支持 file_id 回退，
 * 覆盖「刚上传、session 文件尚未就绪」的场景；二进制以 base64 返回，超过 1MB 截断。
 */
export const AttachmentContentContext=createContext<{scope:string;container?:HTMLElement;load:(threadId:string,path:string,fileId:string|undefined,signal:AbortSignal)=>Promise<UploadContent>}|null>(null)

interface AttachmentImageProps {
  threadId: string | null | undefined
  path: string
  fileId?: string
  filename: string
  size: number
}

/**
 * human 气泡内的图片附件：缩略图 + 点击全屏放大（render / debug 共用 HumanBubble）。
 * 加载中显示占位；无 threadId / 拉取失败 / 超 1MB 截断时回退为文件名 chip。
 */
export function AttachmentImage({ threadId, path, fileId, filename, size }: AttachmentImageProps) {
  const [open, setOpen] = useState(false)
  const client=useContext(AttachmentContentContext)

  const { data, isLoading, isError } = useQuery({
    queryKey: ["human-attachment", client?.scope, threadId, path, fileId],
    queryFn: ({signal}) => {if(!client)throw new Error("附件读取未配置");return client.load(threadId as string,path,fileId,signal)},
    enabled: !!client && !!threadId && !!path,
    staleTime: 5 * 60_000,
    retry: false,
  })

  const dataUrl =
    data && data.encoding === "base64" && !data.truncated
      ? `data:${mimeFromName(filename)};base64,${data.content}`
      : null

  if (isLoading) {
    return (
      <div className="flex size-28 items-center justify-center rounded-lg bg-background/50">
        <Loader2 className="size-4 animate-spin text-muted-foreground" />
      </div>
    )
  }

  if (!dataUrl || isError) {
    // 回退：与非图片附件一致的文件名 chip
    return (
      <div className="flex items-center gap-2 rounded-lg bg-background/50 px-2.5 py-1.5">
        <ImageOff className="h-4 w-4 text-muted-foreground" />
        <div className="min-w-0">
          <p className="truncate text-caption font-medium">{filename}</p>
          <p className="text-caption text-muted-foreground">{formatFileSize(size)}</p>
        </div>
      </div>
    )
  }

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        title={filename}
        className="group relative size-28 overflow-hidden rounded-lg border border-border bg-background/50"
      >
        <img
          src={dataUrl}
          alt={filename}
          className="size-full object-cover transition-transform duration-200 group-hover:scale-[1.03]"
        />
      </button>
      {open && <Lightbox src={dataUrl} alt={filename} onClose={() => setOpen(false)} container={client?.container} />}
    </>
  )
}

function Lightbox({ src, alt, onClose,container }: { src: string; alt: string; onClose: () => void;container?:HTMLElement }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose()
    document.addEventListener("keydown", onKey)
    const prev = document.body.style.overflow
    document.body.style.overflow = "hidden"
    return () => {
      document.removeEventListener("keydown", onKey)
      document.body.style.overflow = prev
    }
  }, [onClose])

  return createPortal(
    <div
      className="fixed inset-0 z-[100] flex items-center justify-center bg-black/80 p-6 backdrop-blur-sm"
      onClick={onClose}
    >
      <button
        type="button"
        onClick={onClose}
        aria-label="关闭"
        className={cn(
          "absolute right-4 top-4 flex size-9 items-center justify-center rounded-full",
          "bg-white/10 text-white transition-colors hover:bg-white/20",
        )}
      >
        <X className="size-5" />
      </button>
      <img
        src={src}
        alt={alt}
        onClick={(e) => e.stopPropagation()}
        className="max-h-[90vh] max-w-[90vw] rounded-lg object-contain shadow-2xl"
      />
    </div>,
    container??document.body,
  )
}
