import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { isCodriveAgentEnabled } from '../featureFlag';

/** Abee 已全面开放；仅保留全局开关与登录要求。 */
export function useCodriveAgentVisibility(): boolean {
    const username = useCurrentUserStore((state) => state.user?.username ?? '');
    return isCodriveAgentEnabled() && Boolean(username.trim());
}
