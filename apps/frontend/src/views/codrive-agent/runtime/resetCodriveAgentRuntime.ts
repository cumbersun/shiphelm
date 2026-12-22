import { resetAgentBootstrapCache } from '@/api/agentBootstrapCache';
import { useAgentOverlayStore } from '../store/agentOverlayStore';
import { useAgentQueueStore } from '../store/agentQueueStore';
import { useAgentSessionStore } from '../store/agentSessionStore';
import { resetAgentStreamRuntime } from './agentStreamRuntime';

/**
 * Clear every user-scoped part of the Codrive Agent frontend runtime.
 * Safe to call repeatedly during logout, session expiry, or account changes.
 */
export function resetCodriveAgentRuntime(): void {
    resetAgentStreamRuntime();
    resetAgentBootstrapCache();
    useAgentSessionStore.getState().resetSession();
    useAgentQueueStore.setState({ items: [] });
    useAgentOverlayStore.getState().resetOverlay();
}
