import { useEffect } from 'react';

const REQUIREMENT_DETAIL_EDIT_START_EVENT = 'requirement-detail-v5:edit-start';

export function notifyRequirementDetailEditStart() {
    if (typeof window === 'undefined') return;
    window.dispatchEvent(new Event(REQUIREMENT_DETAIL_EDIT_START_EVENT));
}

export function useRequirementDetailEditReset(reset: () => void) {
    useEffect(() => {
        if (typeof window === 'undefined') return undefined;

        window.addEventListener(REQUIREMENT_DETAIL_EDIT_START_EVENT, reset);
        return () => window.removeEventListener(REQUIREMENT_DETAIL_EDIT_START_EVENT, reset);
    }, [reset]);
}
