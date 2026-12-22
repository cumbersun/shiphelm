import { useState, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Heatmap } from './Heatmap';
import { Card, PiePlot, Report, Table, Trends } from './widgets';
import { PersonLabel } from '@/components/ui/user-avatar';
import { PageHeader } from '@/components/layout/PageHeader';
import { ErrorState } from '@/components/states';
import { display, domainName, topGroups, useReport, type Filters } from './data';
import { Metrics, overviewDetail, offsetDay, type Props } from './shared';
import { Objects } from './Business';

export function PersonHeader({ f, name, avatar, parent, action, onBack }: {
    f: Filters; name: string; avatar?: string; parent: string; action: ReactNode; onBack: () => void;
}) {
    const profile = useReport('users', f, 1, 1);
    const row = profile.data?.items[0];
    return <>
        <PageHeader
            action={action}
            wrapActions
            parent={{ label: parent, onClick: onBack }}
            title={<PersonLabel name={String(row?.name || name)} avatarUrl={typeof row?.avatar_url === 'string' ? row.avatar_url : avatar} />}
            description={row ? `首次调用 ${display(row, 'first_call_at')}　最近调用 ${display(row, 'last_call_at')}` : undefined}
        />
        {profile.error && <ErrorState message={profile.error.message} onRetry={profile.refresh} />}
    </>;
}

export function Person({ f, open }: Props) {
    const [tool, setTool] = useState('');
    const [heatMetric, setHeatMetric] = useState<'calls' | 'duration'>('duration');
    return (
        <>
            <Metrics
                f={f}
                fields={['days', 'calls', 'total_duration_ms', 'tools', 'failures']}
                onPick={(k) => open(overviewDetail(k))}
            />
            <div className="stat-grid">
                <Card
                    title="每日调用热力图"
                    help="显示截至所选结束日的近 90 天。每格一天，颜色越深，调用越多或累计耗时越长。点击查看当天明细。"
                    action={
                        <Tabs value={heatMetric} onValueChange={(v) => setHeatMetric(v === 'duration' ? v : 'calls')}>
                            <TabsList aria-label="热力图指标">
                                <TabsTrigger value="calls">调用次数</TabsTrigger>
                                <TabsTrigger value="duration">累计耗时</TabsTrigger>
                            </TabsList>
                        </Tabs>
                    }
                >
                    <Report view="daily" filters={{ ...f, from: offsetDay(f.to, -89) }}>
                        {(rows) => (
                            <Heatmap
                                rows={rows}
                                metric={heatMetric}
                                onDay={(d) => open({ title: heatMetric === 'duration' ? d + ' · 按耗时排序' : d, view: heatMetric === 'duration' ? 'slow' : 'calls', filters: { from: d, to: d } })}
                            />
                        )}
                    </Report>
                </Card>
                <Card title="每日调用次数" help="按调用记录的开始日期计数。点击一天可核对该用户当日的全部调用。">
                    <Report view="daily" filters={f}>
                        {(rows) => (
                            <Trends
                                rows={rows}
                                fields={['calls']}
                                onDay={(d) => open({ title: d, view: 'calls', filters: { from: d, to: d } })}
                            />
                        )}
                    </Report>
                </Card>
            </div>
            <div className="stat-grid">
                <Card title="调用与失败趋势">
                    <Report view="daily" filters={f}>
                        {(rows) => (
                            <Trends
                                rows={rows}
                                fields={['successes', 'failures']}
                                onDay={(d) => open({ title: d, view: 'calls', filters: { from: d, to: d } })}
                            />
                        )}
                    </Report>
                </Card>
                <Card title="服务端响应耗时">
                    <Report view="daily" filters={f}>
                        {(rows) => (
                            <Trends
                                rows={rows}
                                fields={['p50', 'p95']}
                                onDay={(d) => open({ title: d + ' · 按耗时排序', view: 'slow', filters: { from: d, to: d } })}
                            />
                        )}
                    </Report>
                </Card>
                <Card title="常用工具">
                    <Table
                        view="tools"
                        filters={f}
                        fields={['tool_title', 'name', 'calls', 'total_duration_ms', 'days']}
                        onSelect={(r) => setTool(String(r.name))}
                    />
                </Card>
                <Card title="业务领域分布">
                    <Report view="domains" filters={f}>
                        {(rows) => <PiePlot rows={topGroups(rows, 'calls')} field="calls" label={domainName} />}
                    </Report>
                </Card>
                <Card title="客户端使用">
                    <Report view="clients" filters={f}>
                        {(rows) => (
                            <PiePlot
                                rows={rows}
                                field="calls"
                                onPick={(r) =>
                                    open({
                                        title: display(r, 'name'),
                                        view: 'calls',
                                        filters: { client: String(r.name) },
                                    })
                                }
                            />
                        )}
                    </Report>
                </Card>
                <Card title="接入凭证">
                    <Table view="credentials" filters={f} />
                </Card>
            </div>
            <Card title="失败原因">
                <Table
                    view="errors"
                    filters={f}
                    onSelect={(r) =>
                        open({
                            title: '失败记录',
                            view: 'calls',
                            filters: { tool: String(r.name), result: 'failed', error: String(r.error_code) },
                        })
                    }
                />
            </Card>
            <Card
                title="调用时间线"
                action={
                    tool && (
                        <Button variant="subtle" onClick={() => setTool('')}>
                            {tool} ×
                        </Button>
                    )
                }
            >
                <Table
                    view="daily"
                    fields={['day', 'calls', 'total_duration_ms', 'tools', 'failures']}
                    filters={{ ...f, tool }}
                    onSelect={(r) =>
                        open({
                            title: String(r.day),
                            view: 'calls',
                            filters: { tool, from: String(r.day), to: String(r.day) },
                        })
                    }
                />
            </Card>
            <Metrics f={f} fields={['objects', 'changes']} onPick={(k) => open(overviewDetail(k))} />
            <Card title="变更对象类型">
                <Report view="types" filters={f}>
                    {(rows) => (
                        <PiePlot
                            rows={rows}
                            field="objects"
                            onPick={(r) =>
                                open({
                                    title: display(r, 'name'),
                                    view: 'objects',
                                    filters: { type: String(r.name) },
                                })
                            }
                        />
                    )}
                </Report>
            </Card>
            <Objects f={f} open={open} />
        </>
    );
}
