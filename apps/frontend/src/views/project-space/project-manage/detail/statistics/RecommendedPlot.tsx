import { useEffect, useState } from 'react';
import {
    useIsTooltipActive,
    CartesianGrid,
    Cell,
    Line,
    LineChart,
    Pie,
    PieChart,
    ResponsiveContainer,
    Tooltip,
    XAxis,
    YAxis,
} from 'recharts';
import { chartTooltipStyle } from './chartTooltipStyle';
import { chartDensity, densityFill } from './chartDensity';
import { ChartPoint } from './ChartPoint';
import { type MetricGroup, type MetricModel, type DetailRow } from './metricData';

type Props = {
    model: MetricModel;
    drill: (label: string, rows: DetailRow[]) => void;
    selectBranch: (key: string) => void;
    canExpand: boolean;
};
const families = ['blue', 'green', 'yellow', 'orange', 'pink', 'purple', 'grey'];
const fill = (g: MetricGroup, i: number) => 'var(--stat-' + (g.tone ?? families[i % families.length]) + ')';

// Split the longest side in proportion to record counts; each leaf's area represents its share.
function tiles(
    groups: MetricGroup[],
    x = 0,
    y = 0,
    w = 100,
    h = 100,
): { g: MetricGroup; x: number; y: number; w: number; h: number }[] {
    if (!groups.length) return [];
    if (groups.length === 1) return [{ g: groups[0], x, y, w, h }];
    const weights = groups.map((g) => g.cells[0].length);
    const total = weights.reduce((a, b) => a + b, 0);
    let split = 1,
        size = weights[0];
    while (split < weights.length - 1 && Math.abs(size + weights[split] - total / 2) < Math.abs(size - total / 2))
        size += weights[split++];
    const fraction = size / total,
        left = groups.slice(0, split),
        right = groups.slice(split);
    return w * 1.7 >= h
        ? [...tiles(left, x, y, w * fraction, h), ...tiles(right, x + w * fraction, y, w * (1 - fraction), h)]
        : [...tiles(left, x, y, w, h * fraction), ...tiles(right, x, y + h * fraction, w, h * (1 - fraction))];
}
function TrendTooltip({ series, unit }: Pick<MetricModel, 'series' | 'unit'>) {
    const active = useIsTooltipActive();
    const [placed, setPlaced] = useState(false);
    useEffect(() => {
        if (!active) {
            setPlaced(false);
            return;
        }
        // Allow Recharts to measure and place the first label before animating between points.
        let frame = requestAnimationFrame(() => {
            frame = requestAnimationFrame(() => setPlaced(true));
        });
        return () => cancelAnimationFrame(frame);
    }, [active]);
    return <Tooltip contentStyle={chartTooltipStyle}
        isAnimationActive={placed ? 'auto' : false} animationDuration={120}
        formatter={(v, n) => [v + ' ' + (series.find(s => s.label === n)?.unit ?? unit), n]} />;
}

export function RecommendedPlot({ model, drill, selectBranch, canExpand }: Props) {
    const { groups, unit, form, total, series } = model;
    const show = (g: MetricGroup) => drill(g.label, g.cells[0]);
    if (form === 'line') {
        const points = groups.map((g) => ({
            label: g.label,
            ...Object.fromEntries(series.map((s, i) => [s.label, g.cells[i].length])),
        }));
        return (
            <div className="stat-weekly-lines">
                <ResponsiveContainer width="100%" height="100%">
                    <LineChart
                        data={points}
                        margin={{ top: 10, left: 0, right: 16, bottom: 0 }}
                        onClick={(e) => {
                            const g = groups.find((g) => g.label === e.activeLabel);
                            if (g) drill(g.label, [...new Map(g.cells.flat().map((r) => [r.rowKey ?? r.id, r])).values()]);
                        }}
                    >
                        <CartesianGrid vertical={false} stroke="var(--stat-line)" />
                        <XAxis dataKey="label" tickFormatter={(s) => s.slice(5)} fontSize={11} />
                        <YAxis width={26} allowDecimals={false} fontSize={11} />
                        <TrendTooltip series={series} unit={unit} />
                        {series.map((s, i) => (
                            <Line
                                key={s.label}
                                dataKey={s.label}
                                stroke={'var(--stat-' + s.tone + ')'}
                                strokeWidth={2}
                                isAnimationActive={false}
                                strokeDasharray={i ? '4 3' : undefined}
                                dot={{ r: 3, fill: 'var(--stat-' + s.tone + ')', stroke: 'none' }}
                                activeDot={(props: { cx?: number; cy?: number; index?: number }) => (
                                    <circle
                                        cx={props.cx}
                                        cy={props.cy}
                                        r={5}
                                        fill={'var(--stat-' + s.tone + ')'}
                                        onClick={(e) => {
                                            e.stopPropagation();
                                            const g = groups[props.index ?? -1];
                                            if (g) drill(g.label + ' · ' + s.label, g.cells[i]);
                                        }}
                                    />
                                )}
                            />
                        ))}
                    </LineChart>
                </ResponsiveContainer>
            </div>
        );
    }
    const keyList = (
        <div className="stat-donut-key">
            {groups.map((g, i) => (
                <ChartPoint
                    key={g.key}
                    group={g.label}
                    series="数量"
                    value={g.cells[0].length}
                    unit={unit}
                    onClick={g.cells[0].length ? () => show(g) : undefined}
                >
                    <i style={{ background: fill(g, i) }} />
                    {g.label} · {g.cells[0].length}（{Math.round((g.cells[0].length * 100) / total)}%）
                </ChartPoint>
            ))}
        </div>
    );
    if (form === 'ring') {
        const slices = groups.map((g) => ({ name: g.label, count: g.cells[0].length }));
        return (
            <div className="stat-donut">
                <div className="stat-donut-plot">
                    <ResponsiveContainer width="100%" height="100%">
                        <PieChart>
                            <Tooltip
                                contentStyle={chartTooltipStyle}
                                formatter={(v, n) => [
                                    v + ' ' + unit + '（' + Math.round((Number(v) * 100) / total) + '%）',
                                    n,
                                ]}
                            />
                            <Pie
                                data={slices}
                                dataKey="count"
                                nameKey="name"
                                innerRadius="58%"
                                outerRadius="90%"
                                stroke="var(--stat-surface)"
                                isAnimationActive={false}
                                onClick={(_, i) => show(groups[i])}
                            >
                                {groups.map((g, i) => (
                                    <Cell key={g.key} fill={fill(g, i)} />
                                ))}
                            </Pie>
                        </PieChart>
                    </ResponsiveContainer>
                    <strong aria-label={'共 ' + total + ' ' + unit}>{total}</strong>
                </div>
                {keyList}
            </div>
        );
    }
    if (form === 'calendar') {
        const peak = Math.max(1, ...groups.map((g) => g.cells[0].length));
        return (
            <div className="stat-release-calendar">
                <div className="stat-calendar-axis">
                    <span>周一</span>
                    <span>周四</span>
                    <span>周日</span>
                </div>
                <div className="stat-calendar-weeks">
                    {groups.map((g, i) => (
                        <ChartPoint
                            key={g.key}
                            group={g.label}
                            description={
                                unit === '个'
                                    ? '其中 P0/P1 ' +
                                      g.cells[0].filter((r) => r.severity === 'blocker' || r.severity === 'critical')
                                          .length +
                                      ' 个'
                                    : undefined
                            }
                            series={series[0].label}
                            value={g.cells[0].length}
                            unit={unit}
                            aria-label={g.label + '，' + g.cells[0].length + unit}
                            onClick={g.cells[0].length ? () => show(g) : undefined}
                            style={{ background: densityFill('blue', chartDensity(g.cells[0].length, peak)) }}
                        >
                            {i % 7 === 0 && <span>{g.label.slice(5)}</span>}
                        </ChartPoint>
                    ))}
                </div>
            </div>
        );
    }
    if (form === 'tree')
        return (
            <div className="stat-type-tree">
                {tiles(groups.filter((g) => g.cells[0].length)).map(({ g, x, y, w, h }, i) => (
                    <ChartPoint
                        key={g.key}
                        group={g.label}
                        series="数量"
                        value={g.cells[0].length}
                        unit={unit}
                        onClick={() => (canExpand ? selectBranch(g.key) : show(g))}
                        style={{
                            left: x + '%',
                            top: y + '%',
                            width: w + '%',
                            height: h + '%',
                            background: 'color-mix(in srgb,' + fill(g, i) + ' 32%,var(--stat-surface))',
                        }}
                    >
                        <b>{g.label}</b>
                        <span>
                            {g.cells[0].length} {unit}
                        </span>
                    </ChartPoint>
                ))}
            </div>
        );
    if (form === 'strip')
        return (
            <>
                <div className="stat-result-strip">
                    {groups
                        .filter((g) => g.cells[0].length)
                        .map((g, i) => (
                            <ChartPoint
                                key={g.key}
                                group={g.label}
                                series="数量"
                                value={g.cells[0].length}
                                unit={unit}
                                aria-label={g.label}
                                style={{ flex: g.cells[0].length, background: fill(g, i) }}
                                onClick={() => show(g)}
                            />
                        ))}
                </div>
                {keyList}
            </>
        );
    const max = Math.max(1, ...groups.map((g) => g.value ?? 0));
    return (
        <div className="metric-bars">
            {groups.map((g) => (
                <ChartPoint
                    key={g.key}
                    group={g.label}
                    series="逾期"
                    value={g.value ?? 0}
                    unit="天"
                    onClick={() => show(g)}
                    className="metric-bar stat-duration"
                >
                    <span>{g.label}</span>
                    <i style={{ width: (100 * (g.value ?? 0)) / max + '%' }} />
                    <b>{g.value} 天</b>
                </ChartPoint>
            ))}
        </div>
    );
}
