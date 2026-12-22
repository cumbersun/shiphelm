import { useState } from 'react';
import { useLocation, useSearchParams } from 'react-router-dom';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Dialog } from '@/components/ui/dialog';
import { DateRangeFilter } from './date-range-filter';
import { dateInputValue } from '@/lib/utils';
import { Card, Report, Table, Trends } from './widgets';
import { useDebounced, type Filters, type Row, type Open } from './data';
import { Overview } from './Overview';
import { Business } from './Business';
import { Tools } from './Tools';
import { Person, PersonHeader } from './Person';
import { Runtime } from './Runtime';
import { overviewDetail, offsetDay, readRange, type Panel } from './shared';
import './statistics.css';

const tabs = { overview: '概览', users: '用户分析', tools: '工具分析', business: '业务分析', runtime: '运行状态' };
type Source = { search: string; stack: Panel[] };
export default function McpStatistics() {
    const [params, set] = useSearchParams();
    const tab = params.get('tab') ?? 'overview',
        uid = params.get('user') ?? '';
    const today = dateInputValue(new Date().toISOString()).slice(0, 10);
    // The period lives in the URL so that a refreshed or shared link shows the same numbers.
    const { range, from, to } = readRange(params, today);
    const rangeParams: Record<string, string> = range === 'custom' ? { from, to } : range === '7' ? {} : { range };
    const [stack, setStack] = useState<Panel[]>([]),
        [shown, setShown] = useState(false);
    const [q, setQ] = useState(''),
        [userPage, setUserPage] = useState(1);
    const search = useDebounced(q);
    const f: Filters = { from, to, ...(uid ? { user: uid } : {}) };
    const open: Open = (s) => {
        setStack([s]);
        setShown(true);
    };
    const location = useLocation();
    const source = location.state?.mcpStatsSource as Source | undefined;
    const backToUsers = () => {
        if (!source) {
            set({ tab: 'users', ...rangeParams });
            return;
        }
        set(source.search);
        setStack(source.stack);
        setShown(true);
    };
    const detail = stack.at(-1);
    const df = { ...f, ...Object.assign({}, ...stack.map((s) => s.filters)) };
    const selectUser = (r: Row, origin?: Source, period: Record<string, string> = rangeParams) => {
        setShown(false);
        set({ tab: 'users', user: String(r.id), name: String(r.name), ...period }, { state: { mcpStatsSource: origin, avatar: r.avatar_url } });
    };
    const drill = (r: Row, k: string) => {
        const view = detail?.view ?? '';
        if (view === 'active' || view === 'users' || view === 'actors' || view === 'primary-users') {
            const origin = { search: params.toString(), stack: [...stack] };
            selectUser(r, origin, df.from !== from || df.to !== to ? { from: df.from, to: df.to } : rangeParams);
            return;
        }
        let next: Panel;
        if (view === 'active-days')
            next = { title: String(r.day), view: 'calls', filters: { from: String(r.day), to: String(r.day) } };
        else if (view.startsWith('daily-')) {
            const s = overviewDetail(view.slice(6));
            next = { ...s, filters: { ...s.filters, from: String(r.day), to: String(r.day) } };
        } else if (view === 'objects')
            next = {
                title: String(r.name || r.id),
                view: 'changes',
                filters: { object: String(r.id), scope: String(r.scope_key), type: String(r.object_type) },
            };
        else if (view === 'tools')
            next = { title: String(r.tool_title || r.name), view: 'tool', filters: { tool: String(r.name) } };
        else if (view === 'errors' || view === 'performance')
            next = {
                title: String(r.name),
                view: view === 'performance' ? 'slow' : k === 'affected' ? 'active' : 'calls',
                filters: {
                    tool: String(r.name),
                    ...(view === 'errors' ? { error: String(r.error_code), result: 'failed' } : {}),
                },
            };
        else return;
        setStack((v) => [...v, next]);
    };
    const dateControls = (
        <DateRangeFilter range={range} from={from} to={to} today={today}
            onChange={(value, start, end) => set((current) => {
                const next = new URLSearchParams(current);
                for (const key of ['range', 'from', 'to']) next.delete(key);
                if (value === 'custom') { next.set('from', start); next.set('to', end); }
                else if (value !== '7') next.set('range', value);
                return next;
            }, { state: location.state, replace: true })} />
    );
    return (
        <div className="stat-page">
            {uid ? (
                <PersonHeader
                    f={{ user: uid, from: today, to: today }}
                    name={params.get('name') || '用户详情'}
                    avatar={location.state?.avatar}
                    parent={source?.stack.at(-1)?.title ?? '用户分析'}
                    action={dateControls}
                    onBack={backToUsers}
                />
            ) : <PageHeader title="MCP 统计" />}
            {!uid && <div className="stat-bar">
                <Tabs
                    value={tab}
                    onValueChange={(key) => {
                        set({ tab: key, ...rangeParams });
                        setShown(false);
                    }}
                >
                    <TabsList aria-label="统计板块">
                        {Object.entries(tabs).map(([k, v]) => (
                            <TabsTrigger key={k} value={k}>
                                {v}
                            </TabsTrigger>
                        ))}
                    </TabsList>
                </Tabs>
                {dateControls}
            </div>}
            {from > to || offsetDay(from, 90) < to ? (
                <p role="alert">请选择不超过 91 天的有效日期范围。</p>
            ) : (
                <>
                    {from < offsetDay(today, -90) && (
                        <p className="stat-meta" role="status">
                            当前明细保留自 {offsetDay(today, -90)} 起，之前日期仅能查看已保留的数据。
                        </p>
                    )}
                    {tab === 'overview' && (
                        <Report view="summary" filters={f}>
                            {([r]) => <Overview f={f} open={open} summary={r} />}
                        </Report>
                    )}
                    {tab === 'users' &&
                        (uid ? (
                            <Person f={f} open={open} />
                        ) : (
                            <Card
                                title="用户列表"
                                action={
                                    <Input
                                        placeholder="搜索姓名"
                                        aria-label="搜索姓名"
                                        value={q}
                                        onChange={(e) => {
                                            setQ(e.target.value);
                                            setUserPage(1);
                                        }}
                                    />
                                }
                            >
                                <Table
                                    page={userPage}
                                    onPage={setUserPage}
                                    view="users"
                                    filters={{ ...f, q: search }}
                                    headers={{ name: '姓名' }}
                                    onSelect={(row) => selectUser(row)}
                                />
                            </Card>
                        ))}
                    {tab === 'tools' && <Tools f={f} open={open} />}
                    {tab === 'business' && <Business f={f} open={open} />}
                    {tab === 'runtime' && <Runtime f={f} open={open} />}
                </>
            )}
            <Dialog
                sheet
                resizable
                widthStorageKey="codrive-console-mcp-statistics-detail-width"
                open={shown}
                onOpenChange={setShown}
                title={detail?.title ?? '指标详情'}
                description={df.from === df.to ? df.from : df.from + ' 至 ' + df.to}
                onAfterClose={() => setStack([])}
            >
                {detail && (
                    <div className="stat-detail-body">
                        {stack.length > 1 && (
                            <Button variant="subtle" onClick={() => setStack((v) => v.slice(0, -1))}>
                                返回上一级
                            </Button>
                        )}
                        {detail.view === 'tool' && (
                            <Report view="daily" filters={df}>
                                {(rows) => (
                                    <Trends
                                        rows={rows}
                                        fields={['calls', 'failures']}
                                        onDay={(d) =>
                                            setStack((v) => [
                                                ...v,
                                                { title: d, view: 'calls', filters: { from: d, to: d } },
                                            ])
                                        }
                                    />
                                )}
                            </Report>
                        )}
                        <Table
                            view={
                                detail.view === 'tool'
                                    ? 'calls'
                                    : detail.view.startsWith('daily-')
                                      ? 'daily'
                                      : detail.view
                            }
                            filters={df}
                            fields={detail.view.startsWith('daily-') ? ['day', detail.view.slice(6)] : undefined}
                            onSelect={
                                ['calls', 'slow', 'changes', 'tool'].includes(detail.view) ? undefined : drill
                            }
                        />
                    </div>
                )}
            </Dialog>
        </div>
    );
}
