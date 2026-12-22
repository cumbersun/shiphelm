import { useEffect, useState } from 'react';

// Matches the narrow-list breakpoint. Viewport adaptation must not overwrite desktop preferences.
export function useResponsiveSidebar(preferredCollapsed: boolean, onDesktopChange: (collapsed: boolean) => void, routeKey: string) {
    const [narrow, setNarrow] = useState(() => window.matchMedia('(max-width: 600px)').matches);
    const [expandedOnNarrow, setExpandedOnNarrow] = useState(false);
    useEffect(() => {
        const media = window.matchMedia('(max-width: 600px)');
        const update = () => setNarrow(media.matches);
        update();
        media.addEventListener('change', update);
        return () => media.removeEventListener('change', update);
    }, []);
    useEffect(() => setExpandedOnNarrow(false), [narrow, routeKey]);
    return {
        collapsed: narrow ? !expandedOnNarrow : preferredCollapsed,
        onCollapsedChange: (collapsed: boolean) => {
            if (narrow) setExpandedOnNarrow(!collapsed);
            else onDesktopChange(collapsed);
        },
    };
}
