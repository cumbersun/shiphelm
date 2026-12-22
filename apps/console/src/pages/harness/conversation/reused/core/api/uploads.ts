// ── 类型 ─────────────────────────────────────────────────

export interface UploadedFileInfo {
  file_id: string
  filename: string
  size: number
  path: string
  virtual_path: string
  extension: string
  is_current_turn_upload: boolean
  is_file_id_consumed: boolean
}

export interface UploadedFileId {
  file_id: string
  /** 兼容过渡期旧响应；新响应统一使用 filename。 */
  file_name?: string
  filename?: string
  size?: number
  path?: string
  virtual_path?: string
  extension?: string | null
  is_current_turn_upload?: boolean
  is_file_id_consumed?: boolean
}

export interface UploadResponse {
  /** 服务端持久化后的附件对象；run/stream 时原样放入 additional_kwargs.files。 */
  file_ids: UploadedFileId[]
  /** 当前契约固定返回空数组，保留字段仅为兼容旧响应结构。 */
  files: UploadedFileInfo[]
}

export interface UploadsConfig {
  allowed_extensions: string[]
  max_file_size_mb: number
  max_total_size_mb: number
  max_files_per_message: number
  max_text_chars_per_file: number
}


export interface UploadsClient { fetchConfig:()=>Promise<UploadsConfig>; upload:(files:File[],signal:AbortSignal)=>Promise<UploadResponse> }

export interface UploadContent {content:string;encoding:'text'|'base64';size:number;truncated:boolean}
