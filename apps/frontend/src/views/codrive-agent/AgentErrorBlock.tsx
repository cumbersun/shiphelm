/** 用户错误块：仅展示可执行的友好文案，诊断码保留在状态与遥测中。 */
import { AgentMessageText } from './AgentMessageText';
import { AGENT_BRAND_TITLE } from './constants/agentCopy';

export type AgentErrorBlockProps = {
    text: string;
    /** T117：折叠的原始错误详情——排查用，不吓用户。缺省（undefined/空串）时不渲染
     * 折叠区，既有调用方（如图片理解工具失败提示）行为不变。 */
    detail?: string;
};

export function AgentErrorBlock({ text, detail }: AgentErrorBlockProps) {
    return (
        <div
            data-block="error"
            role="alert"
            className="flex flex-col gap-2 rounded-xl border border-solid border-[color-mix(in_srgb,var(--app-danger,#e11d48)_35%,transparent)] bg-[color-mix(in_srgb,var(--app-danger,#e11d48)_8%,var(--app-surface-alt))] px-3.5 py-2.5"
        >
            <div className="flex flex-wrap items-center gap-1.5 text-[11px] font-semibold text-[var(--app-text-muted)]">
                <span>{AGENT_BRAND_TITLE}</span>
                <span className="rounded bg-[color-mix(in_srgb,var(--app-danger,#e11d48)_12%,transparent)] px-1.5 py-0.5 text-[10px] text-[var(--app-danger,#e11d48)]">
                    错误
                </span>
            </div>
            <AgentMessageText text={text || '请求处理失败，请稍后重试'} />
            {detail && (
                <details className="text-[11px] text-[var(--app-text-muted)]">
                    <summary className="cursor-pointer select-none">查看详情</summary>
                    <div className="mt-1 whitespace-pre-wrap break-words rounded-md bg-[var(--app-surface)] px-2 py-1.5 font-mono text-[11px]">
                        {detail}
                    </div>
                </details>
            )}
        </div>
    );
}
