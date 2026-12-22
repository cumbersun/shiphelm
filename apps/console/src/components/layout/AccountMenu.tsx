import { UserAvatar } from '@/components/ui/user-avatar';
import { OptionLabel } from '@/components/ui/option-label';
import { roleOptions } from '@/pages/access/constant';
import { useRef, useState } from 'react';
import {
    IconExternalLink,
    IconLogout,
} from '@/components/ui/icons';
import {
    DropdownMenu,
    DropdownMenuTrigger,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
} from '@/components/ui/dropdown-menu';
import { useSession } from '@/app/session';
import { LogoutDialog } from '@/components/LogoutButton';
import { ThemeMenuItem, useConsoleTheme } from '@/components/theme/ThemeMenuItem';
import { cn } from '@/lib/utils';
export function AccountMenu({ collapsed = false }: { collapsed?: boolean }) {
    const { me } = useSession();
    const name = me.user.name || me.user.accountLabel;
    const trigger = useRef<HTMLButtonElement>(null);
    const [logoutOpen, setLogoutOpen] = useState(false);
    const [copyStatus, setCopyStatus] = useState('');
    const { theme, toggle } = useConsoleTheme();
    return (
        <>
            <DropdownMenu onOpenChange={() => setCopyStatus('')}>
                <DropdownMenuTrigger
                    ref={trigger}
                    aria-label={`账号：${name}`}
                    title={collapsed ? name : undefined}
                    className={cn(
                        'account-menu-trigger flex button-default min-w-0 items-center gap-2 control-button rounded-md border-0 px-1 text-ui transition-colors',
                        !collapsed && 'flex-1',
                    )}
                >
                    <UserAvatar user={me.user} />
                    {!collapsed && (
                        <>
                            <span className="min-w-0 flex-1 truncate text-left">
                                {name}
                            </span>
                        </>
                    )}
                </DropdownMenuTrigger>
                <DropdownMenuContent
                    className="w-72 max-w-[calc(100vw-1rem)]"
                    side="top"
                    align="start"
                    onCloseAutoFocus={(event) => {
                        if (logoutOpen) event.preventDefault();
                    }}
                >
                    <DropdownMenuLabel className="select-text px-2 py-2 [overflow-wrap:anywhere]">
                        <p className="text-body font-medium">{name}</p>
                        <p className="muted-text mt-1 text-caption">{me.user.accountLabel}</p>
                    </DropdownMenuLabel>
                    <DropdownMenuLabel className="muted-text px-2 pb-2 text-caption">
                        <OptionLabel options={roleOptions} value={me.role} />
                    </DropdownMenuLabel>
                    <DropdownMenuItem onSelect={(event) => {
                        event.preventDefault();
                        void Promise.resolve().then(() => navigator.clipboard.writeText(me.user.accountLabel)).then(() => setCopyStatus('账号已复制'), () => setCopyStatus('复制失败，请手动选择账号复制'));
                    }}>复制账号</DropdownMenuItem>
                    {copyStatus && <p role="status" className="px-2 py-1 text-caption">{copyStatus}</p>}
                    <ThemeMenuItem theme={theme} onToggle={toggle} />
                    <DropdownMenuItem asChild>
                        <a href="/">
                            <IconExternalLink aria-hidden="true" />
                            返回 Codrive
                        </a>
                    </DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => setLogoutOpen(true)}>
                        <IconLogout aria-hidden="true" />
                        退出登录
                    </DropdownMenuItem>
                </DropdownMenuContent>
            </DropdownMenu>
            <LogoutDialog
                open={logoutOpen}
                onOpenChange={setLogoutOpen}
                returnFocusRef={trigger}
            />
        </>
    );
}
