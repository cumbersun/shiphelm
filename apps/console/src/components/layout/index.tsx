import { useState } from 'react';
import { Outlet } from 'react-router-dom';
import { IconLayoutSidebar } from '@/components/ui/icons';
import { PageHeaderTarget } from './PageHeader';
import { Sidebar } from './Sidebar';
import { readSidebarWidth, SidebarResizeHandle } from './SidebarResizeHandle';
import { IconButton } from '@/components/ui/icon-button';
import { Dialog } from '@/components/ui/dialog';
import { ScrollArea } from '@/components/ui/scroll-area';
export function Layout() {
    const [collapsed, setCollapsed] = useState(false);
    const [width, setWidth] = useState(readSidebarWidth);
    const [mobile, setMobile] = useState(false);
    const [headerTarget, setHeaderTarget] = useState<HTMLDivElement | null>(null);
    return (
        <div className="flex h-full min-w-0 overflow-hidden">
            <div id="desktop-sidebar" className="relative hidden h-full shrink-0 md:block" style={{ width: collapsed ? 56 : width }}>
                <Sidebar collapsed={collapsed} onToggle={() => setCollapsed(!collapsed)} close={() => undefined} />
                {!collapsed && <SidebarResizeHandle width={width} onChange={setWidth} />}
            </div>
            <Dialog open={mobile} onOpenChange={setMobile} title="后台导航" description="选择要访问的页面" sheet navigation>
                <Sidebar collapsed={false} close={() => setMobile(false)} />
            </Dialog>
            <div className="console-workspace flex min-h-0 min-w-0 flex-1 flex-col">
                <header className="console-header console-page-header flex shrink-0 items-center gap-3 bg-background">
                    <IconButton variant="subtle" label="打开导航" className="md:hidden" onClick={() => setMobile(true)}>
                        <IconLayoutSidebar aria-hidden="true" />
                    </IconButton>
                    <div ref={setHeaderTarget} className="flex min-w-0 flex-1" />
                </header>
                <ScrollArea label="页面内容" className="min-h-0 flex-1">
                    <main className="console-page-content w-full min-w-0">
                        <PageHeaderTarget.Provider value={headerTarget}>
                            <Outlet />
                        </PageHeaderTarget.Provider>
                    </main>
                </ScrollArea>
            </div>
        </div>
    );
}
