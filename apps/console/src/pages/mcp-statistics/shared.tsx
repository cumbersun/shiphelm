import { IconCalendar, IconChartLine } from '@/components/ui/icons';
import { Report, Info } from './widgets';
import { metricUnit } from './charts';
import { labels, display, type Filters, type Open, type Row } from './data';

export const offsetDay = (day: string, offset: number) =>
    new Date(Date.parse(day + 'T00:00:00Z') + offset * 86400000).toISOString().slice(0, 10);
const validDay = (day: string | null): day is string => {
    if (!day || !/^\d{4}-\d{2}-\d{2}$/.test(day)) return false;
    const time = Date.parse(day + 'T00:00:00Z');
    return Number.isFinite(time) && new Date(time).toISOString().startsWith(day);
};
export function readRange(params: URLSearchParams, today: string) {
    const from = params.get('from'),
        to = params.get('to'),
        range = params.get('range') ?? '';
    if (validDay(from) && validDay(to)) return { range: 'custom', from, to };
    const days = ['30', '90'].includes(range) ? range : '7';
    return { range: days, from: offsetDay(today, 1 - Number(days)), to: today };
}
export const choices = (items: Record<string, string>) =>
    Object.entries(items).map(([value, label]) => ({
        value,
        label,
        icon: ['7', '30', '90', 'custom'].includes(value) ? IconCalendar : IconChartLine,
    }));
export type Panel = { title: string; view: string; filters?: Filters };
export type Props = { f: Filters; open: Open };

export function MetricValue({ field, row, onClick }: { field: string; row: Row; onClick: () => void }) {
    const value = display(row, field);
    const unit = field === 'total_duration_ms' ? '' : metricUnit(field);
    return (
        <button
            type="button"
            className="stat-metric-value"
            onClick={onClick}
            aria-haspopup="dialog"
            aria-label={labels[field] + ' ' + value + ' ' + unit + '，查看明细'}
        >
            {value}
            <small>{unit}</small>
        </button>
    );
}
export function Metrics({ f, fields, onPick }: { f: Filters; fields: string[]; onPick: (k: string) => void }) {
    return (
        <Report view="summary" filters={f}>
            {([r]) => (
                <div className="stat-kpis">
                    {fields.map((k) => (
                        <section className="stat-kpi" key={k}>
                            <div>
                                {labels[k]} <Info field={k} />
                            </div>
                            <MetricValue field={k} row={r} onClick={() => onPick(k)} />
                        </section>
                    ))}
                </div>
            )}
        </Report>
    );
}
export function overviewDetail(k: string): Panel {
    if (k === 'users' || k === 'affected')
        return { title: labels[k], view: 'active', filters: k === 'affected' ? { result: 'failed' } : {} };
    if (k === 'actors') return { title: '参与变更的用户', view: 'actors' };
    if (k === 'total_duration_ms') return { title: '已计时调用（按耗时排序）', view: 'slow' };
    if (k === 'days') return { title: '活跃日期', view: 'active-days' };
    if (k === 'changes') return { title: labels.changes, view: 'changes' };
    if (k === 'objects') return { title: '业务对象变更', view: 'objects' };
    if (k === 'available' || k === 'tools')
        return { title: '工具目录', view: 'tools', filters: k === 'tools' ? { used: '1' } : {} };
    return {
        title: labels[k] ?? '调用明细',
        view: 'calls',
        filters: k === 'failures' ? { result: 'failed' } : {},
    };
}
