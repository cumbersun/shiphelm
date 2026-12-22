import { Cell, Pie, PieChart, ResponsiveContainer, Tooltip } from 'recharts';
import { chartDensity, densityFill } from './chartDensity';
import { ChartPoint } from './ChartPoint';
import { chartTooltipStyle } from './chartTooltipStyle';
import { EmptyState } from '@/ui/EmptyState';
import type { chartData, DemoRecord } from './demoCharts';

type ChartData = ReturnType<typeof chartData>;
type Drill = (label: string, rows: DemoRecord[]) => void;

export function PriorityDonut({
    groups,
    editing,
    detail,
}: {
    groups: ChartData['priorities'];
    editing?: boolean;
    detail: Drill;
}) {
    const slices = groups.map((group) => ({
        ...group,
        count: group.rows.length,
        color: group.name === '高优先级' ? 'var(--stat-orange)' : 'var(--stat-grey)',
    }));
    const total = slices.reduce((sum, group) => sum + group.count, 0);
    if (!total) return <EmptyState />;
    return (
        <div className="stat-donut">
            <div className="stat-donut-plot">
                <ResponsiveContainer width="100%" height="100%">
                    <PieChart>
                        <Tooltip
                            contentStyle={chartTooltipStyle}
                            itemStyle={{ color: 'var(--color-text-text-primary)' }}
                            formatter={(value, name) => [String(value) + ' 项（' + Math.round(Number(value) * 100 / total) + '%）', name]}
                        />
                        <Pie
                            data={slices}
                            dataKey="count"
                            nameKey="name"
                            innerRadius="58%"
                            outerRadius="90%"
                            stroke="var(--stat-surface)"
                            isAnimationActive={false}
                            onClick={(_, index) => {
                                if (!editing) detail(slices[index].name, slices[index].rows);
                            }}
                        >
                            {slices.map((group) => (
                                <Cell
                                    key={group.name}
                                    fill={group.color}
                                />
                            ))}
                        </Pie>
                    </PieChart>
                </ResponsiveContainer>
                <strong aria-label={'共 ' + total + ' 项'}>{total}</strong>
            </div>
            <div className="stat-donut-key">
                {slices.map((group) => (
                    <button
                        type="button"
                        key={group.name}
                        disabled={editing}
                        aria-disabled={!group.rows.length}
                        onClick={group.rows.length ? () => detail(group.name, group.rows) : undefined}
                    >
                        <i aria-hidden style={{ color: group.color }} />
                        {group.name} · {group.count} 项（{Math.round((group.count * 100) / total)}%）
                    </button>
                ))}
            </div>
        </div>
    );
}

export function CreationHeatmap({
    days,
    editing,
    detail,
}: {
    days: ChartData['days'];
    editing?: boolean;
    detail: Drill;
}) {
    const peak = Math.max(1, ...days.map((day) => day.opened));
    return (
        <div className="stat-calendar" aria-label="每日需求创建量">
            {['日', '一', '二', '三', '四', '五', '六'].map((label) => (
                <small key={label}>{label}</small>
            ))}
            {days.map((day, index) => (
                <ChartPoint
                    data-density={chartDensity(day.opened, peak)}
                    group={day.date}
                    series="创建需求"
                    value={day.opened}
                    unit="项"
                    key={day.date}
                    aria-label={day.date + '，创建 ' + day.opened + ' 项'}
                    style={{
                        gridColumnStart: index === 0 ? new Date(day.date + 'T00:00:00Z').getUTCDay() + 1 : undefined,
                        background: densityFill('blue', chartDensity(day.opened, peak)),
                    }}
                    onClick={!editing && day.created.length ? () => detail(day.label + ' 新增', day.created) : undefined}
                >
                    <small>{day.label.slice(3)}日</small>
                    <strong>{day.opened}</strong>
                </ChartPoint>
            ))}
        </div>
    );
}
