import type { ReactNode } from 'react';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useNavigate, useLocation } from 'react-router-dom';
import type { Identity, PublicConfig } from './types';

export function HarnessNavigation({identity, config, children}: {identity: Identity; config: PublicConfig; children: ReactNode}) {
    const {pathname, search} = useLocation();
    const navigate = useNavigate();
    const space = new URLSearchParams(search).get('spaceId');
    const suffix = space ? `?${new URLSearchParams({spaceId: space})}` : '';
    const items = [
        {path: '/harness', label: '专家'},
        {path: '/harness/trial', label: '对话试用'},
        ...(config.skillsEnabled ? [{path: '/harness/skills', label: 'Skill 库'}] : []),
        ...(identity.role !== 'viewer' && config.systemMcpsEnabled ? [{path: '/harness/mcps', label: 'MCP 管理'}] : []),
        {path: '/harness/access', label: '资产权限'},
    ];
    const currentPath = pathname.replace(/\/$/, '');
    const active = items.find(item => item.path === currentPath)?.path ?? '/harness';
    const go = (path: string) => navigate(path + suffix);
    return <Tabs value={active} activationMode="manual" onValueChange={go}>
        <TabsList aria-label="Harness 管理" className="mb-4 max-w-full flex-wrap">
            {items.map(item => <TabsTrigger key={item.path} value={item.path}
                onClick={() => { if (item.path === active && currentPath !== active) go(active); }}>
                {item.label}
            </TabsTrigger>)}
        </TabsList>
        <TabsContent value={active}>{children}</TabsContent>
    </Tabs>;
}
