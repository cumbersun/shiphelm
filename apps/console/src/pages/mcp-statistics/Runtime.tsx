import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Card, Info, Report, Table, Trends } from './widgets';
import { display } from './data';
import type { Props } from './shared';

export function Runtime({ f, open }: Props) {
    const [mode, setMode] = useState('errors'),
        [day, setDay] = useState('');
    const selected = day && day >= f.from && day <= f.to ? day : '';
    const slice = selected ? { ...f, from: selected, to: selected } : f;
    return (
        <>
            <Report view="daily" filters={f}>
                {(rows) => (
                    <div className="stat-grid">
                        {[
                            ['调用与失败量', 'calls', 'failures'],
                            ['响应耗时', 'p50', 'p95'],
                        ].map(([title, ...keys]) => (
                            <Card key={title} title={title}>
                                <Trends
                                    rows={rows}
                                    fields={keys}
                                    onDay={setDay}
                                    selectedDay={selected}
                                    syncId="mcp-runtime-day"
                                />
                            </Card>
                        ))}
                    </div>
                )}
            </Report>
            <Card
                title="运行明细"
                action={
                    <Tabs value={mode} onValueChange={setMode}>
                        <TabsList>
                            <TabsTrigger value="errors">错误问题</TabsTrigger>
                            <TabsTrigger value="performance">响应耗时</TabsTrigger>
                        </TabsList>
                    </Tabs>
                }
            >
                {selected && (
                    <Button variant="subtle" onClick={() => setDay('')}>
                        {selected} ×
                    </Button>
                )}
                <Report view="summary" filters={slice}>
                    {([r]) => (
                        <p className="stat-meta">
                            失败率 <Info field="rate" /> {display(r, 'rate')}（{display(r, 'failures')} /{' '}
                            {display(r, 'samples')}）
                        </p>
                    )}
                </Report>
                <Table
                    view={mode}
                    filters={slice}
                    onSelect={(r, k) =>
                        open({
                            title: String(r.name),
                            view: mode === 'performance' ? 'slow' : k === 'affected' ? 'active' : 'calls',
                            filters: {
                                ...slice,
                                tool: String(r.name),
                                ...(mode === 'errors' ? { result: 'failed', error: String(r.error_code) } : {}),
                            },
                        })
                    }
                />
            </Card>
        </>
    );
}
