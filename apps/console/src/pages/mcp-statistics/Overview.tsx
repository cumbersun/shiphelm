import { IconChevronRight } from '@/components/ui/icons';
import { Card, PiePlot, Report, Trends } from './widgets';
import { labels, display, hints, type Row } from './data';
import { MetricValue, overviewDetail, type Props } from './shared';

export function Overview({ f, open, summary }: Props & { summary: Row }) {
    const fields = ['users', 'calls', 'objects', 'affected'];
    return (
        <>
            <Report view="daily" filters={f}>
                {(rows) => (
                    <div className="stat-grid">
                        {fields.map((k) => (
                            <Card
                                key={k}
                                title={labels[k]}
                                help={hints[k]}
                                action={
                                    <button
                                        type="button"
                                        className="stat-daily"
                                        aria-haspopup="dialog"
                                        onClick={() =>
                                            open({ title: labels[k] + ' · 每日数据', view: 'daily-' + k })
                                        }
                                    >
                                        每日数据
                                        <IconChevronRight size={13} aria-hidden="true" />
                                    </button>
                                }
                            >
                                <MetricValue row={summary} field={k} onClick={() => open(overviewDetail(k))} />
                                <Trends
                                    rows={rows}
                                    fields={[k]}
                                    onDay={(d) => {
                                        const s = overviewDetail(k);
                                        open({ ...s, filters: { ...s.filters, from: d, to: d } });
                                    }}
                                />
                            </Card>
                        ))}
                    </div>
                )}
            </Report>
            <div className="stat-grid">
                {[
                    ['results', '调用结果分布', 'result'],
                    ['clients', '客户端调用占比', 'client'],
                ].map(([view, title, param]) => (
                    <Card key={view} title={title} help="每次外部调用归入一个分组，点击分组查看次数和记录。">
                        <Report view={view} filters={f}>
                            {(rows) => (
                                <PiePlot
                                    rows={rows}
                                    field="calls"
                                    onPick={(r) =>
                                        open({
                                            title: display(r, 'name') + ' · 调用明细',
                                            view: 'calls',
                                            filters: { [param]: String(r.name) },
                                        })
                                    }
                                />
                            )}
                        </Report>
                    </Card>
                ))}
            </div>
        </>
    );
}
