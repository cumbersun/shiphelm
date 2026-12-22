import { AsyncLocalStorage } from 'node:async_hooks';

export interface ToolCallContext {
    rpcRequestId: string;
    statsCallId?: string;
    signal: AbortSignal;
    /**
     * T29 写前确认票。在这里而不是各工具的入参里传，是为了让它对工具体完全透明——
     * 工具把参数原样打包发给 backend，confirm_token 混进去会被后端的 DisallowUnknownFields 拒掉，
     * 也会污染参数指纹（指纹里带着 token 自己就永远对不上了）。所以调用入口剥离、执行器取用。
     */
    confirmToken?: string;
    /** Explicit caller declaration; applies only to this call and never changes identity or grants. */
    confirmationMode?: 'required' | 'preauthorized';
    authorizationNote?: string;
}

export const toolCallContext = new AsyncLocalStorage<ToolCallContext>();

export function getToolCallContext(): ToolCallContext | undefined {
    return toolCallContext.getStore();
}
