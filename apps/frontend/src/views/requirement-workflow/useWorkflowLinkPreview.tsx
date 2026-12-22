import { lazy, Suspense, useState, type MouseEvent } from 'react';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { requirementIdFromLink } from './requirementLink';

const RequirementDrawer = lazy(() => import('../requirement-lifecycle/RequirementDetailPreviewDrawer').then(module => ({ default: module.RequirementDetailPreviewDrawer })));

export function useWorkflowLinkPreview() {
    const [requirementId, setRequirementId] = useState<string>();
    const open = (href: string) => {
        const id = requirementIdFromLink(href);
        if (id) setRequirementId(id);
        else window.open(href, '_blank', 'noopener,noreferrer');
    };
    const onClick = (event: MouseEvent<HTMLAnchorElement>, href?: string) => {
        if (href && requirementIdFromLink(href) && event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey) {
            event.preventDefault();
            open(href);
        }
    };
    const dialog = requirementId && <Suspense fallback={null}><RequirementDrawer open requirementId={requirementId} syncFullscreenWithUrl={false} zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal + 10} onOpenChange={open => { if (!open) setRequirementId(undefined); }} onClosePreview={() => setRequirementId(undefined)} /></Suspense>;
    return { open, onClick, dialog };
}
