import { PersonLabel } from '@/components/ui/user-avatar';
import { RequiredMark } from '@/components/ui/required-mark';
import { roleOptions, accessStatusOptions } from '../constant';
import { IconStack2 } from '@/components/ui/icons';
import { useRef, useState } from 'react';
import { api, ApiError } from '@/lib/api';
import type { Member, Mutation, Role, Status, User } from '@/lib/types';
import { Select } from '@/components/ui/select';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { useUnsavedChanges } from '@/components/forms/useUnsavedChanges';
import { DiscardChangesDialog } from '@/components/forms/DiscardChangesDialog';
import { MemberSaveFeedback } from './MemberSaveFeedback';
import { UserPicker } from '@/components/users/UserPicker';
import { ModuleFields } from './ModuleFields';
export function MemberForm({
    member,
    onClose,
    onSaved,
    onExisting,
}: {
    member?: Member;
    onClose: () => void;
    onSaved: () => Promise<void>;
    onExisting: (member: Member) => void;
}) {
    const [open, setOpen] = useState(true);
    const firstField = useRef<HTMLInputElement | HTMLButtonElement>(null);
    const [searchQuery, setSearchQuery] = useState('');
    const [user, setUser] = useState<User | undefined>(member?.user);
    const [input, setInput] = useState<Mutation>({
        role: member?.role ?? 'member',
        status: member?.status ?? 'active',
        moduleKeys: member?.moduleKeys ?? [],
        expectedVersion: member?.version ?? 0,
    });
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [needsReload, setNeedsReload] = useState(false);
    const [latest, setLatest] = useState<Member>();
    const dirty =
        user?.id !== member?.user.id ||
        !!searchQuery.trim() ||
        input.role !== (member?.role ?? 'member') ||
        input.status !== (member?.status ?? 'active') ||
        [...input.moduleKeys].sort().join(',') !==
            [...(member?.moduleKeys ?? [])].sort().join(',');
    const guard = useUnsavedChanges(dirty, busy);
    const requestClose = () => guard.requestLeave(() => setOpen(false));
    const save = async (event: React.FormEvent) => {
        event.preventDefault();
        if (!user || busy || needsReload) return;
        setBusy(true);
        setError('');
        try {
            if (member) await api.update(user.id, input);
            else await api.create(user.id, input);
            await onSaved();
            setOpen(false);
        } catch (e) {
            const err = e as ApiError;
            setError(err.message);
            setNeedsReload(err.status === 0 || err.status === 409);
        } finally {
            setBusy(false);
        }
    };
    const reload = async () => {
        if (!user) return;
        setBusy(true);
        try {
            const result = await api.members(
                new URLSearchParams({ q: user.accountLabel }).toString(),
            );
            const current = result.items.find(
                (item) => item.user.id === user.id,
            );
            setLatest(current);
            if (!current && !member) setNeedsReload(false);
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setBusy(false);
        }
    };
    return (
        <>
            <Dialog
                open={open}
                onAfterClose={onClose}
                onOpenChange={(open) => {
                    if (!open) requestClose();
                }}
                title={member ? '编辑后台权限' : '添加后台成员'}
                description="仅影响内部后台访问，不改变 Codrive 产品账号和业务权限。"
                sheet
                dismissOnOutside={false}
                busy={busy}
                initialFocusRef={firstField}
            >
                <form onSubmit={save} aria-busy={busy}>
                    <fieldset disabled={busy} className="min-w-0 space-y-5">
                        {member ? (
                            <div className="rounded-lg bg-muted/40 p-4">
                                <p className="text-body font-medium">
                                    <PersonLabel name={member.user.name || member.user.accountLabel} avatarUrl={member.user.avatarUrl} />
                                </p>
                                <p className="muted-text mt-1 break-all text-caption">
                                    {member.user.accountLabel}
                                </p>
                            </div>
                        ) : (
                            <UserPicker required
                                value={user}
                                query={searchQuery}
                                onQueryChange={setSearchQuery}
                                inputRef={
                                    firstField as React.RefObject<HTMLInputElement>
                                }
                                onChange={setUser}
                                onExisting={async (selected) => {
                                    setBusy(true);
                                    try {
                                        const result = await api.members(
                                            new URLSearchParams({
                                                q: selected.accountLabel,
                                            }).toString(),
                                        );
                                        const found = result.items.find(
                                            (item) =>
                                                item.user.id === selected.id,
                                        );
                                        if (found) {
                                            if (
                                                input.role !== 'member' ||
                                                input.moduleKeys.length
                                            )
                                                guard.requestLeave(() =>
                                                    onExisting(found),
                                                );
                                            else onExisting(found);
                                        } else
                                            setError(
                                                '未找到该成员，请刷新列表后重试',
                                            );
                                    } catch (e) {
                                        setError((e as Error).message);
                                    } finally {
                                        setBusy(false);
                                    }
                                }}
                            />
                        )}
                        <div>
                            <label
                                htmlFor="member-role"
                                className="field-label"
                            >
                                后台身份<RequiredMark />
                            </label>
                            <Select
                                id="member-role" aria-required="true"
                                ref={
                                    member
                                        ? (firstField as React.RefObject<HTMLButtonElement>)
                                        : undefined
                                }
                                disabled={busy}
                                value={input.role}
                                onValueChange={(role) =>
                                    setInput({ ...input, role: role as Role })
                                }
                                options={[...roleOptions].reverse()}
                            />
                        </div>
                        {member && (
                            <div>
                                <label
                                    htmlFor="member-status"
                                    className="field-label"
                                >
                                    访问状态<RequiredMark />
                                </label>
                                <Select
                                    id="member-status" aria-required="true"
                                    disabled={busy}
                                    value={input.status}
                                    onValueChange={(status) =>
                                        setInput({
                                            ...input,
                                            status: status as Status,
                                        })
                                    }
                                    options={accessStatusOptions}
                                />
                            </div>
                        )}
                        <ModuleFields
                            role={input.role}
                            value={input.moduleKeys}
                            onChange={(moduleKeys) =>
                                setInput({ ...input, moduleKeys })
                            }
                        />
                        <MemberSaveFeedback
                            error={error}
                            needsReload={needsReload}
                            latest={latest}
                            busy={busy}
                            onReload={reload}
                            onLoadLatest={() => {
                                if (!latest) return;
                                if (!member) {
                                    onExisting(latest);
                                    return;
                                }
                                setInput({
                                    role: latest.role,
                                    status: latest.status,
                                    moduleKeys: latest.moduleKeys,
                                    expectedVersion: latest.version,
                                });
                                setNeedsReload(false);
                                setError('');
                                setLatest(undefined);
                            }}
                        />
                        {!user && (
                            <p className="muted-text text-body">
                                请先搜索并选择用户，再保存权限。
                            </p>
                        )}
                        <div className="sticky bottom-0 flex justify-end gap-2 surface-overlay py-3">
                            <Button
                                size="form"
                                type="button"
                                variant="secondary"
                                disabled={busy}
                                onClick={requestClose}
                            >
                                取消
                            </Button>
                            <Button
                                size="form"
                                type="submit"
                                className="min-w-24"
                                aria-busy={busy}
                                disabled={!user || busy || needsReload}
                            >
                                {busy ? '保存中…' : '保存'}
                            </Button>
                        </div>
                    </fieldset>
                </form>
            </Dialog>
            <DiscardChangesDialog
                open={!!guard.pending}
                onContinue={guard.cancel}
                onDiscard={guard.discard}
            />
        </>
    );
}
