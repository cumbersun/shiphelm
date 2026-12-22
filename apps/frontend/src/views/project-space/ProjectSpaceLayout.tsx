import { useCallback, useEffect, useState } from 'react';
import { Outlet, useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { useSpacesQuery } from '@/api/spaceApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { readSelectedProjectSpaceId, saveSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import { getSpaceConfigurationAccess } from '@/utils/spaceOwnerAccess';

/**
 * 项目空间外壳：内层二级边栏已下线——导航走主侧栏「空间」分组，工作空间切换走主侧栏空间下拉。
 * 这里仅保留 spaceId 同步（URL / 本地存储 / 各子页共享）与权限重定向，右侧 Outlet 全宽渲染。
 */
export function ProjectSpaceLayout() {
    const navigate = useNavigate();
    const location = useLocation();
    const currentUser = useCurrentUserStore((s) => s.user);
    const [searchParams, setSearchParams] = useSearchParams();
    const { data: spacesData, isFetching: isSpacesFetching } = useSpacesQuery({ page: 1, pageSize: 100 });
    const spaces = spacesData?.list ?? [];
    const [selectedSpaceId, setSelectedSpaceId] = useState(() => searchParams.get('spaceId') ?? readSelectedProjectSpaceId());

    const selectedSpaceValue = spaces.some((space) => space.id === selectedSpaceId) ? selectedSpaceId : spaces[0]?.id;
    const selectedSpace = spaces.find((space) => space.id === selectedSpaceValue);
    const canViewSelectedSpaceConfig = getSpaceConfigurationAccess(currentUser, selectedSpace) !== 'none';

    // 同步 spaceId 到 URL / 本地存储（与主侧栏空间下拉、各子页共享同一份）
    useEffect(() => {
        if (isSpacesFetching) return;

        const firstAuthorizedSpaceId = spaces[0]?.id ?? '';
        if (!firstAuthorizedSpaceId) {
            if (selectedSpaceId) {
                setSelectedSpaceId('');
            }
            saveSelectedProjectSpaceId('');
            return;
        }

        const spaceIdFromUrl = searchParams.get('spaceId') ?? '';
        const urlSpaceAllowed = spaces.some((space) => space.id === spaceIdFromUrl);
        // A task member can follow a single-task link without that space
        // appearing in the general (paginated) space list. Keep its route
        // context until the drawer closes; the task API still authorizes it.
        // Do not persist an unlisted space as the global selection.
        const linkedTask = location.pathname === '/project-space/tasks' && Boolean(searchParams.get('independentTask')?.trim());
        if (linkedTask && spaceIdFromUrl && !urlSpaceAllowed) return;
        const savedSpaceId = readSelectedProjectSpaceId();
        const savedSpaceAllowed = spaces.some((space) => space.id === savedSpaceId);
        const nextSpaceId = urlSpaceAllowed ? spaceIdFromUrl : (savedSpaceAllowed ? savedSpaceId : firstAuthorizedSpaceId);

        if (nextSpaceId !== selectedSpaceId) {
            setSelectedSpaceId(nextSpaceId);
        }
        if (savedSpaceId !== nextSpaceId) {
            saveSelectedProjectSpaceId(nextSpaceId);
        }
        if (spaceIdFromUrl !== nextSpaceId) {
            const nextParams = new URLSearchParams(searchParams);
            nextParams.set('spaceId', nextSpaceId);
            setSearchParams(nextParams, { replace: true });
        }
    }, [isSpacesFetching, location.pathname, searchParams, selectedSpaceId, setSearchParams, spaces]);

    const navigateInSpace = useCallback((path: string, options?: { replace?: boolean }) => {
        const suffix = selectedSpaceValue ? `?spaceId=${encodeURIComponent(selectedSpaceValue)}` : '';
        navigate(`${path}${suffix}`, options);
    }, [navigate, selectedSpaceValue]);

    // 非空间管理员访问空间配置 / 模板时，重定向回项目
    useEffect(() => {
        if (isSpacesFetching) return;
        const isRestrictedPath = location.pathname.includes('/space-management') || location.pathname.includes('/templates');
        if (!isRestrictedPath || canViewSelectedSpaceConfig) return;
        navigateInSpace('/project-space/projects', { replace: true });
    }, [canViewSelectedSpaceConfig, isSpacesFetching, location.pathname, navigateInSpace]);

    return (
        <div className="flex min-h-0 w-full flex-1 flex-col overflow-y-auto">
            <Outlet />
        </div>
    );
}
