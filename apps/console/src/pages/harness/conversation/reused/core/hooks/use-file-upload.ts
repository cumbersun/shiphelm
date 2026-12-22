import { useCallback, useEffect, useRef, useState } from "react"
import imageCompression from "browser-image-compression"

import {
  type UploadsClient,
  type UploadedFileInfo,
  type UploadsConfig,
} from "@/pages/harness/conversation/reused/core/api/uploads"

// ── 类型 ─────────────────────────────────────────────────

export interface PendingFile {
  /** 客户端唯一 ID */
  id: string
  /** 原始文件名 */
  name: string
  /** 文件大小 (bytes) */
  size: number
  /** MIME type */
  type: string
  /** 本地预览 URL (图片用 ObjectURL，文档为 null) */
  previewUrl: string | null
  /** 状态: processing = 压缩/上传中, uploaded = 已上传, error = 失败 */
  status: "processing" | "uploaded" | "error"
  /** 压缩/处理后的 File 对象 */
  file: File
  /** 上传后的服务端信息 */
  uploadInfo?: UploadedFileInfo
}

export interface FileInMessage {
  file_id: string
  filename: string
  size: number
  path: string
  virtual_path: string
  extension: string
  is_current_turn_upload: boolean
  is_file_id_consumed: boolean
  status: "uploaded"
}

export interface UseFileUploadOptions {
  /** 兼容旧调用形状；新上传链路不再提前创建 thread。 */
  api: UploadsClient
  scope: string
  onError: (message:string)=>void
}

// ── 常量 ─────────────────────────────────────────────────

const IMAGE_EXTENSIONS = new Set([".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic"])

const TEXT_LIKE_EXTENSIONS = new Set([".txt", ".md", ".csv", ".json"])

const MIME_TO_EXT: Record<string, string> = {
  "image/jpeg": ".jpg",
  "image/png": ".png",
  "image/gif": ".gif",
  "image/webp": ".webp",
  "image/heic": ".heic",
  "application/pdf": ".pdf",
  "text/plain": ".txt",
  "text/csv": ".csv",
  "application/json": ".json",
  "application/zip": ".zip",
  "application/msword": ".doc",
  "application/vnd.openxmlformats-officedocument.wordprocessingml.document": ".docx",
  "application/vnd.ms-excel": ".xls",
  "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": ".xlsx",
}

// ── 工具函数 ─────────────────────────────────────────────

/** 确保文件有正确的文件名（Blob / 粘贴文件可能没有扩展名） */
function ensureFilename(file: File): File {
  // 已有合法文件名（包含扩展名），直接返回
  if (file.name && file.name !== "blob" && file.name.includes(".")) {
    return file
  }
  const ext = MIME_TO_EXT[file.type] ?? ""
  const baseName = file.name && file.name !== "blob" ? file.name : "file"
  const newName = ext ? `${baseName}${ext}` : baseName
  return new File([file], newName, { type: file.type, lastModified: file.lastModified })
}

function isImageFile(file: File): boolean {
  const ext = "." + file.name.split(".").pop()?.toLowerCase()
  return IMAGE_EXTENSIONS.has(ext) || file.type.startsWith("image/")
}

function inferFileExtension(filename: string): string {
  const ext = filename.includes(".") ? "." + (filename.split(".").pop()?.toLowerCase() || "") : ""
  return ext === "." ? "" : ext
}

/** GIF 取首帧，返回 JPEG File */
function extractGifFirstFrame(file: File): Promise<File> {
  return new Promise((resolve, reject) => {
    const img = new Image()
    const url = URL.createObjectURL(file)
    img.onload = () => {
      const canvas = document.createElement("canvas")
      canvas.width = img.naturalWidth
      canvas.height = img.naturalHeight
      const ctx = canvas.getContext("2d")!
      ctx.drawImage(img, 0, 0)
      URL.revokeObjectURL(url)
      canvas.toBlob(
        (blob) => {
          if (!blob) return reject(new Error("GIF 首帧提取失败"))
          const name = file.name.replace(/\.gif$/i, ".jpg")
          resolve(new File([blob], name, { type: "image/jpeg" }))
        },
        "image/jpeg",
        0.8,
      )
    }
    img.onerror = () => {
      URL.revokeObjectURL(url)
      reject(new Error("GIF 加载失败"))
    }
    img.src = url
  })
}

// ISH bundles this library and keeps CSP closed to blob workers and CDN imports.
async function compressImage(file: File): Promise<File> {
  // GIF → 取首帧转 JPEG
  if (file.type === "image/gif") {
    const frame = await extractGifFirstFrame(file)
    return imageCompression(frame, {
      maxWidthOrHeight: 1568,
      maxSizeMB: 1,
      initialQuality: 0.8,
      useWebWorker: false,
      preserveExif: false,
    })
  }

  // PNG → 只缩放，保持格式
  if (file.type === "image/png") {
    return imageCompression(file, {
      maxWidthOrHeight: 1568,
      maxSizeMB: 2,
      fileType: "image/png",
      useWebWorker: false,
    })
  }

  // JPEG / WebP / HEIC → 缩放 + JPEG 压缩
  return imageCompression(file, {
    maxWidthOrHeight: 1568,
    maxSizeMB: 1,
    initialQuality: 0.8,
    useWebWorker: false,
    preserveExif: false,
  })
}

// ── Hook ─────────────────────────────────────────────────


export function useFileUpload({api,scope,onError}: UseFileUploadOptions) {
  const [pendingFiles, commitFiles] = useState<PendingFile[]>([])
  const pendingRef=useRef<PendingFile[]>([]),controllers=useRef(new Map<string,AbortController>()),generation=useRef(0)
  const configRef=useRef<Promise<UploadsConfig>|null>(null)
  const setPendingFiles=useCallback((update:(previous:PendingFile[])=>PendingFile[])=>{const next=update(pendingRef.current);pendingRef.current=next;commitFiles(next)},[])
  const fileInputRef = useRef<HTMLInputElement>(null)
  const idCounter = useRef(0)

  /** 获取配置（带缓存） */
  const getConfig = useCallback(async (): Promise<UploadsConfig> => {
    if (!configRef.current) {
      const pending:Promise<UploadsConfig>=api.fetchConfig().catch(error=>{if(configRef.current===pending)configRef.current=null;throw error})
      configRef.current=pending
    }
    return configRef.current
  }, [api])

  /** 生成 accept 字符串给 <input> */
  const getAcceptString = useCallback(async (): Promise<string> => {
    const config = await getConfig()
    return config.allowed_extensions.join(",")
  }, [getConfig])

  /** 更新单个文件状态 */
  const updateFile = useCallback((id: string, updates: Partial<PendingFile>) => {
    setPendingFiles((prev) => prev.map((f) => (f.id === id ? { ...f, ...updates } : f)))
  }, [])

  /** 单文件处理+上传流水线: 压缩(图片) → 用户级 upload */
  const processAndUpload = useCallback(
    async (file: File, fileId: string, fileName: string) => {
      try {
        const controller=new AbortController();controllers.current.set(fileId,controller)
        let processedFile = file

        // 图片压缩
        if (isImageFile(file)) {
          try {
            const compressed = await compressImage(file)
            // browser-image-compression 返回 Blob，需要包装为 File 以保留文件名
            processedFile = new File([compressed], fileName, {
              type: compressed.type,
              lastModified: Date.now(),
            })
          } catch {
            // 压缩失败使用原文件
            processedFile = file
          }
        }

        // 用户级上传返回的对象会在发送 run/stream 时原样进入 files，并由后端消费 file_id。
        if(!pendingRef.current.some(item=>item.id===fileId))return
        const response = await api.upload([processedFile],controller.signal)
        if(!pendingRef.current.some(item=>item.id===fileId))return
        const uploadedFile = response.file_ids[0]
        if (!uploadedFile?.file_id) {
          throw new Error("upload response missing file_id")
        }
        const displayName = uploadedFile.filename || uploadedFile.file_name || fileName
        const virtualPath =
          uploadedFile.virtual_path || uploadedFile.path || `/mnt/user-data/uploads/${displayName}`
        const info: UploadedFileInfo = {
          file_id: uploadedFile.file_id,
          filename: displayName,
          size: uploadedFile.size ?? processedFile.size,
          path: uploadedFile.path || virtualPath,
          virtual_path: virtualPath,
          extension: uploadedFile.extension ?? inferFileExtension(displayName),
          is_current_turn_upload: uploadedFile.is_current_turn_upload ?? true,
          is_file_id_consumed: uploadedFile.is_file_id_consumed ?? false,
        }

        updateFile(fileId, {
          file: processedFile,
          size: processedFile.size,
          name: displayName,
          status: "uploaded",
          uploadInfo: info,
        })
      } catch {
        if(pendingRef.current.some(item=>item.id===fileId)){updateFile(fileId, { status: "error" });onError(`文件上传失败: ${fileName}`)}
      } finally {
        controllers.current.delete(fileId)
      }
    },
    [updateFile,api,onError],
  )

  /** 添加文件 — 每个文件立即进入处理+上传流水线 */
  const addFiles = useCallback(
    async (rawFiles: File[]) => {
      const current=generation.current
      const config = await getConfig()
      if(current!==generation.current)return
      const maxBytes = config.max_file_size_mb * 1024 * 1024
      const maxTotalBytes = config.max_total_size_mb * 1024 * 1024
      const maxTextChars = config.max_text_chars_per_file
      const allowedExt = new Set(config.allowed_extensions)

      // 数量校验（使用 setState 回调获取最新 count）
      let currentCount = 0
      let existingTotalSize = 0
      setPendingFiles((prev) => {
        currentCount = prev.length
        existingTotalSize = prev.reduce((s, f) => s + f.size, 0)
        return prev
      })

      if (currentCount + rawFiles.length > config.max_files_per_message) {
        onError(`最多上传 ${config.max_files_per_message} 个文件`)
        return
      }

      for (const rawFile of rawFiles) {
        if(current!==generation.current)return
        const namedFile = ensureFilename(rawFile)
        const ext = "." + (namedFile.name.split(".").pop()?.toLowerCase() || "")

        if (!allowedExt.has(ext)) {
          onError(`不支持的文件类型: ${namedFile.name}`)
          continue
        }
        if (namedFile.size > maxBytes) {
          onError(`文件过大: ${namedFile.name} (上限 ${config.max_file_size_mb}MB)`)
          continue
        }
        if (TEXT_LIKE_EXTENSIONS.has(ext)) {
          try {
            const text = await namedFile.text()
            if(current!==generation.current)return
            if (text.length > maxTextChars) {
              onError(
                `文本过长: ${namedFile.name} (单文件不超过 ${maxTextChars.toLocaleString()} 字符)`,
              )
              continue
            }
          } catch {
            if(current!==generation.current)return
            onError(`无法读取文本内容: ${namedFile.name}`)
            continue
          }
        }
        if(pendingRef.current.length>=config.max_files_per_message){onError(`最多上传 ${config.max_files_per_message} 个文件`);return}
        existingTotalSize=pendingRef.current.reduce((sum,file)=>sum+file.size,0)
        if (existingTotalSize + namedFile.size > maxTotalBytes) {
          onError(`附件总大小超过 ${config.max_total_size_mb}MB`)
          continue
        }
        existingTotalSize += namedFile.size

        const id = `file-${++idCounter.current}`
        const isImage = isImageFile(namedFile)
        const previewUrl = isImage ? URL.createObjectURL(namedFile) : null

        const pendingFile: PendingFile = {
          id,
          name: namedFile.name,
          size: namedFile.size,
          type: namedFile.type,
          previewUrl,
          status: "processing",
          file: namedFile,
        }

        setPendingFiles((prev) => [...prev, pendingFile])

        // fire-and-forget: 每个文件独立处理+上传
        void processAndUpload(namedFile, id, namedFile.name)
      }
    },
    [getConfig, processAndUpload,onError],
  )

  /** 移除文件 */
  const removeFile = useCallback((id: string) => {
    controllers.current.get(id)?.abort();controllers.current.delete(id)
    setPendingFiles((prev) => {
      const file = prev.find((f) => f.id === id)
      if (file?.previewUrl) URL.revokeObjectURL(file.previewUrl)
      return prev.filter((f) => f.id !== id)
    })
  }, [])

  /** 清空所有文件 */
  const clearFiles = useCallback(() => {
    generation.current++;for(const controller of controllers.current.values())controller.abort();controllers.current.clear()
    setPendingFiles((prev) => {
      prev.forEach((f) => {
        if (f.previewUrl) URL.revokeObjectURL(f.previewUrl)
      })
      return []
    })
  }, [])

  useEffect(()=>{configRef.current=null;clearFiles();return clearFiles},[scope,clearFiles])

  /** 获取已上传文件的元数据（同步） */
  const getUploadedFiles = useCallback((): FileInMessage[] => {
    return pendingFiles
      .filter((f) => f.status === "uploaded" && f.uploadInfo)
      .map((f) => ({
        file_id: f.uploadInfo!.file_id,
        filename: f.uploadInfo!.filename,
        size: f.uploadInfo!.size,
        path: f.uploadInfo!.path,
        virtual_path: f.uploadInfo!.virtual_path,
        extension: f.uploadInfo!.extension,
        is_current_turn_upload: f.uploadInfo!.is_current_turn_upload,
        is_file_id_consumed: f.uploadInfo!.is_file_id_consumed,
        status: "uploaded" as const,
      }))
  }, [pendingFiles])

  /** 触发文件选择器 */
  const openFilePicker = useCallback(() => {
    fileInputRef.current?.click()
  }, [])

  const isProcessing = pendingFiles.some((f) => f.status === "processing")
  const hasFiles = pendingFiles.length > 0
  const allReady = pendingFiles.length > 0 && pendingFiles.every((f) => f.status === "uploaded")

  return {
    pendingFiles,
    isProcessing,
    hasFiles,
    allReady,
    fileInputRef,
    addFiles,
    removeFile,
    clearFiles,
    getUploadedFiles,
    openFilePicker,
    getAcceptString,
  }
}
