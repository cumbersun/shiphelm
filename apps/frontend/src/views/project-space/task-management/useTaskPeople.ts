import { useMemo, useRef, useState } from 'react';
import { useDebounce } from 'ahooks';
import { useUsersQuery } from '@/api/requirementApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { TaskContext, TaskOptions, TaskPerson } from './taskManagementModel';

export function useTaskPeople(context: TaskContext, selectedIds: string[], taskPeople: TaskPerson[] = []) {
    const [search, onSearch] = useState('');
    const keyword = useDebounce(search, { wait: 300 }).trim();
    const query = useUsersQuery(keyword ? { status: 'ACTIVE', keyword } : { status: 'ACTIVE', page: 1, pageSize: 200 });
    const currentUser = useCurrentUserStore(state => state.user);
    const cache = useRef(new Map<string, TaskOptions['users'][number]>());
    const current = { value: context.userId, label: context.userName, avatarUrl: currentUser?.avatarUrl || cache.current.get(context.userId)?.avatarUrl };
    if (current.value) cache.current.set(current.value, current);
    const result = query.data?.list.map(user => ({ value: user.id, label: user.username || user.userKey || user.id, avatarUrl: user.avatarUrl || undefined })) ?? [];
    result.forEach(user => cache.current.set(user.value, user));
    const embedded = useMemo(() => taskPeople.map(person => ({ value: person.value, label: person.label || person.value, avatarUrl: person.avatarUrl })), [taskPeople]);
    embedded.forEach(user => cache.current.set(user.value, user));
    const merged = new Map<string, TaskOptions['users'][number]>(result.map(user => [user.value, user]));
    for (const user of embedded) {
        const fallback = merged.get(user.value);
        merged.set(user.value, {
            value: user.value,
            label: user.label === user.value ? fallback?.label || user.value : user.label,
            avatarUrl: user.avatarUrl || fallback?.avatarUrl,
        });
    }
    for (const id of [context.userId, ...selectedIds]) {
        if (id && !merged.has(id)) merged.set(id, cache.current.get(id) ?? { value: id, label: id, avatarUrl: undefined });
    }
    return { options: [...merged.values()], onSearch, loading: query.isFetching, error: query.isError ? '人员加载失败，请重试' : '', retry: () => { void query.refetch(); } };
}
