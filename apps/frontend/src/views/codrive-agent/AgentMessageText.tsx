import { useMemo, useState, type ComponentProps } from 'react';
import { Button, Modal } from '@gate/gate-ui';
import { Link } from 'react-router-dom';
import { Streamdown, type ExtraProps } from 'streamdown';
import { AGENT_LONG_TEXT_COLLAPSE_CHARS } from './constants/agentCopy';
import { AgentTableCopyIcon, AgentTableDownloadIcon } from './agentTableControlIcons';
import {
    isAgentMarkdownExternalHref,
    resolveAgentMarkdownInternalHref,
} from './navigation/resolveAgentMarkdownLink';

type AgentMessageTextProps = {
    text: string;
    /** 流式中时启用 streamdown streaming mode，不展示额外 caret */
    streaming?: boolean;
    collapseAt?: number;
    variant?: 'default' | 'limenPlain';
};

type AgentMarkdownLinkProps = ComponentProps<'a'> & ExtraProps;

function AgentMarkdownLink({
    children,
    className,
    href,
}: AgentMarkdownLinkProps) {
    const [confirmOpen, setConfirmOpen] = useState(false);
    const internalHref = resolveAgentMarkdownInternalHref(href);
    const linkClassName = [
        'font-medium text-[var(--app-accent)] underline',
        className,
    ]
        .filter(Boolean)
        .join(' ');

    if (internalHref) {
        return (
            <Link
                className={linkClassName}
                data-agent-internal-link="true"
                data-streamdown="link"
                to={internalHref}
            >
                {children}
            </Link>
        );
    }

    if (!isAgentMarkdownExternalHref(href)) {
        return <span className={className}>{children}</span>;
    }

    return (
        <>
            <a
                className={linkClassName}
                data-streamdown="link"
                href={href}
                onClick={(event) => {
                    event.preventDefault();
                    setConfirmOpen(true);
                }}
                rel="noreferrer"
                target="_blank"
            >
                {children}
            </a>
            {confirmOpen ? (
                <Modal
                    opened
                    onClose={() => setConfirmOpen(false)}
                    classNames={{ root: 'agent-companion-portal' }}
                    title="即将打开外部链接"
                    type="sm"
                    zIndex={2100}
                >
                    <p className="m-0 break-all text-[14px] leading-6 text-[var(--color-text-text-primary,var(--app-text))]">{href}</p>
                    <Modal.Footer className="flex justify-end gap-2">
                        <Button type="secondary" h={32} radius={99} onClick={() => setConfirmOpen(false)}>取消</Button>
                        <Button type="primary" h={32} radius={99} onClick={() => { setConfirmOpen(false); window.open(href, '_blank', 'noreferrer'); }}>继续访问</Button>
                    </Modal.Footer>
                </Modal>
            ) : null}
        </>
    );
}

/**
 * 消息正文：assistant 正文走 streamdown；非流式长文默认展开，可手动收起。
 */
export function AgentMessageText({
    text,
    streaming = false,
    collapseAt = AGENT_LONG_TEXT_COLLAPSE_CHARS,
    variant = 'default',
}: AgentMessageTextProps) {
    const needsCollapse = !streaming && text.length > collapseAt;
    const [expanded, setExpanded] = useState(true);
    const collapsed = needsCollapse && !expanded;
    const containerClassName = useMemo(
        () =>
            [
                variant === 'limenPlain'
                    ? 'agent-markdown agent-markdown-chat agent-codrive-response [overflow-wrap:anywhere] text-[14px] leading-[1.3] text-[var(--agent-message-primary-text)]'
                    : 'agent-markdown agent-markdown-chat agent-codrive-response text-[13px] leading-relaxed text-[var(--app-text)]',
                collapsed ? 'max-h-[220px] overflow-hidden' : '',
            ]
                .filter(Boolean)
                .join(' '),
        [collapsed, variant],
    );

    return (
        <div>
            <Streamdown
                className={containerClassName}
                mode={streaming ? 'streaming' : 'static'}
                isAnimating={streaming}
                controls={{ table: { fullscreen: false } }}
                // 表格工具条的复制 / 下载换成设计稿图标（Figma 6152-282869 / 6152-282870）
                icons={{ CopyIcon: AgentTableCopyIcon, DownloadIcon: AgentTableDownloadIcon }}
                components={{ a: AgentMarkdownLink }}
            >
                {text}
            </Streamdown>
            {needsCollapse && (
                <button
                    type="button"
                    onClick={() => setExpanded((v) => !v)}
                    className="mt-1 border-0 bg-transparent p-0 text-[12px] font-medium text-[var(--color-link-default,#0068ff)] hover:underline"
                >
                    {expanded ? '收起' : '展开全文'}
                </button>
            )}
        </div>
    );
}
