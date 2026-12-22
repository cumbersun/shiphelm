import { useEffect, useRef, useState } from 'react';
import { useInfiniteQuery } from '@tanstack/react-query';
import { Button } from '@gate/gate-ui';
import { SidebarUserSelect } from '@/ui/SidebarUserSelect';
import { EmptyState } from '@/ui/EmptyState';
import { searchAcceptanceReviewers, type AcceptanceReviewer } from '@/api/productAcceptanceReviewApi';

/** Manager-only account directory shared by unpublished repairs and task transfer. */
export function AcceptanceReviewerSelect({userId, value, onChange, disabled, onForbidden, excludeUserIds = []}: {userId: string; value: string | null; onChange: (value: string | null) => void; disabled?: boolean; onForbidden?: () => void; excludeUserIds?: string[]}) {
    const [search, setSearch] = useState('');
    const [keyword, setKeyword] = useState('');
    const remembered = useRef(new Map<string, AcceptanceReviewer>());
    useEffect(() => { const timer = window.setTimeout(() => setKeyword(search.trim()), 250); return () => window.clearTimeout(timer); }, [search]);
    const people = useInfiniteQuery({queryKey: ['acceptance-management', userId, 'reviewers', keyword], initialPageParam: undefined as string | undefined, queryFn: ({pageParam, signal}) => searchAcceptanceReviewers({keyword, cursor: pageParam, pageSize: 25}, signal), getNextPageParam: last => last.hasMore ? last.nextCursor : undefined, retry: false});
    const forbidden = (people.error as {status?: number})?.status === 403;
    useEffect(() => { if (forbidden) onForbidden?.(); }, [forbidden]);
    const choices = forbidden ? [] : (people.data?.pages.flatMap(page => page.items) ?? []).filter(person => !excludeUserIds.includes(person.value));
    for (const person of choices) remembered.current.set(person.value, person);
    if (!forbidden && value && !excludeUserIds.includes(value) && !choices.some(person => person.value === value) && remembered.current.has(value)) choices.push(remembered.current.get(value)!);
    return <>
        <SidebarUserSelect aria-label="实际复核人" value={value} data={choices} disabled={disabled || people.isError} loading={people.isFetching} onSearchChange={setSearch} onChange={onChange} nothingFound={<EmptyState variant="compact" label="暂无匹配人员" />} clearable={false} />
        {people.isError && <div role="alert">{people.error instanceof Error ? people.error.message : '人员查询失败'}<Button size="xs" type="text" onClick={() => void people.refetch()}>重试人员查询</Button></div>}
        {people.hasNextPage && <Button size="xs" disabled={people.isFetchingNextPage || disabled} onClick={() => void people.fetchNextPage()}>加载更多人员</Button>}
    </>;
}
