import type { AgentBootstrapResult } from './agentBootstrap';

let inflight: Promise<AgentBootstrapResult> | null = null;
let cached: AgentBootstrapResult | null = null;

export function loadCachedAgentBootstrap(
    loader: () => Promise<AgentBootstrapResult>,
    force = false,
): Promise<AgentBootstrapResult> {
    if (force) resetAgentBootstrapCache();
    if (cached) return Promise.resolve(cached);
    if (!inflight) {
        inflight = loader()
            .then((result) => {
                cached = result;
                return result;
            })
            .catch((error) => {
                resetAgentBootstrapCache();
                throw error;
            });
    }
    return inflight;
}

export function resetAgentBootstrapCache(): void {
    inflight = null;
    cached = null;
}
