import { NavLink } from 'react-router-dom';
import { IconLayoutSidebar } from '@/components/ui/icons';
import { IconButton } from '@/components/ui/icon-button';
import { useSession } from '@/app/session';
import { visibleModules } from '@/modules/registry';
import { cn } from '@/lib/utils';
import { ScrollArea } from '@/components/ui/scroll-area';
import { AccountMenu } from './AccountMenu';
export function Sidebar({ collapsed, close, onToggle }: { collapsed: boolean; close: () => void; onToggle?: () => void }) {
    const { me } = useSession();
    const items = visibleModules(me).filter(item => item.key !== 'releases');
    return (
        <aside className="flex h-full min-h-0 w-full flex-col bg-sidebar">
            <div className={cn('console-header grid shrink-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2 px-2', collapsed && 'grid-cols-1 justify-items-center px-0', !onToggle && 'pr-16')}>
                {!collapsed && <div className="flex min-w-0 flex-1 items-center gap-2">
                    <img src={`${import.meta.env.BASE_URL}console-mark.svg`} alt="" className="size-5 shrink-0" />
                    <span className="truncate text-ui font-semibold tracking-tight">Codrive Console</span>
                </div>}
                {onToggle && <IconButton className="sidebar-toggle self-center" variant="subtle" label={collapsed ? '展开侧栏' : '折叠侧栏'} aria-expanded={!collapsed} aria-controls="desktop-sidebar" onClick={onToggle}>
                    <IconLayoutSidebar aria-hidden="true" />
                </IconButton>}
            </div>
            <ScrollArea label="侧栏菜单" className="min-h-0 flex-1">
                <nav className="space-y-4 px-2 py-2" aria-label="后台导航">
                    {['信息内容', '反馈分析', 'AI能力', '内部工具', '后台管理'].map((group) => {
                        const children = items.filter((item) => item.group === group);
                        if (!children.length) return null;
                        return (
                            <div key={group}>
                                {!collapsed && <div className="muted-text mb-1.5 px-2 text-caption">{group}</div>}
                                <div className="space-y-0.5">
                                    {children.map((item) => (
                                        <NavLink key={item.key} to={item.path} data-planned={item.planned || undefined} end={item.key !== 'harness'} title={collapsed ? [item.title, item.planned && '待建设'].filter(Boolean).join(' · ') : undefined} onClick={close}
                                            className={({ isActive }) => cn('sidebar-link flex items-center gap-2 rounded-md px-2 text-ui transition-colors', collapsed && 'justify-center px-0', isActive ? 'font-medium' : !item.planned && 'muted-text')}>
                                            <item.icon />
                                            <span className={collapsed ? 'sr-only' : 'truncate'}>{item.title}</span>
                                            {item.planned && <span className={collapsed ? 'sr-only' : 'sidebar-planned-tag'}>待建设</span>}
                                        </NavLink>
                                    ))}
                                </div>
                            </div>
                        );
                    })}
                </nav>
            </ScrollArea>
            <div className={cn('flex shrink-0 items-center p-2', collapsed && 'justify-center')}>
                <AccountMenu collapsed={collapsed} />
            </div>
        </aside>
    );
}
