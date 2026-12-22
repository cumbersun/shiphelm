import { MessageSquareText } from 'lucide-react';
import { AGENT_BRAND_TITLE } from './constants/agentCopy';

type AgentEmptyConversationProps = {
    displayName?: string | null;
    variant?: 'default' | 'v5';
};

function AgentAiTabIcon() {
    return (
        <svg
            aria-hidden="true"
            className="size-8"
            width="32"
            height="32"
            viewBox="0 0 32 32"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
        >
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M21.3478 25.7859H17.2717L15.7785 21.7397H7.45512L5.96191 25.7859H2.08691L9.43474 6.26822H13.9986L21.3478 25.7859ZM11.0421 12.0658L8.57469 18.7533H14.6589L12.1902 12.0658L11.6168 10.0563L11.0421 12.0658Z"
                fill="#070808"
            />
            <path d="M27.0693 25.7804H23.394V15.7356H27.0693V25.7804Z" fill="#070808" />
            <path
                d="M25.091 4.87012C25.5135 4.87056 25.8859 5.14094 26.019 5.53724L26.8424 7.98968L29.3138 8.80762C30.1127 9.07205 30.1127 10.387 29.3138 10.6514L26.8424 11.4693L26.019 13.9217C25.8859 14.318 25.5135 14.5857 25.091 14.5862C24.668 14.5862 24.2934 14.3157 24.1603 13.919L23.3383 11.4666L20.8654 10.6486C20.4689 10.519 20.1972 10.1459 20.197 9.72881C20.197 9.31151 20.4661 8.93987 20.8654 8.80762L23.3383 7.98968L24.1603 5.53724C24.2934 5.14062 24.668 4.87012 25.091 4.87012Z"
                fill="#070808"
            />
        </svg>
    );
}

export function AgentEmptyConversation({
    displayName,
    variant = 'default',
}: AgentEmptyConversationProps) {
    const name = displayName?.trim() ?? '';
    const isV5 = variant === 'v5';

    return (
        <div
            data-agent-empty-conversation
            className="flex min-h-[180px] flex-1 flex-col items-center justify-center px-6 py-10 text-center"
        >
            <div
                className={[
                    'flex items-center justify-center',
                    isV5
                        ? 'h-[72px] w-[72px] rounded-2xl bg-[var(--color-cmpt-bluefunct-bg)]'
                        : 'h-12 w-12 rounded-2xl bg-[var(--app-accent-soft)] text-[var(--app-accent)]',
                ].join(' ')}
            >
                {isV5 ? (
                    <AgentAiTabIcon />
                ) : (
                    <MessageSquareText size={23} strokeWidth={1.7} aria-hidden />
                )}
            </div>
            <h2
                className={[
                    'mb-0 mt-4',
                    isV5
                        ? 'max-w-[414px] font-tag text-[16px] font-semibold leading-[130%] text-[var(--color-text-text-primary)]'
                        : 'text-[14px] font-semibold text-[var(--app-text)]',
                ].join(' ')}
            >
                {isV5 ? (
                    <>你好{name}，开始与{AGENT_BRAND_TITLE}对话</>
                ) : (
                    <>你好{name}，开始与 {AGENT_BRAND_TITLE} 对话</>
                )}
            </h2>
            <p
                className={[
                    'mb-0',
                    isV5
                        ? 'mt-2 max-w-[414px] font-tag text-[12px] font-normal leading-[130%] text-[var(--color-text-text-secondary)]'
                        : 'mt-1.5 max-w-[320px] text-[12px] leading-5 text-[var(--app-text-muted)]',
                ].join(' ')}
            >
                <span className="block">
                    描述你的查询或处理需求，我会结合当前页面协助你。
                </span>
                <span className="block">
                    比如：创建需求、查询进展、更新状态、催办等工作
                </span>
            </p>
        </div>
    );
}
