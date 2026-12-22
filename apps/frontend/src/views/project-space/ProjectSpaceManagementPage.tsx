import { ManagementPrimaryActionContext } from '@/components/advanced-entity/ManagementPrimaryAction';
import { Tabs } from '@gate/gate-ui';
import styles from './RequirementManagementPage.module.css';
import { PageHeader } from '@/ui';
import { ManagementListCardSkeleton } from '@/ui/ManagementSkeleton';
import { Navigate, useSearchParams } from 'react-router-dom';
import { BusinessLinesPage } from '@/views/admin/BusinessLinesPage';
import { GroupsPage } from '@/views/admin/GroupsPage';
import { ProjectSpaceTemplatesPage } from './ProjectSpaceTemplatesPage';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { useSpacesQuery } from '@/api/spaceApi';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { getSpaceManagementVisibility, resolveSpaceManagementTab, type SpaceManagementTab } from '@/utils/spaceOwnerAccess';
import { MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES, MANAGEMENT_PRIMARY_TAB_SIZE } from '@/components/advanced-entity/managementListStyles';

export function ProjectSpaceManagementPage() {
    const [primaryActionHost, setPrimaryActionHost] = useState<HTMLDivElement | null>(null);
    const [searchParams, setSearchParams] = useSearchParams();
    const currentUser = useCurrentUserStore((s) => s.user);
    const { data: spacesData, isFetching: isSpacesFetching } = useSpacesQuery({ page: 1, pageSize: 100 });
    const selectedSpaceId = searchParams.get('spaceId');
    const selectedSpace = (spacesData?.list ?? []).find((space) => space.id === selectedSpaceId) ?? spacesData?.list?.[0];
    const visibility = getSpaceManagementVisibility(currentUser, selectedSpace);
    const repositoryOnly = visibility.businessLines === 'repository';
    const requestedTab = searchParams.get('tab');
    const activeTabKey = resolveSpaceManagementTab(requestedTab, visibility);
    // 面板首次切到时才挂载，之后保持挂载，切回来保留搜索词和展开状态。
    const visitedTabsRef = useRef(new Set<SpaceManagementTab>());
    if (activeTabKey) visitedTabsRef.current.add(activeTabKey);

    useEffect(() => {
        if (!activeTabKey || searchParams.get('tab') === activeTabKey) return;
        const nextParams = new URLSearchParams(searchParams);
        nextParams.set('tab', activeTabKey);
        setSearchParams(nextParams, { replace: true });
    }, [activeTabKey, searchParams, setSearchParams]);

    const tabItems = useMemo(() => [
        ...(visibility.businessLines === 'hidden' ? [] : [{
            key: 'business-lines' as const,
            label: '业务线配置',
            children: <BusinessLinesPage repositoryOnly={repositoryOnly} />,
        }]),
        ...(visibility.groups ? [{
            key: 'groups' as const,
            label: '群组配置',
            children: <GroupsPage />,
        }] : []),
        ...(visibility.templates
            ? [{
                key: 'templates' as const,
                label: '模板管理',
                children: <ProjectSpaceTemplatesPage />,
            }]
            : []),
    ], [repositoryOnly, visibility.businessLines, visibility.groups, visibility.templates]);

    const handleTabChange = (key: string | null) => {
        if (!key) return;
        const nextParams = new URLSearchParams(searchParams);
        nextParams.set('tab', resolveSpaceManagementTab(key, visibility) ?? key);
        setSearchParams(nextParams, { replace: true });
    };

    const renderFrame = (content: ReactNode) => (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <PageHeader title="空间配置" showIcon={false} variant="management" className={styles.header} />
                <div className={`flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden ${styles.body}`}>
                    {content}
                </div>
            </div>
        </div>
    );

    if (isSpacesFetching && !spacesData) return renderFrame(<ManagementListCardSkeleton />);
    if (!activeTabKey) {
        const suffix = selectedSpace?.id ? `?spaceId=${encodeURIComponent(selectedSpace.id)}` : '';
        return <Navigate to={`/project-space/projects${suffix}`} replace />;
    }

    return renderFrame(
        <>
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2">
                <Tabs
                    type="primary"
                    size={MANAGEMENT_PRIMARY_TAB_SIZE}
                    value={activeTabKey}
                    removeTabsPx
                    removeAnimation
                    classNames={MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES}
                    className="shrink-0"
                    onChange={handleTabChange}
                >
                    <Tabs.List>
                        {tabItems.map((item) => (
                            <Tabs.Tab key={item.key} value={item.key}>
                                {item.label}
                            </Tabs.Tab>
                        ))}
                    </Tabs.List>
                </Tabs>
                <div ref={setPrimaryActionHost} className="ms-auto flex items-center gap-2" />
            </div>
            {tabItems.filter((item) => visitedTabsRef.current.has(item.key)).map((item) => (
                <div
                    key={item.key}
                    role="tabpanel"
                    aria-label={item.label}
                    className={item.key === activeTabKey ? 'mt-3 flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto' : 'hidden'}
                >
                    <ManagementPrimaryActionContext.Provider value={{ target: primaryActionHost, active: item.key === activeTabKey }}>
                        {item.children}
                    </ManagementPrimaryActionContext.Provider>
                </div>
            ))}
        </>,
    );
}
