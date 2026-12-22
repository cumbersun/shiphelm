import { useState, type ReactNode } from 'react';

import { Button } from '@/components/ui/button';
import { Tooltip } from '@/components/ui/tooltip';
import { IconInfoCircle } from '@/components/ui/icons';
import { DataTable } from '@/components/ui/data-table';
import { Pagination } from '@/components/ui/pagination';
import { ErrorState, EmptyState, PageSkeleton } from '@/components/states';
import { columns, hints, labels, useReport, type Filters, type Row } from './data';

import { FieldValue } from './field-value';

export function Info({ field, text }: { field: string; text?: string }) {
    return (
        <Tooltip tapToToggle label={text ?? hints[field] ?? `来自所选时段的统计明细，用于核对${labels[field] ?? field}。`}>
            <button className="stat-info" aria-label={`${labels[field] ?? field}说明`}>
                <IconInfoCircle size={14} />
            </button>
        </Tooltip>
    );
}
export function Report({
    view,
    filters,
    children,
    size = 100,
}: {
    view: string;
    filters: Filters;
    children: (rows: Row[]) => ReactNode;
    size?: number;
}) {
    const r = useReport(view, filters, 1, size);
    if (r.error) return <ErrorState message={r.error.message} onRetry={r.refresh} />;
    if (!r.data) return <PageSkeleton variant="detail" />;
    return <>{children(r.data.items)}</>;
}
interface ReportTableProps {
    page?: number;
    onPage?: (n: number) => void;
    view: string;
    filters: Filters;
    onSelect?: (r: Row, field: string) => void;
    headers?: Record<string, string>;
    fields?: string[];
    cellContent?: Record<string, (row: Row) => ReactNode>;
}

const drilldownCounts = new Set(['users', 'affected', 'calls', 'failures', 'changes']);

export function Table(props: ReportTableProps) {
    const key = JSON.stringify([props.view, props.filters]);
    return <TablePage key={key} {...props} />;
}
function TablePage({
    view,
    filters,
    onSelect,
    headers = {},
    fields,
    cellContent,
    page: controlled,
    onPage,
}: ReportTableProps) {
    const [localPage, setLocalPage] = useState(1);
    const page = controlled ?? localPage,
        setPage = onPage ?? setLocalPage;
    const r = useReport(view, filters, page, 20);
    const cols = fields ?? columns[view] ?? columns.calls;
    const hasToolName = cols.includes('tool_title');
    const heading = (key: string) =>
        headers[key] ?? (hasToolName && key === 'name' ? labels.tool_key : labels[key]) ?? key;
    if (r.error) return <ErrorState message={r.error.message} onRetry={r.refresh} />;
    if (!r.data) return <PageSkeleton variant="table" />;
    if (!r.data.items.length) return <EmptyState />;
    return (
        <>
            <DataTable
                label={view}
                className="compact-list stat-report-table"
                columns={cols.map(heading)}
                headerContent={cols.map((k) => (
                    <>
                        {heading(k)}
                        {hints[k] && <Info field={headers[k] ?? k} text={hints[k]} />}
                    </>
                ))}
                widths={cols.map(() => null)}
            >
                {r.data.items.map((row, i) => (
                    <tr key={String(row.call_id ?? row.id ?? row.name ?? i) + '-' + i}>
                        {cols.map((k, j) => {
                            const content = cellContent?.[k]?.(row) ?? <FieldValue view={view} field={k} row={row} />;
                            const isCount = drilldownCounts.has(k);
                            const clickable = onSelect && (j === 0 || isCount || k === 'name');
                            return (
                                <td key={k}>
                                    {clickable ? (
                                        <Button variant="subtle" onClick={() => onSelect(row, k)}
                                            className={isCount || typeof row[k] === 'number' ? 'stat-number-button' : undefined}>
                                            {content}
                                        </Button>
                                    ) : content}
                                </td>
                            );
                        })}
                    </tr>
                ))}
            </DataTable>
            {r.data.total > 20 && <Pagination page={page} total={r.data.total} onChange={setPage} />}
        </>
    );
}
const chartHelp: Record<string, string> = {
    全平台客户端对比: '使用调用记录比较客户端。按次数看流量，按主用客户端看人数，每人只归入一组。',
    调用与失败趋势: '按每天的最终响应统计成功和明确失败的次数，可查看失败后是否恢复。',
    服务端响应耗时: '按日从有耗时的调用计算 P50 和 P95，用于发现少数慢请求。',
    业务领域分布: '按调用当时的工具目录分组，反映用户在哪些领域使用 MCP。',
    客户端使用: '按调用记录的客户端标识计数，一人可使用多个客户端。',
    变更对象类型: '按生效审计中的对象类型去重，例如一个 Bug 改两次仍计一个。',
    调用与失败量: '同一日期对比全部调用和明确失败次数。点击日期可查看当天错误。',
    响应耗时: 'P50 和 P95 来自有效服务端耗时，点击日期查看当天慢调用。',
};
export function Card({
    title,
    children,
    help,
    action,
}: {
    title: string;
    children: ReactNode;
    help?: string;
    action?: ReactNode;
}) {
    return (
        <section className="stat-panel">
            <div className="stat-heading">
                <h2>{title}</h2>
                {(help || chartHelp[title]) && <Info field={title} text={help ?? chartHelp[title]} />}
                <span className="ml-auto">{action}</span>
            </div>
            {children}
        </section>
    );
}
export { PiePlot, Trends } from './charts';
