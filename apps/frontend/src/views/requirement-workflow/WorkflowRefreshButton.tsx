import { Button, Tooltip } from '@gate/gate-ui';
import { IconRefresh } from '@/ui/icons';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';

export function WorkflowRefreshButton({ disabled, onClick }: { disabled?: boolean; onClick: () => void }) {
    return <Tooltip label="刷新" position="bottom" withClose={false} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} events={{ hover: true, focus: true }}>
        <Button type="secondary" size="sm" className="wf-form-refresh !rounded-full" aria-label="刷新" disabled={disabled} onClick={onClick}><IconRefresh size={14} stroke={1.5} aria-hidden /></Button>
    </Tooltip>;
}
