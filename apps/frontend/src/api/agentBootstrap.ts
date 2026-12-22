/**
 * 会话冷启动：contracts + ensureThread
 * 模块级单例，避免 React StrictMode 双 mount 把第一次结果丢弃后卡死。
 */
import { ensureThread, getContracts } from './codriveAgentApi';
import type { AgentContracts, EnsureThreadData } from './codriveAgentTypes';
import {
    loadCachedAgentBootstrap,
    resetAgentBootstrapCache,
} from './agentBootstrapCache';

export type AgentBootstrapResult = {
    contracts: AgentContracts;
    thread: EnsureThreadData;
};

/**
 * 幂等：并发共用一个 Promise；成功后缓存；失败清空以便重试。
 */
export function loadAgentBootstrap(options?: {
    /** 强制重新请求（手动重试） */
    force?: boolean;
}): Promise<AgentBootstrapResult> {
    return loadCachedAgentBootstrap(
        () =>
            Promise.all([getContracts(), ensureThread()]).then(
                ([contracts, thread]) => ({ contracts, thread }),
            ),
        options?.force,
    );
}

/** 测试用 */
export { resetAgentBootstrapCache };
