import { isDeadRunNotFound, MAX_AUTO_RETRY_ON_DEAD_RUN, type LimenGuidanceEvent } from '@/hooks/useLimenThreadStream';

/**
 * T125：limen custom 通道下发的引导/错误事件 → 用户可读文案。后端给了 message 就用
 * 原文（是现成的中文提示，如「今日提问已达限额。」）；没给才按 event_type 兜底。
 * 429 限流（model_usage_limit_exceeded_error 在网关 RPM 限流时也走这条，limen 把
 * 任意 429 都归到这一类）与额度类分开措辞——限流是"稍后再试"，额度是"今日已用完"。
 */
export function getLimenGuidanceMessage(event: LimenGuidanceEvent): string {
    const message = event.message?.trim();
    if (message) return message;
    switch (event.event_type) {
        case 'model_usage_limit_exceeded_error':
            return 'AI 服务当前繁忙（请求被限流），请稍后重试';
        case 'usage_limit_exceeded_error':
            return '今日使用额度已用完，请明天再试';
        case 'usage_limit_warning':
            return '使用额度即将用完';
        case 'model_arrears_error':
            return 'AI 服务额度异常，请联系管理员';
        case 'upload_limits_error':
            return '上传超出限制，请调整后重试';
        case 'capability_login_required':
        case 'capability_payment_required':
            return '该能力当前不可用';
        default:
            return 'AI 服务返回了一个提示，请稍后重试';
    }
}

/**
 * T50.5（修 BUG-1783 的体验兜底）：run 意外崩溃后重连会打到一个已经不存在的 run，
 * SDK 对这类请求统一抛 HTTPError（status 字段是真实 HTTP 状态码）——不能直接把这个
 * 错误文案糊脸上，换成友好提示。
 * T70.1：非 dead-run 的分支不得再把 error.message 原样透出——limen SDK 的
 * HTTPError.message 格式是 `HTTP ${status}: ${response.text()}`，即后端响应体原文，
 * 之前这里直接 return 出去。按 status（HTTPError 才有）分档给固定友好文案，没有
 * status 的普通 Error 一律用通用兜底。
 * T117（BUG："AI回答中断后会话窗口什么都不显示，连报错都没有"）：从 LimenAgentOverlay.tsx
 * 挪到这里、改名 getLimenErrorMessage 并新增 429 限流档——迁移原因是这两个函数本质是
 * "SDK 错误 → 用户可读文案"的纯分类逻辑，跟同文件里 shouldShowLimenErrorBlock 是同一类
 * 东西，挪过来才能像那两个函数一样被真正单元测试覆盖，而不是像之前那样靠对 .tsx 源码字符
 * 串做正则断言（LimenAgentOverlay.test.ts 里那种测法）。
 * 429 档是这次新增的唯一一档新分类：初次提交被网关限流时 SDK 抛的仍然是带真实 status
 * 的 HTTPError，跟已有的 401/403/5xx 判断同一处信息来源，是可靠拿到的信息，不是编造的
 * 分类。流式中途被静默打断（看门狗判定的 stalled）没有对应的 HTTP 响应可看，SDK 连
 * error 对象都不会给（见 useLimenThreadStream.ts 顶部对 SDK 1.9.29 源码的实测记录）——
 * 这种场景下"超时/限流"根本没有可判断的依据，如实走调用方的 STALLED_MESSAGE 兜底，
 * 不在这里编一个假的分类出来蒙混过去。
 */
export function isUnavailableThread(error: unknown): boolean {
    return typeof error === 'object' && error !== null && 'name' in error && error.name === 'ThreadUnavailable';
}

/** 流式中途失败时 SDK 只把服务端错误码放进 error.name（或历史任务里的裸字符串），没有正文可取，
 * 按错误码给出与服务端 reason 一致的说明；没收录的码走通用兜底。 */
const STREAM_ERROR_MESSAGES: Record<string, string> = {
    MODEL_RATE_LIMITED: '模型现在比较繁忙，这一轮没有完成，请过一分钟再发一次；已经执行过的操作不会自动重做。',
    ISH_CONTEXT_BUDGET_EXCEEDED: '这次要处理的内容超出了模型能读取的长度，请减少附件，或把问题拆成几次发送。',
    HISTORY_LIMIT: '这个会话的历史太长，请新开一个会话。',
    EXECUTION_FAILED: '这一轮处理没有完成，可以再发一次；已经执行过的操作不会自动重做。',
    EXECUTION_ABORTED: '这一轮因服务更新被中断，可以再发一次；已经执行过的操作不会自动重做。',
    INTERRUPTED: '这一轮被中断，可以再发一次；已经执行过的操作不会自动重做。',
    FAILED: '这一轮处理没有完成，可以再发一次；已经执行过的操作不会自动重做。',
    THREAD_RECOVERY_REQUIRED: '这个会话的上一轮没有正常结束，暂时无法接着处理，请新开一个会话。',
};

const MAX_SERVER_REASON_LENGTH = 120;

/** 请求被拒时服务端随错误码给出的中文说明。响应体可能来自网关或代理，只收短的纯中文说明，
 * 带链接、标签或换行的一律不展示（沿用 T70.1：不把响应体原文透给用户）。 */
export function serverErrorReason(error: unknown): string | undefined {
    if (typeof error !== 'object' || error === null || !('text' in error) || typeof error.text !== 'string') return undefined;
    try {
        const body: unknown = JSON.parse(error.text);
        if (typeof body !== 'object' || body === null || !('reason' in body) || typeof body.reason !== 'string') return undefined;
        const reason = body.reason.trim();
        const plain = reason.length > 0 && reason.length <= MAX_SERVER_REASON_LENGTH
            && /[\u4e00-\u9fff]/.test(reason) && !/[<>\n\r]|:\/\//.test(reason);
        return plain ? reason : undefined;
    } catch {
        return undefined;
    }
}

export function getLimenErrorMessage(error: unknown): string {
    if (isUnavailableThread(error)) return '当前会话在此空间不可用。可以返回原空间，或在此新建会话。';
    if (!error) return '请求处理失败，请稍后重试';
    if (isDeadRunNotFound(error)) return '对话被意外中断，已自动重试但仍未恢复，请点击重试';
    const code = typeof error === 'string' ? error : error instanceof Error ? error.name : '';
    if (Object.prototype.hasOwnProperty.call(STREAM_ERROR_MESSAGES, code)) return STREAM_ERROR_MESSAGES[code];
    if (typeof error === 'object' && 'status' in error) {
        const status = (error as { status?: unknown }).status;
        if (status === 401 || status === 403) return '登录状态已失效，请刷新页面后重试';
        const reason = serverErrorReason(error);
        if (reason) return reason;
        if (status === 429) return 'Abee 现在有点忙，请稍后再试';
        if (typeof status === 'number' && status >= 500) return '服务暂时不可用，请稍后重试';
        return '请求处理失败，请稍后重试';
    }
    return '请求处理失败，请稍后重试';
}

/**
 * F25 / P-1（2026-09-01 无人值守回归实测）：批量建单派 subagent 之后，这一轮有相当概率
 * 收不到 `task_tool` 的结果、run 被标成 `interrupted`，**但 subagent 在服务端其实已经
 * 把数据建完了**（基线轮 5/5 在 run 被标记前 2 秒就已全部落库）。此时只甩一句
 * 「请求处理失败，请稍后重试」，用户既不知道数据已经建好，也不知道该去哪看——
 * 实测这正是会被当成 P0 报障的场景。
 *
 * 更正一条早前写在这里的错误结论：原文写的「约 57% 概率」和「4 次中断里 3 次数据 100%
 * 落库」都不成立。逐轮抓 `threads/<id>/state` 的实测是：正常轮 task_tool 2 调用/2 结果，
 * 断线轮 1 调用/0 结果，基线轮 1/2（首次断、重试那次收口）——**结果是"有时丢"，不是
 * 固定比例**；且落库也并非总是完整（T12B 那轮 10 条只落 6 条）。
 *
 * 所以：**只有在本轮确实派发过 subagent 时**，才在错误文案后补一句去列表确认。
 * 没派发过就不补——那种情况下数据确实没建，说"可能已完成"就是误导。
 */
export const SUBAGENT_DISPATCH_HINT =
    '批量建单已经派发出去了，数据可能已在后台创建完成——请先刷新列表确认，不要重复提交。';

/**
 * 本轮是否派发过 subagent 且**还没拿到结果**（`task_tool` 有调用、无配对结果）。
 * 这正是 run 被 `interrupted` 时消息流的样子。判据只看消息本身，不猜、不依赖 run 状态。
 */
export function hasUnfinishedSubagentDispatch(messages: readonly { type?: string; tool_calls?: Array<{ id?: string; name?: string }>; tool_call_id?: string }[]): boolean {
    const resultIds = new Set(messages.filter(m => m.type === 'tool').map(m => m.tool_call_id));
    // **只看最后一次派发**（2026-09-01 实测修正）：同一会话里，早先那次丢了结果的
    // 孤儿调用永远不会补上，扫全部就永远判"没收口"——那句"数据可能已建好"会在
    // 后续每一轮都赖着不走。这一轮收没收口，只取决于最后那次派发。
    let lastDispatchId: string | undefined;
    for (const m of messages) {
        if (m.type !== 'ai') continue;
        for (const tc of m.tool_calls ?? []) {
            if (tc.name?.replace(/^mcp__.+?__/, '') === 'task_tool' && tc.id) lastDispatchId = tc.id;
        }
    }
    return lastDispatchId !== undefined && !resultIds.has(lastDispatchId);
}

/**
 * F25：派发未收口期间的中性提示。**刻意不写"已成功"**——实测并非每批都建全，
 * 说"已完成"就是撒谎。只说确知的三件事：已派发、正在后台建、列表会自动刷新。
 *
 * 与已撤除的自动恢复的本质区别：这里**只显示，不重发、不重试、不给重试按钮**
 * （给了按钮用户就会点，而重复提交的风险远大于收益）。
 */
export const SUBAGENT_PENDING_HINT =
    '批量建单已派发，正在后台创建；列表会自动刷新，请不要重复提交。';

/**
 * F25：派发未收口且这一轮已经停下来时，给一句中性提示——否则用户面对的是
 * 「永远转圈、零信息」（2026-09-01 实测的最恶劣表象）。
 *
 * 与错误块互斥：有真实 error 或看门狗判定卡死时走错误块，那条路自带重试入口。
 */
export function shouldShowSubagentPendingHint(params: {
    error: unknown;
    stalled: boolean;
    isLoading: boolean;
    subagentDispatchPending: boolean;
}): boolean {
    if (!params.subagentDispatchPending) return false;
    if (params.isLoading) return false;
    return !params.error && !params.stalled;
}

/**
 * T117：折叠"查看详情"用的原始错误文本——友好文案（getLimenErrorMessage）给普通用户看，
 * 这个给想排查问题、要复制粘贴给开发/客服的人看，收进折叠区不直接糊脸上。
 * stalled-only（SDK 没抛出任何 error，只是看门狗判定卡死）时调用方传入的 error 是
 * null/undefined，如实返回 undefined，不伪造一段"看起来像详情"的文本。
 */
export function getLimenErrorDetail(error: unknown): string | undefined {
    if (!error) return undefined;
    if (error instanceof Error) return error.message || error.toString();
    if (typeof error === 'string') return error;
    try {
        return JSON.stringify(error);
    } catch {
        return String(error);
    }
}

/**
 * T64（QC BUG：「abee报错后，后面又会自动重试成功，期望不要展示临时的报错信息」）：
 * dead-run 404 是会被限次自动重试悄悄救回来的一类错误，但 error 一置位就渲染错误块，
 * React 先把"对话被意外中断"画到屏幕上，随后的 useEffect 才去判定要不要自动重试——
 * 中间那一帧（往往还要等一次探测请求往返）用户就看到了一段最终并不成立的报错。
 *
 * 规则：dead-run 404 且自动重试额度还没用尽时，不展示错误块——此时界面上已经有
 * "正在自动重试（n/上限）"的提示兜着，用户不会失去反馈。额度用尽后说明真救不回来了，
 * 才把错误和"重试"按钮摆出来。非 dead-run 的其它错误一律照常立即展示——那些没有
 * 自动重试兜底，瞒着用户才是真的坑。
 */
export function shouldShowLimenErrorBlock(params: {
    error: unknown;
    stalled: boolean;
    autoRetryAttempt: number;
    maxAutoRetry?: number;
}): boolean {
    const max = params.maxAutoRetry ?? MAX_AUTO_RETRY_ON_DEAD_RUN;
    if (params.error && isDeadRunNotFound(params.error) && params.autoRetryAttempt < max) {
        return false;
    }
    return Boolean(params.error) || params.stalled;
}

/**
 * T64：自动重试提示的展示条件。原来只挂 isLoading，但自动重试的间隙里 isLoading 会短暂
 * 回落，而这期间错误块又被 shouldShowLimenErrorBlock 有意抑制住，两个都不显示就成了
 * "界面毫无反馈"的空窗。补上"错误已被抑制"这个分支把空窗填上；重试成功后 error 清空、
 * isLoading 也结束，提示随之消失，不会赖着不走。
 */
export function shouldShowLimenAutoRetryHint(params: {
    error: unknown;
    stalled: boolean;
    isLoading: boolean;
    autoRetryAttempt: number;
    maxAutoRetry?: number;
}): boolean {
    if (params.autoRetryAttempt <= 0 || params.stalled) return false;
    if (params.isLoading) return true;
    return Boolean(params.error) && !shouldShowLimenErrorBlock(params);
}
