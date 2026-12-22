import { recordColumns, RecordCells } from '@/components/ui/record-columns';
import { OptionLabel } from '@/components/ui/option-label';
import { actionOptions } from './constant';
import { ScrollArea } from '@/components/ui/scroll-area';
import { useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { api } from '@/lib/api';
import { useResource } from '@/lib/useResource';
import { tableColumns } from '@/lib/table-layout';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { AuditTarget } from './components/AuditPerson';
import { Pagination } from '@/components/ui/pagination';
import { EmptyState, ErrorState, PageSkeleton } from '@/components/states';
import { actionLabels } from './constant';
import { AuditDetail } from './components/AuditDetail';
import { AuditFilters } from './components/AuditFilters';
export default function AuditPage() {
    const [params, setParams] = useSearchParams();
    const filters = new URLSearchParams(
        [...params].filter(([key]) =>
            ['action', 'from', 'to', 'actorId', 'resourceId'].includes(key),
        ),
    ).toString();
    const pageValue = Number(params.get('page') ?? 1);
    const page =
        Number.isSafeInteger(pageValue) && pageValue > 0 ? pageValue : 1;
    const setPage = (next: number) => setParams(`${filters}&page=${next}`);
    const [selected, setSelected] = useState('');
    const query = `${filters}&page=${page}`;
    const { data, error, loading, refresh } = useResource(
        () => api.audits(query),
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
    return (
        <>
            <PageHeader title="操作记录" />
            <AuditFilters loading={loading} onRefresh={refresh}
                initialQuery={filters}
                onApply={(value) => {
                    setParams(value);
                }}
            />
            {error && data && (
                <p role="alert" className="mb-4 text-body text-destructive">
                    刷新失败，当前显示上次加载的数据。{error.message}
                    <Button variant="subtle" onClick={refresh}>
                        重试
                    </Button>
                </p>
            )}
            {loading && !data ? (
                <PageSkeleton variant="table" tableKind="audit" />
            ) : error && !data ? (
                <ErrorState message={error.message} onRetry={refresh} />
            ) : (
                data && (
                    <>
                        {data.items.length ? (
                            <ScrollArea
                                label="操作记录列表"
                                horizontal
                                className="table-wrap"
                            >
                                <table
                                    className="data-table compact-list audit-table"
                                    aria-label="操作记录列表"
                                >
                                    <colgroup>{tableColumns.audit.map((width, index) => <col key={index} style={width ? { width } : undefined} />)}</colgroup>
                                    <thead>
                                        <tr>
                                            {[
                                                '操作类型',
                                                '操作对象',
                                                '变更摘要',
                                                ...recordColumns,
                                                '操作',
                                            ].map((label, i) => (
                                                <th scope="col" key={i} title={label}>
                                                    {label}
                                                </th>
                                            ))}
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {data.items.map((item) => (
                                            <tr key={item.id}>
                                                <td>
                                                    <OptionLabel options={actionOptions} value={item.action} />
                                                </td>
                                                <td title={item.targetLabel}><AuditTarget audit={item} /></td>
                                                <td title={item.summary}>{item.summary}</td>
                                                <RecordCells record={{ createdAt: item.createdAt, createdUser: { name: item.actorLabel, avatarUrl: item.actorAvatarUrl } }} />
                                                <td>
                                                    <Button
                                                        size="sm"
                                                        variant="subtle"
                                                        onClick={() =>
                                                            setSelected(item.id)
                                                        }
                                                    >
                                                        查看详情
                                                    </Button>
                                                </td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </ScrollArea>
                        ) : (
                            <EmptyState
                                message={
                                    filters
                                        ? '未找到匹配的操作记录，请调整或清除筛选'
                                        : '暂无操作记录'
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
            {selected && (
                <AuditDetail id={selected} onClose={() => setSelected('')} />
            )}
        </>
    );
}
