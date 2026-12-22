import { Outlet } from 'react-router-dom';
import { adminCenterNav } from '@/views/navigation';

/**
 * 管理中心二级菜单已下线（导航走主侧栏「系统管理」分组）。
 * 保留为空组件，兼容各管理页历史调用点，无需逐个修改页面。
 */
export function AdminSidebarToggle() {
    return null;
}

/** 页面标题图标：复用主侧栏「系统管理」对应子项的图标，保证标题与菜单一致。 */
export function AdminTitleIcon({ itemKey }: { itemKey: string }) {
    const icon = adminCenterNav.items.find((item) => item.key === itemKey)?.icon;
    if (!icon) return null;
    return (
        <span className="inline-flex h-5 w-5 shrink-0 items-center justify-center text-[var(--app-accent)] [&_svg]:!h-[18px] [&_svg]:!w-[18px] [&_path]:!opacity-100 [&_g]:!opacity-100">
            {icon}
        </span>
    );
}

/**
 * 管理中心外壳：内层二级边栏已下线，右侧 Outlet 全宽渲染。
 */
export function AdminLayout() {
    return (
        <div className="flex min-h-0 w-full flex-1 flex-col overflow-y-auto">
            <Outlet />
        </div>
    );
}
