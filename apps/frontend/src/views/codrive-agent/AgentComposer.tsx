import {
    useCallback,
    useEffect,
    useRef,
    useState,
    type ChangeEvent,
    type ClipboardEvent,
    type DragEvent,
    type KeyboardEvent,
    type ReactNode,
} from 'react';
import { Input } from 'antd';
import { Avatar, InlineLoading } from '@gate/gate-ui';
import type {
    AgentPendingWorkflowSummary,
    AgentUserMention,
} from '@/api/codriveAgentTypes';
import {
    AGENT_COMPOSER_PLACEHOLDER,
    AGENT_ENTER_SEND_TIP,
} from './constants/agentCopy';
import type { AgentUiState } from './store/agentSessionStore';
import { extractFilesFromClipboard } from '@/utils/extractFilesFromClipboard';

type AgentComposerProps = {
    draft: string;
    mentions: AgentUserMention[];
    onDraftChange: (value: string, mentions: AgentUserMention[]) => void;
    onSend: (text: string, mentions: AgentUserMention[]) => void;
    uiState: AgentUiState;
    /** 与 lastSent 相同则禁用发送（非排队） */
    lastSentText: string | null;
    /** running 时停止本轮 stream */
    onStop?: () => void;
    mentionQuery?: string | null;
    mentionCandidates?: AgentMentionCandidate[];
    isFetchingMentions?: boolean;
    onMentionQueryChange?: (query: string | null) => void;
    pendingWorkflow?: AgentPendingWorkflowSummary | null;
    /** 输入框顶部的附件预览区；有附件时独占一行展示。 */
    attachmentPreview?: ReactNode;
    /** 输入框底部左侧操作区；由调用方复用现有上传等行为。 */
    leadingAction?: ReactNode;
    /**
     * T107：剪贴板里粘贴的是文件（截图工具截图/Finder 复制的文件）时触发，调用方负责真正的
     * 上传（复用现有 addFiles 校验+chip 展示）。不传这个 prop 时组件行为与之前完全一致——
     * 纯文本粘贴永远走原生行为，不受这个 prop 存在与否影响。
     */
    onPasteFiles?: (files: File[]) => void;
    /** 将拖入输入区的文件交给现有附件上传链路。 */
    onDropFiles?: (files: File[]) => void;
    /** 挂载后自动聚焦输入框（如动态区切到 Abee 模式）。 */
    autoFocus?: boolean;
};

export type AgentMentionCandidate = {
    id: string;
    userKey: string;
    username: string;
    avatarUrl?: string;
    department?: string;
};

/** 仅在光标紧邻 @查询词时打开候选，支持中文名、账号和连字符。 */
export function detectAgentMentionQuery(
    value: string,
    selectionStart: number,
): string | null {
    const before = value.slice(0, selectionStart);
    const match = /(?:^|[^a-zA-Z0-9_])@([\w-]*)$/.exec(before);
    return match ? match[1] : null;
}

export function agentMentionDisplayToken(label: string): string {
    return `@${label}`;
}

/**
 * Composer：running 时仍可输入草稿，但不能发送；同时可停止当前 stream
 */
export function AgentComposer({
    draft,
    mentions,
    onDraftChange,
    onSend,
    uiState,
    lastSentText,
    onStop,
    mentionQuery = null,
    mentionCandidates = [],
    isFetchingMentions = false,
    onMentionQueryChange = () => undefined,
    pendingWorkflow = null,
    attachmentPreview = null,
    leadingAction = null,
    onPasteFiles,
    onDropFiles,
    autoFocus = false,
}: AgentComposerProps) {
    const fileDragDepthRef = useRef(0);
    const [isDraggingFiles, setIsDraggingFiles] = useState(false);
    const cursorPosRef = useRef(draft.length);
    const textAreaRef = useRef<HTMLTextAreaElement | null>(null);
    const prevDraftRef = useRef(draft);
    const [mentionedUsers, setMentionedUsers] = useState<AgentMentionCandidate[]>(
        () =>
            mentions.map((mention) => ({
                id: mention.id,
                userKey: mention.user_key,
                username: mention.label,
            })),
    );
    const [activeMentionIndex, setActiveMentionIndex] = useState(0);
    const trimmed = draft.trim();
    const running = uiState === 'running';
    const isDuplicate =
        lastSentText !== null &&
        trimmed.length > 0 &&
        trimmed === lastSentText;
    const canSend = !running && trimmed.length > 0 && !isDuplicate;

    useEffect(() => {
        if (running || !onDropFiles) {
            fileDragDepthRef.current = 0;
            setIsDraggingFiles(false);
        }
    }, [running, onDropFiles]);

    useEffect(() => {
        if (!draft && prevDraftRef.current) setMentionedUsers([]);
        prevDraftRef.current = draft;
    }, [draft]);

    useEffect(() => {
        if (!autoFocus) return;
        const node = textAreaRef.current;
        if (!node) return;
        node.focus();
        const end = node.value.length;
        node.setSelectionRange(end, end);
    }, [autoFocus]);

    useEffect(() => {
        setMentionedUsers(
            mentions.map((mention) => ({
                id: mention.id,
                userKey: mention.user_key,
                username: mention.label,
            })),
        );
    }, [mentions]);

    const submit = useCallback(() => {
        if (!canSend) return;
        onSend(trimmed, mentions);
    }, [canSend, mentions, onSend, trimmed]);

    const syncMentionQuery = useCallback(
        (value: string, selectionStart: number) => {
            cursorPosRef.current = selectionStart;
            const query = detectAgentMentionQuery(value, selectionStart);
            onMentionQueryChange(query);
            if (query !== null) setActiveMentionIndex(0);
        },
        [onMentionQueryChange],
    );

    const handleChange = (event: ChangeEvent<HTMLTextAreaElement>) => {
        const value = event.target.value;
        const selectionStart = event.target.selectionStart ?? value.length;
        syncMentionQuery(value, selectionStart);
        const filtered = mentionedUsers.filter((user) =>
            value.includes(`@${user.userKey}`),
        );
        if (filtered.length !== mentionedUsers.length) {
            setMentionedUsers(filtered);
        }
        onDraftChange(
            value,
            filtered.map((user) => ({
                type: 'user' as const,
                id: user.id,
                user_key: user.userKey,
                label: user.username,
            })),
        );
    };

    const insertMention = (user: AgentMentionCandidate) => {
        const selectionStart = cursorPosRef.current;
        const textBefore = draft.slice(0, selectionStart);
        const textAfter = draft.slice(selectionStart);
        const query = mentionQuery ?? '';
        const atPosition = selectionStart - query.length - 1;
        const nextDraft =
            textBefore.slice(0, atPosition) +
            `@${user.userKey} ` +
            textAfter;
        const alreadyMentioned = mentionedUsers.some(
            (item) => item.id === user.id,
        );
        const nextUsers = alreadyMentioned
            ? mentionedUsers
            : [...mentionedUsers, user];
        setMentionedUsers(nextUsers);
        onMentionQueryChange(null);
        onDraftChange(
            nextDraft,
            nextUsers.map((item) => ({
                type: 'user' as const,
                id: item.id,
                user_key: item.userKey,
                label: item.username,
            })),
        );
    };

    const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
        if (e.nativeEvent.isComposing) return;
        if (mentionQuery !== null) {
            if (e.key === 'Escape') {
                e.preventDefault();
                onMentionQueryChange(null);
                return;
            }
            if (mentionCandidates.length > 0 && e.key === 'ArrowDown') {
                e.preventDefault();
                setActiveMentionIndex(
                    (index) => (index + 1) % mentionCandidates.length,
                );
                return;
            }
            if (mentionCandidates.length > 0 && e.key === 'ArrowUp') {
                e.preventDefault();
                setActiveMentionIndex(
                    (index) =>
                        (index - 1 + mentionCandidates.length) %
                        mentionCandidates.length,
                );
                return;
            }
            if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault();
                const candidate = mentionCandidates[activeMentionIndex];
                if (candidate) insertMention(candidate);
                return;
            }
        }
        if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
            e.preventDefault();
            submit();
        }
    };

    // T107：粘贴的剪贴板内容里如果带文件（截图工具截图/Finder 复制文件），等同一次上传；
    // 只有纯文本粘贴时才放行走原生行为，不能影响正常打字粘贴文字。
    const onPaste = (event: ClipboardEvent<HTMLTextAreaElement>) => {
        if (!onPasteFiles) return;
        const files = extractFilesFromClipboard(event.clipboardData);
        if (files.length === 0) return;
        event.preventDefault();
        onPasteFiles(files);
    };

    const isFileDrag = (event: DragEvent<HTMLDivElement>) =>
        event.dataTransfer.types.includes('Files');

    const onDragEnter = (event: DragEvent<HTMLDivElement>) => {
        if (!onDropFiles || !isFileDrag(event)) return;
        event.preventDefault();
        event.stopPropagation();
        fileDragDepthRef.current += 1;
        if (!running) setIsDraggingFiles(true);
    };

    const onDragOver = (event: DragEvent<HTMLDivElement>) => {
        if (!onDropFiles || !isFileDrag(event)) return;
        event.preventDefault();
        event.stopPropagation();
        event.dataTransfer.dropEffect = running ? 'none' : 'copy';
    };

    const onDragLeave = (event: DragEvent<HTMLDivElement>) => {
        if (!onDropFiles || fileDragDepthRef.current === 0) return;
        event.preventDefault();
        event.stopPropagation();
        fileDragDepthRef.current = Math.max(0, fileDragDepthRef.current - 1);
        if (fileDragDepthRef.current === 0) setIsDraggingFiles(false);
    };

    const onDrop = (event: DragEvent<HTMLDivElement>) => {
        if (!onDropFiles || !isFileDrag(event)) return;
        event.preventDefault();
        event.stopPropagation();
        fileDragDepthRef.current = 0;
        setIsDraggingFiles(false);
        const files = Array.from(event.dataTransfer.files);
        if (!running && files.length > 0) onDropFiles(files);
    };

    return (
        <div className="flex flex-none flex-col gap-1.5 px-4 pb-4">
            {pendingWorkflow && (
                <div
                    role="status"
                    className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface-alt)] px-3 py-2 text-[11px] leading-4 text-[var(--app-text-muted)]"
                >
                    <span className="font-semibold text-[var(--app-text)]">
                        未完成：{pendingWorkflow.summary}
                    </span>
                    <span className="ml-1.5">等待：{pendingWorkflow.awaiting}</span>
                </div>
            )}
            <div
                data-agent-composer-surface="true"
                onDragEnter={onDragEnter}
                onDragOver={onDragOver}
                onDragLeave={onDragLeave}
                onDrop={onDrop}
                className="relative rounded-lg border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] p-2 transition-colors focus-within:border-[var(--color-text-text-primary,var(--app-text))]"
            >
                {isDraggingFiles && (
                    <div
                        role="status"
                        className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center rounded-lg border border-dashed border-[var(--color-text-text-primary,var(--app-text))] bg-[var(--color-bg-primary,var(--app-surface))] text-[var(--color-text-text-primary,var(--app-text))]"
                    >
                        松开以上传文件
                    </div>
                )}
                {mentionQuery !== null && (
                    <div className="absolute bottom-full left-0 z-50 mb-1 w-64 overflow-hidden rounded-lg border border-solid border-[var(--app-border)] bg-[var(--app-surface)] shadow-lg">
                        {isFetchingMentions && mentionCandidates.length === 0 ? (
                            <div className="flex items-center justify-center py-3">
                                <InlineLoading size={16} />
                            </div>
                        ) : mentionCandidates.length === 0 ? (
                            <div className="px-3 py-2 text-[12px] text-[var(--app-text-muted)]">
                                    {mentionQuery
                                        ? '未找到匹配用户'
                                        : '输入用户名搜索...'}
                            </div>
                        ) : (
                            <ul className="my-0 max-h-48 overflow-y-auto px-0 py-1">
                                {mentionCandidates.map((user, index) => (
                                    <li
                                        key={user.id}
                                        className={`flex cursor-pointer items-center gap-2 px-3 py-1.5 text-[13px] ${
                                            index === activeMentionIndex
                                                ? 'bg-[var(--app-accent-soft)] text-[var(--app-accent)]'
                                                : 'text-[var(--app-text)] hover:bg-[var(--app-surface-alt)]'
                                        }`}
                                        onMouseDown={(event) => {
                                            event.preventDefault();
                                            insertMention(user);
                                        }}
                                        onMouseEnter={() =>
                                            setActiveMentionIndex(index)
                                        }
                                    >
                                        <Avatar
                                            size={24}
                                            src={user.avatarUrl || null}
                                            rounded
                                            className="shrink-0 justify-center !text-[10px] !font-semibold"
                                            style={
                                                !user.avatarUrl
                                                    ? {
                                                          background:
                                                              'var(--app-accent-soft)',
                                                          color: 'var(--app-accent)',
                                                      }
                                                    : undefined
                                            }
                                        >
                                            {!user.avatarUrl &&
                                                user.username.slice(0, 2)}
                                        </Avatar>
                                        <span className="min-w-0 flex-1 truncate">
                                            {user.username}
                                        </span>
                                        <span className="shrink-0 text-[11px] text-[var(--app-text-muted)]">
                                            {user.userKey}
                                        </span>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </div>
                )}
                {attachmentPreview && (
                    <div
                        data-agent-composer-attachments="true"
                        className="mb-2 flex min-w-0 gap-2 overflow-x-auto"
                    >
                        {attachmentPreview}
                    </div>
                )}
                <Input.TextArea
                    ref={(instance) => {
                        textAreaRef.current = instance?.resizableTextArea?.textArea ?? null;
                    }}
                    value={draft}
                    onChange={handleChange}
                    onKeyDown={onKeyDown}
                    onPaste={onPaste}
                    autoFocus={autoFocus}
                    placeholder={
                        running
                            ? '当前任务执行中，可继续输入，待结束后手动发送…'
                            : AGENT_COMPOSER_PLACEHOLDER
                    }
                    autoSize={{ minRows: 1, maxRows: 4 }}
                    size="small"
                    aria-label="消息输入"
                    className="!min-h-[21px] !border-0 !bg-transparent !p-0 !text-[14px] !font-normal !leading-[1.5] !text-[var(--app-text)] !shadow-none placeholder:!text-[var(--agent-composer-secondary-text)] focus:!border-0 focus:!shadow-none"
                />
                <div
                    data-agent-composer-actions="true"
                    className="mt-1 flex h-8 min-w-0 items-center justify-between gap-2"
                >
                    <div className="flex min-w-0 flex-1 items-center gap-2">
                        {leadingAction}
                    </div>
                    {running && onStop && (
                        <button
                            type="button"
                            onClick={onStop}
                            title="停止当前回复"
                            aria-label="停止当前回复"
                            className="flex h-8 w-8 flex-none items-center justify-center rounded-[99px] bg-[var(--agent-composer-stop-bg)] text-[var(--agent-composer-send-fg)] transition-[transform,opacity] hover:opacity-90 active:scale-[0.96]"
                        >
                            <svg
                                width="32"
                                height="32"
                                viewBox="0 0 32 32"
                                fill="none"
                                aria-hidden
                            >
                                <rect
                                    x="11.2002"
                                    y="11.2"
                                    width="9.6"
                                    height="9.6"
                                    rx="1.33333"
                                    fill="currentColor"
                                />
                            </svg>
                        </button>
                    )}
                    {!running && (
                        <div className="group relative flex-none">
                            <div
                                className="pointer-events-none absolute bottom-[calc(100%+8px)] right-0 z-[2] whitespace-nowrap rounded-lg border border-solid border-[var(--app-border)] bg-[var(--app-surface)] px-2.5 py-1 text-[10.5px] text-[var(--app-text-muted)] opacity-0 shadow-md transition-opacity group-hover:opacity-100 group-focus-within:opacity-100"
                                aria-hidden
                            >
                                <kbd className="rounded border border-solid border-[var(--app-border)] px-1 py-0.5 font-mono text-[10px]">
                                    Enter
                                </kbd>{' '}
                                {AGENT_ENTER_SEND_TIP.replace('Enter ', '')}
                            </div>
                            <button
                                type="button"
                                onClick={submit}
                                disabled={!canSend}
                                aria-label="发送"
                                className="flex h-8 w-8 items-center justify-center rounded-[99px] bg-[var(--agent-composer-send-bg)] text-[var(--agent-composer-send-fg)] transition-[transform,opacity] enabled:hover:opacity-90 enabled:active:scale-[0.96] disabled:cursor-not-allowed disabled:bg-[var(--agent-composer-send-disabled-bg)] disabled:text-[var(--agent-composer-send-disabled-fg)] disabled:opacity-100"
                            >
                                <svg
                                    width="32"
                                    height="32"
                                    viewBox="0 0 32 32"
                                    fill="none"
                                    aria-hidden
                                >
                                    <path
                                        d="M15.9999 10.0664C16.159 10.0664 16.3119 10.1297 16.4244 10.2422L20.4244 14.2422L19.5754 15.0911L16.6002 12.1159V21.6667H15.3997V12.1159L12.4244 15.0911L11.5754 14.2422L15.5754 10.2422L15.6197 10.2025C15.7265 10.115 15.8607 10.0664 15.9999 10.0664Z"
                                        fill="currentColor"
                                    />
                                </svg>
                            </button>
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}
