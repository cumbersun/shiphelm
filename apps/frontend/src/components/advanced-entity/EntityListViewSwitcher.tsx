import { useCallback, useEffect, useMemo, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import type {
    EntityView,
    EntityViewContext,
    EntityViewStore,
} from './advancedEntityTypes';
import { resolveEntityListViews } from './advancedEntityModel';
import { EntityViewTabs } from './EntityViewTabs';
import { readPageTabPreference, savePageTabPreference } from '@/utils/pageTabPreference';

type EntityListViewSwitcherProps = {
    systemViews: EntityView[];
    defaultViewId: string;
    context: EntityViewContext;
    viewStore?: EntityViewStore;
    savedViewsReplaceSystemViews?: boolean;
    onViewChange?: (view: EntityView) => void;
    className?: string;
};

export function EntityListViewSwitcher({
    systemViews,
    defaultViewId,
    context,
    viewStore,
    savedViewsReplaceSystemViews = false,
    onViewChange,
    className = 'border-y border-[var(--app-border)] bg-[var(--app-surface)] px-2 py-2',
}: EntityListViewSwitcherProps) {
    const location = useLocation();
    const navigate = useNavigate();
    const [customViews, setCustomViews] = useState<EntityView[]>([]);
    const [viewsLoaded, setViewsLoaded] = useState(!viewStore);
    const requestedViewId = useMemo(
        () => new URLSearchParams(location.search).get('viewId'),
        [location.search],
    );
    const tabPreferenceKey = `entity-view:${systemViews[0]?.entity ?? 'unknown'}`;
    const allowedTabIds = useMemo(
        () => systemViews[0]?.entity === 'requirements' ? systemViews.map((view) => view.id) : undefined,
        [systemViews],
    );
    const rememberedViewId = useMemo(
        () => readPageTabPreference(tabPreferenceKey, allowedTabIds),
        [tabPreferenceKey, allowedTabIds],
    );
    const preferredViewId = requestedViewId ?? rememberedViewId;

    useEffect(() => {
        if (!viewStore) {
            setCustomViews([]);
            setViewsLoaded(true);
            return;
        }

        let cancelled = false;
        setViewsLoaded(false);
        void viewStore.fetch(context).then((views) => {
            if (!cancelled) setCustomViews(views);
        }).catch(() => {
            if (!cancelled) setCustomViews([]);
        }).finally(() => {
            if (!cancelled) setViewsLoaded(true);
        });
        return () => {
            cancelled = true;
        };
    }, [context, viewStore]);

    const allViews = useMemo(() => resolveEntityListViews(
        systemViews,
        customViews,
        {
            savedViewsReplaceSystemViews,
            savedViewsLoaded: viewsLoaded,
        },
    ), [customViews, savedViewsReplaceSystemViews, systemViews, viewsLoaded]);
    useEffect(() => {
        if (!viewsLoaded) return;
        if (requestedViewId && allViews.some((view) => view.id === requestedViewId)) {
            savePageTabPreference(tabPreferenceKey, requestedViewId, allowedTabIds);
            return;
        }
        if (requestedViewId) return;
        if (!rememberedViewId || !allViews.some((view) => view.id === rememberedViewId)) return;
        const nextSearchParams = new URLSearchParams(location.search);
        nextSearchParams.set('viewId', rememberedViewId);
        navigate({
            pathname: location.pathname,
            search: `?${nextSearchParams.toString()}`,
        }, { replace: true, state: location.state });
    }, [allViews, allowedTabIds, location.pathname, location.search, location.state, navigate, rememberedViewId, requestedViewId, tabPreferenceKey, viewsLoaded]);
    const activeView = allViews.find((view) => view.id === requestedViewId)
        ?? allViews.find((view) => view.id === rememberedViewId)
        ?? allViews.find((view) => view.id === defaultViewId)
        ?? allViews[0];
    const preferredViewPending = Boolean(
        preferredViewId
        && !systemViews.some((view) => view.id === preferredViewId)
        && !viewsLoaded,
    );
    const displayedActiveViewId = preferredViewId
        && (!viewsLoaded || allViews.some((view) => view.id === preferredViewId))
        ? preferredViewId
        : activeView?.id;

    useEffect(() => {
        if (!preferredViewPending && activeView) onViewChange?.(activeView);
    }, [activeView?.id, context.spaceId, onViewChange, preferredViewPending]);

    const selectView = useCallback((viewId: string) => {
        savePageTabPreference(tabPreferenceKey, viewId, allowedTabIds);
        const nextSearchParams = new URLSearchParams(location.search);
        nextSearchParams.set('viewId', viewId);
        nextSearchParams.delete('page');
        navigate({
            pathname: location.pathname,
            search: `?${nextSearchParams.toString()}`,
        }, {
            replace: true,
            state: location.state,
        });
    }, [allowedTabIds, location.pathname, location.search, location.state, navigate, tabPreferenceKey]);

    return (
        <EntityViewTabs
            views={allViews}
            activeViewId={displayedActiveViewId}
            onChange={selectView}
            className={className}
        />
    );
}
