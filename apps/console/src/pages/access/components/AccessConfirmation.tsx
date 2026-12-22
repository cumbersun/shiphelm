import { useState } from 'react';
import type { Member } from '@/lib/types';
import { api } from '@/lib/api';
import { Dialog } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { businessModules } from '@/modules/registry';
export function AccessConfirmation({
    member,
    onClose,
    onSaved,
}: {
    member: Member;
    onClose: () => void;
    onSaved: () => Promise<void>;
}) {
    const [open, setOpen] = useState(true);
    const revoke = member.status === 'active';
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const save = async () => {
        if (busy) return;
        setBusy(true);
        try {
            await api.update(member.user.id, {
                role: member.role,
                status: revoke ? 'disabled' : 'active',
                moduleKeys: member.moduleKeys,
                expectedVersion: member.version,
            });
            await onSaved();
            setOpen(false);
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setBusy(false);
        }
    };
    return (
        <Dialog
            open={open}
            onAfterClose={onClose}
            busy={busy}
            dismissOnOutside={false}
            onOpenChange={(open) => {
                if (!open && !busy) setOpen(false);
            }}
            title={revoke ? '撤销后台访问？' : '恢复后台访问？'}
            description={`${member.user.name || member.user.accountLabel}：此操作仅影响内部后台，保留 Codrive 产品账号及原有权限。`}
        >
            <p className="mb-5 text-reading">
                {revoke
                    ? '撤销后，下次后台请求将被拒绝。历史授权和操作记录会保留。'
                    : `恢复身份：${member.role === 'admin' ? '后台管理员，拥有全部模块权限' : '普通成员'}。普通成员授权：${
                          businessModules
                              .filter((m) => member.moduleKeys.includes(m.key))
                              .map((m) => m.title)
                              .join('、') || '无'
                      }`}
            </p>
            {error && (
                <p role="alert" className="mb-4 text-body text-destructive">
                    {error}。请关闭并刷新列表后核对。
                </p>
            )}
            <div className="flex justify-end gap-2">
                <Button variant="secondary" disabled={busy} onClick={() => setOpen(false)}>
                    取消
                </Button>
                <Button
                    variant={revoke ? 'destructive' : 'default'}
                    className="min-w-24"
                    aria-busy={busy}
                    disabled={busy || !!error}
                    onClick={save}
                >
                    {busy ? '处理中…' : revoke ? '确认撤销' : '确认恢复'}
                </Button>
            </div>
        </Dialog>
    );
}
