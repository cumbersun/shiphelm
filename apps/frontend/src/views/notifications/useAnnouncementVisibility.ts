/** @description Hide stale announcement content while returning to a visible tab until the server has revalidated it. @owner Codrive */
import { useEffect, useState } from 'react';
export function useAnnouncementVisibility(active = true) {
    const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden');
    const [freshAfter, setFreshAfter] = useState(0);
    useEffect(() => {
        const visibility = () => { const next = document.visibilityState !== 'hidden'; setVisible(next); if (next) setFreshAfter(Date.now()); };
        const focus = () => { if (document.visibilityState !== 'hidden') setFreshAfter(Date.now()); };
        document.addEventListener('visibilitychange', visibility); window.addEventListener('focus', focus);
        return () => { document.removeEventListener('visibilitychange', visibility); window.removeEventListener('focus', focus); };
    }, []);
    useEffect(() => { if (active) setFreshAfter(Date.now()); }, [active]);
    return { visible: visible && active, freshAfter };
}
