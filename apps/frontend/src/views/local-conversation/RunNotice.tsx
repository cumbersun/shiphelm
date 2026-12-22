import { useState } from 'react';
import { copyText } from '@/utils/clipboard';
import type { Run } from './session';


type FailureKind = 'balance' | 'quota' | 'model' | 'rate';
export function failureKind(text: string): FailureKind | undefined {
    if (/provider_insufficient_balance|insufficient[_ ](?:balance|credits|funds)|credit balance.{0,30}(?:low|exhausted|insufficient)|余额不足/i.test(text)) return 'balance';
    if (/provider_quota_exhausted|insufficient_quota|quota[_ ](?:exceeded|exhausted)|(?:usage|spending|monthly|weekly|daily) limit|hit your.{0,20}limit|额度.{0,10}(?:耗尽|用完|不足)/i.test(text)) return 'quota';
    if (/provider_model_unavailable|model_not_found|unsupported_model|invalid_model|(?:model|模型).{0,100}(?:not found|does not exist|not available|unavailable|not supported|no access|do not have access|不可用|不存在|无权)/i.test(text)) return 'model';
    if (/provider_rate_limited|rate[_ -]?limit|too many requests|限流|请求过于频繁|\b429\b/i.test(text)) return 'rate';
    return undefined;
}

const diagnosticStart = /^(?:API error|error[: ]|failed to|login expired|not logged in|authentication|invalid api key|oauth session expired|insufficient[_ ]|quota[_ ]|credit balance|rate[_ -]?limit|too many requests|model[_ :]|unsupported_model|invalid_model|you(?:'ve| have) (?:hit|exceeded)|usage limit|额度|余额|请求过于频繁|模型|[45]\d\d\b)/i;

export function runNotice(run: Run) {
    const code = run.status_reason_code ?? '';
    const raw = run.status_reason_message ?? '';
    if (run.status === 'completed') return undefined;
    if (run.status === 'stopped' || run.status === 'cancelled' || run.status === 'canceled') return { title: '已停止', text: '本轮执行已停止，已完成的修改不会撤销。' };
    if (run.status === 'running_unconfirmed') return { title: '执行状态待确认', text: '暂时无法确认本轮是否仍在执行。请先检查连接，避免重复发送。' };
    if (run.status !== 'failed' && run.status !== 'interrupted') return undefined;
    const kind = failureKind(code + ' ' + raw) ?? (diagnosticStart.test(run.final_text ?? '') ? failureKind(run.final_text ?? '') : undefined);
    const tool = ({ codex: 'Codex', cursor: 'Cursor', claude: 'Claude Code' } as Record<string, string>)[run.provider ?? ''] ?? '执行工具';
    if (run.provider === 'cursor' && code === 'provider_quota_exhausted' && raw.includes('Upgrade your plan to continue')) return { title: '额度或套餐受限', text: 'Cursor 可用额度不足或套餐受限，本轮未能完成。请检查 Cursor 账户用量与套餐，额度恢复或调整套餐后重新发送。' };
    if (kind === 'balance') return { title: '余额不足', text: tool + ' 账户余额或点数不足，请在对应服务中充值或检查账单后重试。' };
    if (kind === 'quota') return { title: '额度已耗尽', text: tool + ' 可用额度已耗尽，请检查对应账户的用量与套餐，等待额度恢复或调整套餐后重试。' };
    if (kind === 'rate') return { title: '请求受限', text: tool + ' 请求触发限流，请稍后重试；如持续出现，请检查对应服务的频率或并发限制。' };
    if (kind === 'model') return { title: '模型不可用', text: tool + ' 当前模型不存在、暂不可用或当前账户无权访问，请切换模型或检查模型权限后重试。' };
    if (run.provider === 'claude' && (code === 'provider_authentication_required' || /login expired|not logged in|authentication|登录|认证/i.test(raw))) return { title: '登录状态异常', text: 'Claude Code 未登录、登录已过期或凭据无效。请在本机 Claude Code 中运行 /login，或执行 claude auth login 后重试。' };
    if (run.provider === 'codex' && /provider_authentication_required|login_required|unauthorized|authentication|not logged in|login expired|invalid api key|refresh.token|token.{0,30}(?:expired|invalid)|登录|认证/i.test(code + ' ' + raw)) return { title: '登录状态异常', text: 'Codex 未登录、登录已过期或凭据无效。请在本机终端执行 codex login 后重试。' };
    if (run.provider === 'cursor' && /login_required|provider_authentication_required|unauthorized|authentication|not logged in|login expired|invalid api key|refresh.token|token.{0,30}(?:expired|invalid)|登录|认证/i.test(code + ' ' + raw)) return { title: '登录状态异常', text: 'Cursor 未登录、登录已过期或凭据无效。请在本机终端执行 cursor-agent login 后重试。' };
    if (/login_required|unauthorized|authentication|not logged in|login expired|invalid api key|refresh.token|token.{0,30}(?:expired|invalid)|登录|认证/i.test(code + ' ' + raw)) return { title: '执行失败', text: '执行工具登录状态异常，请在本机确认 CLI 已登录，再检查执行环境。' };
    if (/provider_permission_denied|permission denied|operation not permitted|access denied/i.test(code + ' ' + raw)) return { title: '访问权限不足', text: tool + ' 无法访问所需文件或资源，请检查本机文件权限及工作目录授权后重试。' };
    if (/provider_start_timeout|handshake timed out|初始化.*超时|恢复会话.*超时/i.test(code + ' ' + raw)) return { title: '启动超时', text: tool + ' 启动或恢复会话超时，请检查本地 CLI 状态后重试。' };
    if (/timeout|timed out|超时/i.test(code + ' ' + raw)) return { title: '执行超时', text: tool + ' 响应超时，请检查本机网络和服务状态后重试。' };
    if (/provider_network_error|connection refused|connection reset|network|enotfound|stream disconnected/i.test(code + ' ' + raw)) return { title: '连接失败', text: tool + ' 网络连接失败，请检查网络或代理配置后重试。' };
    if (run.status === 'interrupted' || code === 'provider_process_interrupted' || /signal: (terminated|killed)/i.test(raw)) return { title: '执行中断', text: tool + ' 执行意外中断，尚未确认本轮完成。请展开错误详情；已产生的修改可能保留，请检查后重试。' };
    return { title: '执行失败', text: tool + ' 本轮未能完成，请展开错误详情查看原因，检查本机环境后重试。' };
}

// Only suppress diagnostic blocks, preserving useful answers before a failed run.
export function isRunErrorText(run: Run, text: string) {
    if (run.status !== 'failed' || !text.trim()) return false;
    const value = text.trim();
    if (run.provider === 'cursor' && run.status_reason_code === 'provider_quota_exhausted' && value === 'Upgrade your plan to continue') return true;
    if (value === run.status_reason_message?.trim()) return true;
    return diagnosticStart.test(value) && (!!failureKind(value) || /authenticate|authentication|login|api key|oauth|unauthorized/i.test(value));
}

// Also redact historical records produced by older Gateways before displaying/copying.
export function safeRunDiagnostic(text: string) {
    return text
        .replace(/\u001b\[[0-9;]*[A-Za-z]/g, '')
        .replace(/\b(?:https?|wss?):\/\/[^\s<>"']+/gi, '[REDACTED]')
        .replace(/\b(?:bearer|basic)\s+[^\s,;"']+/gi, '[REDACTED]')
        .replace(/["']?(?:[a-z_]*(?:token|api[_-]?key|secret|password)|authorization|cookie)["']?\s*[:=]\s*(?:"[^"]*"|'[^']*'|[^\s,;]+)/gi, '[REDACTED]')
        .replace(/\b(?:sk-[A-Za-z0-9_-]+|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)/g, '[REDACTED]')
        .slice(0, 4096);
}

export function RunNotice({ run }: { run: Run }) {
    const [open, setOpen] = useState(false);
    const [copyState, setCopyState] = useState('');
    const notice = runNotice(run);
    if (!notice) return null;
    const failed = run.status === 'failed' || run.status === 'interrupted';
    const diagnostic = safeRunDiagnostic([
        `执行工具：${run.provider || '未知'}`,
        `运行 ID：${run.id}`,
        `错误码：${run.status_reason_code || '未提供'}`,
        `错误原因：${run.status_reason_message || 'CLI 未返回明确原因。'}`,
    ].join('\n'));
    return <div className="cli-run-notice" role="status">
        <p><strong>{notice.text}</strong></p>
        {failed && <details onToggle={(event) => setOpen(event.currentTarget.open)}>
            <summary>错误详情</summary>
            {open && <>
                <pre>{diagnostic}</pre>
                <button type="button" onClick={async () => { setCopyState(await copyText(diagnostic) ? '已复制' : '复制失败，请手动选择详情复制'); }}>复制诊断信息</button>
                {copyState && <span aria-live="polite">{copyState}</span>}
            </>}
        </details>}
    </div>;
}
