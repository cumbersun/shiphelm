import { roleOptions, accessStatusOptions } from './constant';
import { Input } from '@/components/ui/input';
import { IconSearch, IconStack2 } from '@/components/ui/icons';
import { Select } from '@/components/ui/select';
import { useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { IconPlus, IconRefresh } from '@/components/ui/icons';
import { api } from '@/lib/api';
import type { Member } from '@/lib/types';
import { useResource } from '@/lib/useResource';
import { useSession } from '@/app/session';
import { Button } from '@/components/ui/button';
import { IconButton } from '@/components/ui/icon-button';
import { Pagination } from '@/components/ui/pagination';
import { PageHeader } from '@/components/layout/PageHeader';
import { EmptyState, ErrorState, PageSkeleton } from '@/components/states';
import { MemberTable } from './components/MemberTable';
import { MemberForm } from './components/MemberForm';
import { AccessConfirmation } from './components/AccessConfirmation';
export default function AccessPage() {
    const { refresh: refreshSession } = useSession();
    const [params, setParams] = useSearchParams();
    const filters = {
        q: params.get('q') ?? '',
        role: ['admin', 'member'].includes(params.get('role') ?? '')
            ? params.get('role')!
            : '',
        status: ['active', 'disabled'].includes(params.get('status') ?? '')
            ? params.get('status')!
            : '',
    };
    const setFilters = (next: typeof filters) =>
        setParams(
            Object.fromEntries(
                Object.entries(next).filter(([, value]) => value),
            ),
        );
    const pageValue = Number(params.get('page') ?? 1);
    const page =
        Number.isSafeInteger(pageValue) && pageValue > 0 ? pageValue : 1;
    const setPage = (next: number) =>
        setParams({ ...filters, page: String(next) });
    const [notice, setNotice] = useState('');
    const [draft, setDraft] = useState(filters);
    useEffect(() => setDraft({ q: filters.q, role: filters.role, status: filters.status }), [filters.q, filters.role, filters.status]);
    const pending = Object.keys(filters).some((key) => draft[key as keyof typeof draft].trim() !== filters[key as keyof typeof filters]);
    const [editing, setEditing] = useState<Member | 'new'>();
    const [toggling, setToggling] = useState<Member>();
    const query = new URLSearchParams({
        ...filters,
        page: String(page),
    }).toString();
    const { data, error, loading, refresh } = useResource(
        () => api.members(query),
        query,
    );
    useEffect(() => {
        if (!data || loading) return;
        const lastPage = Math.max(1, Math.ceil(data.total / 20));
        if (page > lastPage)
            setParams(
                {
                    ...Object.fromEntries(new URLSearchParams(query)),
                    page: String(lastPage),
                },
                { replace: true },
            );
    }, [data, loading, page, query, setParams]);
    const saved = async () => {
        setNotice('权限设置已保存');
        await refreshSession();
        await refresh();
    };
    return (
        <>
            <PageHeader
                title="人员权限"
                action={
                    <Button
                        size="sm"
                        onClick={() => {
                            setNotice('');
                            setEditing('new');
                        }}
                    >
                        <IconPlus aria-hidden="true" />
                        添加成员
                    </Button>
                }
            />
            <form
                className="page-toolbar"
                onSubmit={(e) => {
                    e.preventDefault();
                    if (pending && !loading) setFilters({ ...draft, q: draft.q.trim() });
                }}
            >
                <div className="search-control flex w-full max-w-xs items-center rounded-md pl-2.5">
                    <IconSearch aria-hidden="true" />
                    <Input
                    onKeyDown={(event) => {
                        if (
                            event.key === 'Enter' &&
                            (event.nativeEvent.isComposing ||
                                event.keyCode === 229)
                        )
                            event.preventDefault();
                    }}
                    aria-label="搜索成员"
                    placeholder="搜索姓名或账号"
                    value={draft.q}
                    onChange={(e) => setDraft({ ...draft, q: e.target.value })}
                    />
                </div>
                <Select
                    aria-label="后台身份筛选"
                    className="w-auto"
                    value={draft.role}
                    onValueChange={(role) => {
                        setDraft({ ...draft, role });
                    }}
                    options={[{value:'',label:'全部身份',icon:IconStack2},...roleOptions]}
                />
                <Select
                    aria-label="访问状态筛选"
                    className="w-auto"
                    value={draft.status}
                    onValueChange={(status) => {
                        setDraft({ ...draft, status });
                    }}
                    options={[{value:'',label:'全部状态',icon:IconStack2},...accessStatusOptions]}
                />
                <Button type="submit" variant={pending ? 'default' : 'secondary'} disabled={loading || !pending}>筛选</Button>
                <Button
                    type="button"
                    variant="subtle"
                    disabled={!Object.values(draft).some(Boolean) && !Object.values(filters).some(Boolean)}
                    onClick={() => {
                        setFilters({ q: '', role: '', status: '' });
                        setDraft({ q: '', role: '', status: '' });
                    }}
                >
                    清除
                </Button>
                <IconButton
                    type="button"
                    variant="subtle"
                    label={loading && data ? '刷新中…' : '刷新'}
                    onClick={refresh}
                    disabled={loading}
                    aria-busy={loading}
                >
                    <IconRefresh
                        aria-hidden="true"
                        className={loading ? 'animate-spin' : undefined}
                    />
                </IconButton>
            </form>
            {notice && (
                <p
                    role="status"
                    className="mb-4 rounded-md bg-muted px-4 py-3 text-body"
                >
                    {notice}
                </p>
            )}
            {error && data && (
                <p role="alert" className="mb-4 text-body text-destructive">
                    刷新失败，当前显示上次加载的数据。{error.message}
                    <Button variant="subtle" onClick={refresh}>
                        重试
                    </Button>
                </p>
            )}
            {loading && !data ? (
                <PageSkeleton variant="table" />
            ) : error && !data ? (
                <ErrorState message={error.message} onRetry={refresh} />
            ) : (
                data && (
                    <>
                        {data.items.length ? (
                            <MemberTable
                                members={data.items}
                                edit={(member) => {
                                    setNotice('');
                                    setEditing(member);
                                }}
                                toggle={(member) => {
                                    setNotice('');
                                    setToggling(member);
                                }}
                            />
                        ) : (
                            <EmptyState
                                message={
                                    Object.values(filters).some(Boolean)
                                        ? '未找到匹配的成员，请调整或清除筛选'
                                        : '暂无成员'
                                }
                            />
                        )}
                        <Pagination
                            page={page}
                            total={data.total}
                            onChange={setPage}
                        />
                    </>
                )
            )}
            {editing && (
                <MemberForm
                    key={editing === 'new' ? 'new' : editing.user.id}
                    onExisting={setEditing}
                    member={editing === 'new' ? undefined : editing}
                    onClose={() => setEditing(undefined)}
                    onSaved={saved}
                />
            )}
            {toggling && (
                <AccessConfirmation
                    member={toggling}
                    onClose={() => setToggling(undefined)}
                    onSaved={saved}
                />
            )}
        </>
    );
}
