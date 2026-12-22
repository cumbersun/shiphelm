import { useCallback, useEffect, useRef, useState } from 'react';
import { IconCheck } from '@/ui/icons';
import { copyText } from '@/utils/clipboard';
import { staticMessage } from '@/utils/antdStatic';

type MessageCopyButtonProps = {
    /** 复制的是原始文本（markdown 源码），不是渲染后的 HTML——与旧 orchestrator 链路对齐。 */
    text: string;
    className?: string;
};

function CopyIcon() {
    return (
        <svg
            data-message-copy-icon
            aria-hidden="true"
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            className="size-4"
        >
            <path d="M10.6672 4.73332C10.8263 4.73332 10.9791 4.79658 11.0916 4.9091C11.2042 5.02162 11.2674 5.17445 11.2674 5.33358V13.3336C11.2674 13.6649 10.9985 13.9338 10.6672 13.9338H2.66715C2.33578 13.9338 2.06689 13.6649 2.06689 13.3336V5.33358C2.0669 5.00221 2.33579 4.73332 2.66715 4.73332H10.6672ZM3.26742 12.7333H10.0669V5.93384H3.26742V12.7333ZM13.3338 2.06665C13.493 2.06665 13.6458 2.12991 13.7583 2.24243C13.8708 2.35495 13.9341 2.50778 13.9341 2.66691V10.6669H12.7336V3.26717H5.33382V2.06665H13.3338Z" fill="currentColor" />
        </svg>
    );
}

/**
 * T62.4：limen 消息气泡的复制按钮，移植自旧 orchestrator 链路 AgentMessageItem.tsx 的
 * hover-only 交互（含 copied 成功态）。做成独立组件而不是内联在 LimenAgentOverlay 里，
 * 是因为 user/assistant 两处气泡都要用，且每处都要有各自独立的“已复制”状态。
 *
 * 调用方负责：
 * - 空文本/纯空白不渲染（本组件内部也兜底判断一次，双重保险）；
 * - 流式中不渲染——按钮出现在半截内容上容易造成“复制到一半”的误用；
 * - 父容器要带 `group/message`，配合本组件的 `group-hover/message:opacity-100` 实现
 *   hover 才显现。
 */
export function MessageCopyButton({ text, className }: MessageCopyButtonProps) {
    const [copied, setCopied] = useState(false);
    const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

    useEffect(() => () => {
        if (timerRef.current !== null) clearTimeout(timerRef.current);
    }, []);

    const handleCopy = useCallback(async () => {
        const ok = await copyText(text);
        if (ok) {
            if (timerRef.current !== null) clearTimeout(timerRef.current);
            setCopied(true);
            timerRef.current = setTimeout(() => {
                setCopied(false);
                timerRef.current = null;
            }, 1200);
            staticMessage.success('已复制消息内容');
            return;
        }
        staticMessage.error('复制失败，请稍后重试');
    }, [text]);

    if (!text.trim()) return null;

    return (
        <button
            type="button"
            onClick={() => void handleCopy()}
            title={copied ? '已复制' : '复制消息'}
            aria-label={copied ? '已复制' : '复制消息'}
            className={[
                'absolute inline-flex h-5 w-5 items-center justify-center rounded-md text-[12px] text-[var(--app-text-muted)] opacity-0 transition-[opacity,background-color,color] hover:bg-[var(--app-bg)] hover:text-[var(--app-text)] hover:opacity-100 group-hover/message:opacity-100 group-focus-within/message:opacity-100 focus-visible:opacity-100 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--app-accent)]',
                copied ? 'text-[var(--app-success,#12b76a)] opacity-100' : '',
                className ?? '',
            ]
                .filter(Boolean)
                .join(' ')}
        >
            {copied ? <IconCheck size={12} stroke={2} aria-hidden /> : <CopyIcon />}
        </button>
    );
}
