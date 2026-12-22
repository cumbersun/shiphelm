import { useState } from 'react';
import { Select } from '@/components/ui/select';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Tooltip } from '@/components/ui/tooltip';
import { Card, Table } from './widgets';
import { Input } from '@/components/ui/input';
import { display, useDebounced, useReport, type Row } from './data';
import './business.css';
import { Metrics, choices, overviewDetail, type Props } from './shared';

function MemberUsage({ row }: { row: Row }) {
    const members = Number(row.members);
    if (!members) return <span className="stat-no-members">无成员</span>;
    const value = display(row, 'usage');
    return (
        <Tooltip label={`${row.name} · ${members} 名当前成员中有 ${row.users} 人使用了 MCP`}>
            <span className="stat-member-usage" tabIndex={0} aria-label={`成员使用率 ${value}`}>
                <span>{value}</span>
                <span className="stat-member-usage-track" aria-hidden="true">
                    <i style={{ width: value }} />
                </span>
            </span>
        </Tooltip>
    );
}

export function Objects({ f, open }: Props) {
    const [type, setType] = useState(''),
        [op, setOp] = useState('');
    const types = useReport('types', f).data?.items.map((r) => String(r.name)) ?? [];
    return (
        <>
            <Card
                title="业务对象变更"
                action={
                    <div className="stat-controls">
                        <Select
                            aria-label="对象类型"
                            value={type}
                            options={choices({
                                '': '全部类型',
                                ...Object.fromEntries(
                                    [...types, ...(type && !types.includes(type) ? [type] : [])].map((name) => [
                                        name,
                                        display({ name }, 'name'),
                                    ]),
                                ),
                            })}
                            onValueChange={setType}
                        />
                        <Select
                            aria-label="动作"
                            value={op}
                            options={choices({
                                '': '全部动作',
                                create: '创建',
                                edit: '编辑已有对象',
                                transition: '流转',
                                archive: '归档',
                                delete: '删除',
                            })}
                            onValueChange={setOp}
                        />
                    </div>
                }
            >
                <Table
                    view="objects"
                    filters={{ ...f, type, operation: op }}
                    headers={{ name: '对象标题' }}
                    onSelect={(r) =>
                        open({
                            title: String(r.name || r.number || r.id),
                            view: 'changes',
                            filters: {
                                type: String(r.object_type),
                                object: String(r.id),
                                scope: String(r.scope_key),
                                operation: op,
                            },
                        })
                    }
                />
            </Card>
        </>
    );
}
export function Business({ f, open }: Props) {
    const [mode, setMode] = useState('business'),
        [q, setQ] = useState('');
    const search = useDebounced(q);
    return (
        <>
            <Tabs value={mode} onValueChange={setMode}>
                <TabsList>
                    {Object.entries({ business: '业务线使用', objects: '业务对象变更' }).map(([k, v]) => (
                        <TabsTrigger key={k} value={k}>
                            {v}
                        </TabsTrigger>
                    ))}
                </TabsList>
            </Tabs>
            {mode === 'business' ? (
                <Card
                    title="业务线成员使用情况"
                    action={
                        <Input
                            placeholder="搜索业务线"
                            aria-label="搜索业务线"
                            value={q}
                            onChange={(e) => setQ(e.target.value)}
                        />
                    }
                >
                    <Table
                        view="business"
                        filters={{ ...f, q: search }}
                        headers={{ name: '业务线', users: '实际使用人数', calls: '调用次数' }}
                        cellContent={{ usage: (row) => <MemberUsage row={row} /> }}
                        onSelect={(r, k) =>
                            open({
                                title: String(r.name) + (k === 'calls' ? ' · 调用明细' : ' · 实际使用成员'),
                                view: k === 'calls' ? 'calls' : 'active',
                                filters: { business: String(r.id) },
                            })
                        }
                    />
                </Card>
            ) : (
                <>
                    <Metrics
                        f={f}
                        fields={['objects', 'changes', 'actors']}
                        onPick={(k) => open(overviewDetail(k))}
                    />
                    <Objects f={f} open={open} />
                </>
            )}
        </>
    );
}
