import { useState, type RefObject } from 'react';
import { IconLogout } from '@/components/ui/icons';
import { Button } from './ui/button';
import { Dialog } from './ui/dialog';
export function LogoutButton({ label = '退出登录' }: { label?: string }) {
    const [open, setOpen] = useState(false);
    return (
        <>
            <Button variant="subtle" onClick={() => setOpen(true)}>
                <IconLogout />
                {label}
            </Button>
            <LogoutDialog open={open} onOpenChange={setOpen} />
        </>
    );
}
export function LogoutDialog({
    open,
    onOpenChange,
    returnFocusRef,
}: {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    returnFocusRef?: RefObject<HTMLElement>;
}) {
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const logout = async () => {
        if (busy) return;
        setBusy(true);
        setError('');
        try {
            const response = await fetch('/api/auth/logout', {
                method: 'POST',
                credentials: 'include',
            });
            if (!response.ok) throw new Error('退出失败，请重试');
            window.location.assign('/login?redirect=%2Fconsole%2F');
        } catch (e) {
            setError((e as Error).message);
            setBusy(false);
        }
    };
    return (
        <Dialog
            open={open}
            onOpenChange={onOpenChange}
            busy={busy}
            returnFocusRef={returnFocusRef}
            title="退出当前账号？"
            description="后台与 Codrive 共用账号会话，退出后，同一浏览器中的 Codrive 也需要重新登录。"
        >
            {error && (
                <p role="alert" className="mb-4 text-body text-destructive">
                    {error}
                </p>
            )}
            <div className="flex justify-end gap-2">
                <Button
                    variant="secondary"
                    disabled={busy}
                    onClick={() => onOpenChange(false)}
                >
                    取消
                </Button>
                <Button disabled={busy} onClick={logout}>
                    {busy ? '正在退出…' : '确认退出'}
                </Button>
            </div>
        </Dialog>
    );
}
