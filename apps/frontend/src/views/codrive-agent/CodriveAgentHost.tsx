import { FloatingAgentButton } from './FloatingAgentButton';
import { LimenAgentOverlay } from './LimenAgentOverlay';
import { useAgentEntryEnabledForCurrentClient } from './agentEntryPreference';
import { useCodriveAgentVisibility } from './hooks/useCodriveAgentVisibility';
import './agentOverlayLayer.css';

/**
 * Layout 同级半屏面板：仅 mode=half 时占 flex 空间。
 * 须挂在 Sider 右侧的横向 flex 容器内。
 */
export function CodriveAgentPanel() {
    const visible = useCodriveAgentVisibility();
    const entryEnabled = useAgentEntryEnabledForCurrentClient();
    if (!visible || !entryEnabled) return null;
    return <LimenAgentOverlay placement="docked" />;
}

/**
 * 悬浮入口层：悬浮球 + 上新引导 + 默认浮窗（fixed，不参与主栏 flex）
 */
export function CodriveAgentFloatingChrome() {
    const visible = useCodriveAgentVisibility();
    const entryEnabled = useAgentEntryEnabledForCurrentClient();
    if (!visible || !entryEnabled) return null;
    return (
        <>
            <FloatingAgentButton />
            <LimenAgentOverlay />
        </>
    );
}

/**
 * 兼容旧名：完整挂载（仅用于非 Layout 场景；工作台请拆 Panel + FloatingChrome）
 */
export function CodriveAgentHost() {
    return (
        <>
            <CodriveAgentFloatingChrome />
            <CodriveAgentPanel />
        </>
    );
}

export default CodriveAgentHost;
