import type {
  CardDetailDocument,
  CardDetailTask,
  RequirementDocumentFile,
} from '@/types/requirementWorkflow';
import {
  canCopyArtifactDocumentContent,
  canEditArtifactTextContent,
  getArtifactPreviewKind,
  isArtifactPreviewSupported,
  type ArtifactPreviewSource,
} from '@/utils/artifactMarkdown';
import {
  getRequirementArtifactFileName,
  getRequirementArtifactMimeType,
} from '@/hooks/useRequirementArtifactContent';

type DocumentUpdateAtSource = {
  update_at?: string | number | null;
  updated_at?: string | number | null;
  updatedAt?: string | number | null;
};

export function getDocumentUpdateAt(file: DocumentUpdateAtSource) {
  return file.update_at ?? file.updated_at ?? file.updatedAt ?? null;
}

function parseDocumentUpdateDate(value: string | number | null | undefined): Date | null {
  if (value === null || value === undefined || value === '') return null;
  const rawValue = typeof value === 'string' ? value.trim() : value;
  if (rawValue === '') return null;
  let date: Date;
  if (typeof rawValue === 'number' || /^\d+$/.test(rawValue)) {
    const timestamp = Number(rawValue);
    if (!Number.isFinite(timestamp) || timestamp <= 0) return null;
    date = new Date(timestamp > 9999999999 ? timestamp : timestamp * 1000);
  } else {
    date = new Date(rawValue);
  }
  return Number.isNaN(date.getTime()) ? null : date;
}

export function formatDocumentUpdateTime(value: string | number | null | undefined): string {
  const date = parseDocumentUpdateDate(value);
  if (!date) return '';
  const pad = (item: number) => String(item).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function formatHistoryDate(value: string | number | null | undefined): string {
  const date = parseDocumentUpdateDate(value);
  if (!date) return '';
  const pad = (item: number) => String(item).padStart(2, '0');
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function isTerminalTaskStatus(status?: string) {
  return ['success', 'completed', 'done', 'failed', 'error', 'cancelled', 'stopped'].includes(
    String(status ?? '').trim().toLowerCase(),
  );
}

export function isFailedTaskStatus(status?: string) {
  return ['failed', 'error'].includes(String(status ?? '').trim().toLowerCase());
}

/** 复用旧逻辑：按 createdAt 升序，依次编号 v1 / v2 / v3。返回的 Map 仍以 task.id 为 key */
export function buildTaskExecutionVersionMap(tasks: CardDetailTask[] | undefined): Map<string, string> {
  const sorted = [...(tasks ?? [])].sort((a, b) => {
    const left = Number(a.createdAt ?? 0);
    const right = Number(b.createdAt ?? 0);
    if (left === right) return a.id.localeCompare(b.id);
    return left - right;
  });
  return new Map(sorted.map((task, index) => [task.id, `v${index + 1}`]));
}

export function canEditArtifactBody(
  file: CardDetailDocument | RequirementDocumentFile,
  isCurrentUserProducer: boolean,
): boolean {
  const artifactId = file.artifactId || (file.previewSource === 'task-result' ? file.id : '') || '';
  const documentId = file.documentId || (!artifactId ? file.id : '') || '';
  const supportsTextEditing = canEditArtifactTextContent(getRequirementArtifactFileName(file), {
    previewSource: file.previewSource ?? 'task-result',
    format: file.format,
    mimeType: getRequirementArtifactMimeType(file),
  });
  if (!supportsTextEditing) return false;
  if (typeof file.canCurrentUserEditContent === 'boolean') {
    return file.canCurrentUserEditContent;
  }
  if (!artifactId && !documentId) return false;
  return isCurrentUserProducer;
}

export function canPreviewArtifactBody(file: CardDetailDocument | RequirementDocumentFile): boolean {
  return isArtifactPreviewSupported(getRequirementArtifactFileName(file), {
    previewSource: file.previewSource ?? 'task-result',
    format: file.format,
    mimeType: getRequirementArtifactMimeType(file),
  });
}

export function canCopyArtifactBody(file: CardDetailDocument | RequirementDocumentFile): boolean {
  return canCopyArtifactDocumentContent(getRequirementArtifactFileName(file), {
    previewSource: file.previewSource ?? 'task-result',
    format: file.format,
    mimeType: getRequirementArtifactMimeType(file),
  });
}

export function getArtifactPreviewFormat(
  fileName: string,
  opts: { previewSource?: string; format?: string; mimeType?: string },
): 'markdown' | 'text' {
  const previewSource: ArtifactPreviewSource | undefined =
    opts.previewSource === 'task-result' || opts.previewSource === 'document'
      ? (opts.previewSource as ArtifactPreviewSource)
      : undefined;
  return getArtifactPreviewKind(fileName, {
    previewSource,
    format: opts.format,
    mimeType: opts.mimeType,
  }) === 'markdown'
    ? 'markdown'
    : 'text';
}

export function getDocumentProducerName(file: { producer?: { username?: string; userKey?: string } | null }): string {
  return file.producer?.username || file.producer?.userKey || '';
}

export function getDocumentOutputKey(
  file: { id?: string; documentId?: string; artifactId?: string; name: string },
  index: number,
): string {
  return file.id || file.documentId || file.artifactId || `${index}:${file.name}`;
}
