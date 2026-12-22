import { useState } from 'react';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Card, PiePlot, Report, Table } from './widgets';
import { display, useDebounced } from './data';
import { Metrics, choices, overviewDetail, type Props } from './shared';

import './tools.css';

const comparisonModes = [
    { key: 'clients', label: '调用次数占比', field: 'calls' },
    { key: 'primary', label: '主用客户端用户占比', field: 'users' },
] as const;

export function Tools({ f, open }: Props) {
    const [mode, setMode] = useState('clients'),
        [q, setQ] = useState(''),
        [used, setUsed] = useState(''),
        [sort, setSort] = useState('users');
    const search = useDebounced(q);
    return (
        <>
            <Metrics
                f={f}
                fields={['available', 'tools', 'users', 'calls']}
                onPick={(k) => open(overviewDetail(k))}
            />
            <Card title="全平台客户端对比">
                <div className="stat-client-comparison">
                    <Tabs value={mode} onValueChange={setMode} className="stat-tool-share">
                        <TabsList aria-label="占比口径" className="stat-tool-modes">
                            {comparisonModes.map(({ key, label }) => (
                                <TabsTrigger key={key} value={key}>
                                    {label}
                                </TabsTrigger>
                            ))}
                        </TabsList>
                        {comparisonModes.map(({ key, field }) => (
                            <TabsContent key={key} value={key}>
                                <Report view={key} filters={f}>
                                    {(rows) => (
                                        <PiePlot
                                            rows={rows}
                                            field={field}
                                            onPick={(r) =>
                                                open({
                                                    view: key === 'primary' ? 'primary-users' : 'calls',
                                                    title: display(r, 'name'),
                                                    filters: {
                                                        [key === 'primary' ? 'primary' : 'client']: String(r.name),
                                                    },
                                                })
                                            }
                                        />
                                    )}
                                </Report>
                            </TabsContent>
                        ))}
                    </Tabs>
                    <div className="stat-tool-client-table">
                        <Table
                            view="clients"
                            filters={f}
                            headers={{
                                name: '客户端',
                                users: '使用人数',
                                calls: '调用次数',
                                tools: '工具数',
                                samples: '有效样本',
                            }}
                            onSelect={(r, k) =>
                                open({
                                    title: display(r, 'name'),
                                    view: k === 'users' ? 'active' : 'calls',
                                    filters: {
                                        client: String(r.name),
                                        ...(k === 'failures' ? { result: 'failed' } : {}),
                                    },
                                })
                            }
                        />
                    </div>
                </div>
            </Card>
            <Card
                title="工具目录"
                action={
                    <div className="stat-controls stat-tool-filters">
                        <Input
                            aria-label="搜索工具"
                            placeholder="搜索名称或工具标识"
                            value={q}
                            onChange={(e) => setQ(e.target.value)}
                        />
                        <Select
                            aria-label="工具范围"
                            value={used}
                            options={choices({ '': '全部工具', '1': '有调用工具' })}
                            onValueChange={setUsed}
                        />
                        <Select
                            aria-label="排序"
                            value={sort}
                            options={choices({ users: '按人数', calls: '按次数', days: '按天数', name: '按名称' })}
                            onValueChange={setSort}
                        />
                    </div>
                }
            >
                <div className="stat-tool-directory">
                    <Table
                        headers={{ name: '工具标识', users: '使用人数', calls: '调用次数', days: '使用天数' }}
                        view="tools"
                        filters={{ ...f, q: search, used, sort }}
                        onSelect={(r) =>
                            open({ view: 'tool', title: String(r.tool_title || r.name), filters: { tool: String(r.name) } })
                        }
                    />
                </div>
            </Card>
        </>
    );
}
