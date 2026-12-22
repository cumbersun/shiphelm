import type { AgentUserMention } from '@/api/codriveAgentTypes';
import type { FileInMessage } from '@/hooks/useLimenThreadStream';
import { formatAttachmentsBlock, formatUploadedFilesBlock } from '@/utils/limenAttachments';
import { formatMentionsBlock } from '@/utils/limenMentions';
import {
    buildContextEnvelope,
    formatContextBlock,
    type BuildContextEnvelopeInput,
} from '@/utils/pageContext';

export type BuildLimenAgentSubmitTextInput = {
    text: string;
    mentions?: AgentUserMention[];
    files?: FileInMessage[];
    /** 为 false 时不附带 page_context（对等 Overlay 的 contextDetached）。 */
    includeContext?: boolean;
    context?: BuildContextEnvelopeInput;
    /** 动态区 @Abee 整页动态快照（activity_page_context）。 */
    activityPageContextBlock?: string;
    /** 动态区 @Abee 线程上下文块（activity_thread_context）。 */
    activityThreadContextBlock?: string;
    /** 动态区 @Abee 上下文使用规则（activity_context_rules）。 */
    activityContextRulesBlock?: string;
};

/**
 * 组装发给 limen 的最终用户消息文本（page_context + 正文 + mentions + attachments + uploaded_files）。
 * Overlay 与动态区 @Abee 共用，避免两套拼装漂移。
 */
export function buildLimenAgentSubmitText(input: BuildLimenAgentSubmitTextInput): string {
    const trimmed = input.text.trim();
    const files = input.files ?? [];
    if (!trimmed && files.length === 0) return '';

    const contextBlocks = [
        input.includeContext !== false && input.context
            ? formatContextBlock(buildContextEnvelope(input.context))
            : '',
        input.activityPageContextBlock?.trim() ?? '',
        input.activityThreadContextBlock?.trim() ?? '',
        input.activityContextRulesBlock?.trim() ?? '',
    ].filter(Boolean);
    const withContext = contextBlocks.length
        ? `${contextBlocks.join('\n')}${trimmed ? `\n${trimmed}` : ''}`
        : trimmed;

    return `${withContext}${formatMentionsBlock(input.mentions ?? [])}${formatAttachmentsBlock(files)}${formatUploadedFilesBlock(files)}`;
}
