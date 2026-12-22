import { IconCloudShare } from '@/ui/icons';
import { showNotification, Tooltip } from '@gate/gate-ui';
import { openNimbusApplicationsList } from './nimbusApplicationsLink';

/** 与顶部其他操作保持相同尺寸，使用 Tabler 云分享图标。 */
export function NimbusIcon({ size = 14 }: { size?: number }) {
    return <IconCloudShare aria-hidden data-nimbus-icon="true" size={size} stroke={1.5} />;
}

export function NimbusApplicationsLinkButton() {
    return (
        <Tooltip label="前往云枢应用管理" position="bottom">
            <button
                type="button"
                aria-label="前往云枢应用管理"
                className="detail-header-actions-button detail-header-actions-close"
                onClick={openRequirementNimbusApplications}
            >
                <NimbusIcon />
            </button>
        </Tooltip>
    );
}

export function openRequirementNimbusApplications() {
    const opened = openNimbusApplicationsList(window.open, import.meta.env.VITE_NIMBUS_APPLICATIONS_URL);
    if (!opened) {
        showNotification({ type: 'error', message: '云枢应用管理地址无效，请联系管理员' });
    }
}
