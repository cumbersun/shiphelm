/**
 * 错误码映射（对齐 02 §11 / 前端方案 §10.7）
 * 组件层只展示 map 后的可读文案，不自创协议码。
 */
import type { AgentError } from '@/api/codriveAgentTypes';

export type AgentErrorStrategy =
    | 'toast'
    | 'login'
    | 'retry'
    | 'wait_active_run'
    | 'refresh_thread'
    | 'show_only';

export type AgentErrorView = {
    code: string;
    /** 用户可读主文案 */
    title: string;
    /** 补充说明 */
    detail?: string;
    retryable: boolean;
    strategy: AgentErrorStrategy;
};

const TABLE: Record<
    string,
    Omit<AgentErrorView, 'code' | 'retryable'> & { retryable?: boolean }
> = {
    UNAUTHENTICATED: {
        title: '登录已失效，请重新登录',
        strategy: 'login',
        retryable: false,
    },
    FORBIDDEN: {
        title: '没有权限访问该会话',
        strategy: 'show_only',
        retryable: false,
    },
    INVALID_ARGUMENT: {
        title: '请求参数有误，请刷新页面后重试',
        strategy: 'show_only',
        retryable: false,
    },
    INVALID_CURSOR: {
        title: '历史分页已失效，已为你重置',
        strategy: 'show_only',
        retryable: false,
    },
    THREAD_NOT_FOUND: {
        title: '会话不存在，正在重新建立',
        strategy: 'refresh_thread',
        retryable: false,
    },
    ACTIVE_RUN_EXISTS: {
        title: '已有进行中的请求，请稍候再试',
        detail: '同一会话同时只能执行一轮，请等待当前结果结束后再发送',
        strategy: 'wait_active_run',
        retryable: true,
    },
    MODEL_TIMEOUT: {
        title: '本次响应超时，请重新尝试',
        strategy: 'retry',
        retryable: true,
    },
    MODEL_BUSY: {
        title: '当前请求较多，智能助手暂时繁忙，请稍后重试',
        strategy: 'retry',
        retryable: true,
    },
    INVALID_TOOL_CALL: {
        title: '模型调用异常，请换种说法重试',
        strategy: 'retry',
        retryable: true,
    },
    MISSING_FIELD: {
        title: '缺少必要信息，请补充后继续',
        strategy: 'show_only',
        retryable: false,
    },
    AMBIGUOUS_ENTITY: {
        title: '存在多个候选，请选择更明确的对象',
        strategy: 'show_only',
        retryable: false,
    },
    PRECONDITION_FAILED: {
        title: '当前条件不满足，无法继续',
        strategy: 'show_only',
        retryable: false,
    },
    VERSION_CONFLICT: {
        title: '目标已变更，请刷新后重新确认',
        strategy: 'show_only',
        retryable: false,
    },
    PERMISSION_DENIED: {
        title: '没有权限执行该操作',
        strategy: 'show_only',
        retryable: false,
    },
    MCP_TIMEOUT: {
        title: '平台工具超时，请稍后重试',
        strategy: 'retry',
        retryable: true,
    },
    BACKEND_UNAVAILABLE: {
        title: '平台服务暂时不可用，请稍后重试',
        strategy: 'retry',
        retryable: true,
    },
    AUTH_REQUIRED: {
        title: '平台授权已失效，请刷新页面后重试',
        strategy: 'show_only',
        retryable: false,
    },
    RATE_LIMITED: {
        title: '当前请求较多，请稍后重试',
        strategy: 'retry',
        retryable: true,
    },
    RESPONSE_TOO_LARGE: {
        title: '返回内容较多，请缩小查询范围后重试',
        strategy: 'show_only',
        retryable: false,
    },
    VALIDATION_FAILED: {
        title: '请求信息校验失败，请调整后重试',
        strategy: 'show_only',
        retryable: false,
    },
    MCP_TOOL_CALL_FAILED: {
        title: '平台操作未完成，请稍后重试',
        strategy: 'retry',
        retryable: true,
    },
    MCP_TOOL_RESULT_FAILED: {
        title: '平台操作未完成，请稍后重试',
        strategy: 'retry',
        retryable: true,
    },
    PLATFORM_5XX: {
        title: '智能助手服务暂时不可用，请稍后重试',
        strategy: 'retry',
        retryable: true,
    },
    STREAM_ERROR: {
        title: '智能助手服务暂时不可用，请稍后重试',
        strategy: 'retry',
        retryable: true,
    },
    IDEMPOTENT_REPLAY: {
        title: '重复请求，已返回上次结果',
        strategy: 'show_only',
        retryable: false,
    },
    // 前端本地映射（非协议，展示用）
    STREAM_DISCONNECTED: {
        title: '连接已中断，本轮回复可能未完整返回',
        detail: '已尝试同步最新结果，你可以重新发送',
        strategy: 'retry',
        retryable: true,
    },
    STREAM_PARSE_ERROR: {
        title: '流式数据解析失败',
        strategy: 'retry',
        retryable: true,
    },
    NETWORK_ERROR: {
        title: '网络异常，请检查网络后重试',
        strategy: 'retry',
        retryable: true,
    },
};

/**
 * 将协议 / 本地错误归一为展示模型。
 */
export function mapAgentError(
    error: AgentError | { code?: string; message?: string; retryable?: boolean } | null | undefined,
): AgentErrorView {
    const code = (error?.code || 'PLATFORM_5XX').trim() || 'PLATFORM_5XX';
    const row = TABLE[code];
    const retryable =
        typeof error?.retryable === 'boolean'
            ? error.retryable
            : (row?.retryable ?? true);

    if (!row) {
        return {
            code,
            title: '请求处理失败，请稍后重试',
            retryable,
            strategy: retryable ? 'retry' : 'show_only',
        };
    }

    return {
        code,
        title: row.title,
        detail: row.detail,
        retryable,
        strategy: row.strategy,
    };
}

/** 旧历史消息没有错误码，只能从错误文本中推断安全的展示类型。 */
export function mapLegacyAgentErrorMessage(message: string): AgentErrorView {
    const normalized = message.toLowerCase();
    if (
        normalized.includes('rate limit') ||
        normalized.includes('rpm limit') ||
        normalized.includes('too many requests') ||
        normalized.includes('限流') ||
        normalized.includes('请求繁忙')
    ) {
        return mapAgentError({ code: 'MODEL_BUSY', message, retryable: true });
    }
    if (
        normalized.includes('timed out') ||
        normalized.includes('timeout') ||
        normalized.includes('超时')
    ) {
        return mapAgentError({ code: 'MODEL_TIMEOUT', message, retryable: true });
    }
    if (
        normalized.includes('failed to fetch') ||
        normalized.includes('network error') ||
        normalized.includes('网络异常')
    ) {
        return mapAgentError({ code: 'NETWORK_ERROR', message, retryable: true });
    }
    return mapAgentError({ code: 'PLATFORM_5XX', message, retryable: true });
}

/** 错误气泡正文 */
export function formatAgentErrorBubble(view: AgentErrorView): string {
    return view.detail ? `${view.title}\n${view.detail}` : view.title;
}

export function toAgentError(
    error: AgentError | { code?: string; message?: string; retryable?: boolean },
): AgentError {
    const view = mapAgentError(error);
    return {
        code: view.code,
        message: view.title,
        retryable: view.retryable,
        details: view.detail ? { detail: view.detail } : undefined,
    };
}
