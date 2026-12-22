import { Fragment, useEffect, useRef, useState } from 'react';
import {
    CartesianGrid,
    Cell,
    Line,
    LineChart,
    Pie,
    PieChart,
    ReferenceLine,
    ResponsiveContainer,
    Tooltip,
    useIsTooltipActive,
    XAxis,
    YAxis,
} from 'recharts';
import { EmptyState } from '@/components/states';
import { display, labels, unverifiedZero, type Row } from './data';
import './charts.css';

const units: Record<string, string> = {
    users: '人',
    affected: '人',
    actors: '人',
    objects: '个',
    tools: '个',
    available: '个',
    days: '天',
    p50: 'ms',
    p95: 'ms',
};
export const metricUnit = (field: string) => units[field] ?? '次';
const tones: Record<string, string> = {
    calls: 'blue',
    users: 'green',
    affected: 'red',
    objects: 'purple',
    successes: 'green',
    failures: 'red',
    p50: 'green',
    p95: 'gold',
    success: 'green',
    failed: 'red',
    pending: 'gold',
    unknown: 'gray',
    cursor: 'green',
    codex: 'blue',
    'claude-code': 'gold',
    vscode: 'purple',
    'gemini-cli': 'red',
    other: 'pink',
    tie: 'orange',
    rest: 'gray',
    BUG: 'red',
    REQUIREMENT: 'blue',
    WORK_ITEM: 'green',
    FEEDBACK: 'gold',
    NODE: 'purple',
    TOPIC: 'orange',
    KNOWLEDGE: 'pink',
};
const palette = ['green', 'blue', 'gold', 'purple', 'red', 'orange', 'pink', 'gray'];
function chartColor(key: string, index: number) {
    return 'var(--stat-' + (tones[key] ?? palette[index % palette.length]) + ')';
}
type TipEntry = { name: string; value: string; color: string };
function ChartTip({ title, entries, day }: { title: string; entries: TipEntry[]; day?: string }) {
    return (
        <div className="stat-chart-tip" role="tooltip" data-day={day}>
            <strong>{title}</strong>
            {entries.map((entry) => (
                <div className="stat-tip-row" key={entry.name}>
                    <i className="stat-swatch" style={{ background: entry.color }} />
                    <span>{entry.name}</span>
                    <b>{entry.value}</b>
                </div>
            ))}
        </div>
    );
}

function pointValue(row: Row, field: string) {
    if (row[field] != null) return Number(row[field]).toLocaleString() + ' ' + metricUnit(field);
    if (!(field === 'objects' ? row.objects_complete : row.complete)) return '覆盖不足';
    return '无样本';
}
function TrendTooltip({ data, fields }: { data: Row[]; fields: string[] }) {
    const active = useIsTooltipActive();
    const [placed, setPlaced] = useState(false);
    useEffect(() => {
        if (!active) {
            setPlaced(false);
            return;
        }
        // Measure the first position before enabling movement between dates.
        let frame = requestAnimationFrame(() => {
            frame = requestAnimationFrame(() => setPlaced(true));
        });
        return () => cancelAnimationFrame(frame);
    }, [active]);
    return (
        <Tooltip
            isAnimationActive={placed ? 'auto' : false}
            animationDuration={120}
            filterNull={false}
            cursor={{ stroke: 'var(--stat-axis)', strokeDasharray: '3 3' }}
            content={({ active, label }) => {
                const row = active && data.find((r) => r.day === label);
                if (!row) return null;
                return (
                    <ChartTip
                        title={String(row.day)}
                        day={String(row.day)}
                        entries={fields.map((field, i) => ({
                            name: labels[field],
                            color: chartColor(field, i),
                            value: pointValue(row, field),
                        }))}
                    />
                );
            }}
        />
    );
}
type TrendProps = {
    rows: Row[];
    fields: string[];
    onDay: (date: string) => void;
    selectedDay?: string;
    syncId?: string;
};
export function Trends({ rows, fields, onDay, selectedDay, syncId }: TrendProps) {
    const host = useRef<HTMLDivElement>(null);
    const data = rows.map((row) => {
        const point: Row = { ...row };
        for (const field of fields) {
            if (unverifiedZero(row, field)) point[field] = null;
        }
        return point;
    });
    return (
        <div
            className="stat-trend stat-chart-theme"
            ref={host}
            onKeyDown={(e) => {
                const day = host.current?.querySelector<HTMLElement>('[data-day]')?.dataset.day;
                if (e.key === 'Enter' && day) {
                    e.preventDefault();
                    onDay(day);
                }
            }}
        >
            <div className="stat-plot">
                <ResponsiveContainer width="100%" height="100%" minWidth={1}>
                    <LineChart
                        data={data}
                        syncId={syncId}
                        accessibilityLayer
                        title={fields.map((f) => labels[f]).join('、')}
                        margin={{ top: 12, left: 0, right: 12, bottom: 0 }}
                        onClick={(e) => {
                            if (e.activeLabel) onDay(String(e.activeLabel));
                        }}
                    >
                        <CartesianGrid vertical={false} stroke="var(--stat-grid)" strokeDasharray="3 3" />
                        <XAxis
                            dataKey="day"
                            tickFormatter={(v) => String(v).slice(5)}
                            interval="preserveStartEnd"
                            minTickGap={18}
                            tickMargin={9}
                            height={28}
                            axisLine={false}
                            tickLine={false}
                            tick={{ fill: 'var(--stat-axis)', fontSize: 11 }}
                        />
                        <YAxis
                            width="auto"
                            allowDecimals={false}
                            tickCount={4}
                            tickMargin={8}
                            tickLine={false}
                            axisLine={false}
                            tick={{ fill: 'var(--stat-axis)', fontSize: 11 }}
                        />
                        {selectedDay && (
                            <ReferenceLine x={selectedDay} stroke="var(--stat-axis)" strokeDasharray="3 3" />
                        )}
                        <TrendTooltip data={data} fields={fields} />
                        {fields.map((f, i) => (
                            <Line
                                key={f}
                                dataKey={f}
                                name={labels[f]}
                                type="linear"
                                stroke={chartColor(f, i)}
                                strokeWidth={2}
                                strokeDasharray={i ? '4 3' : undefined}
                                connectNulls={false}
                                isAnimationActive={false}
                                dot={({ cx, cy, index }) => {
                                    // Keep isolated observations visible even in a long, mostly uncollected period.
                                    const isolated = data[index - 1]?.[f] == null && data[index + 1]?.[f] == null;
                                    if (
                                        cx == null ||
                                        cy == null ||
                                        data[index]?.[f] == null ||
                                        (!isolated && data.length > 7)
                                    )
                                        return <Fragment key={index} />;
                                    return (
                                        <circle
                                            key={index}
                                            className="recharts-line-dot"
                                            cx={cx}
                                            cy={cy}
                                            r={3}
                                            fill={chartColor(f, i)}
                                            stroke="none"
                                        />
                                    );
                                }}
                                activeDot={{
                                    r: 5,
                                    fill: chartColor(f, i),
                                    stroke: 'hsl(var(--background))',
                                    strokeWidth: 2,
                                }}
                            />
                        ))}
                    </LineChart>
                </ResponsiveContainer>
            </div>
            {fields.length > 1 && (
                <ul className="stat-line-legend">
                    {fields.map((f, i) => (
                        <li key={f}>
                            <i
                                className="stat-line-key"
                                data-dashed={i > 0 || undefined}
                                style={i ? { color: chartColor(f, i) } : { background: chartColor(f, i) }}
                            />
                            {labels[f]}
                            <span>（{metricUnit(f)}）</span>
                        </li>
                    ))}
                </ul>
            )}
        </div>
    );
}

type PieProps = { rows: Row[]; field: string; onPick?: (r: Row) => void; label?: (key: string) => string };
export function PiePlot({ rows, field, onPick, label }: PieProps) {
    const [hover, setHover] = useState<string>();
    const total = rows.reduce((n, row) => n + Number(row[field]), 0);
    if (!total) return <EmptyState />;
    const unit = metricUnit(field);
    const data = rows.map((row, i) => {
        const key = String(row.name),
            value = Number(row[field]);
        return {
            row,
            key,
            label:
                field === 'users' && key === 'unknown'
                    ? '无法判定'
                    : label && key !== 'rest'
                      ? label(key)
                      : display(row, 'name'),
            value,
            percent: ((100 * value) / total).toLocaleString('zh-CN', { maximumFractionDigits: 1 }) + '%',
            color: chartColor(key, i),
        };
    });
    return (
        <div className="stat-donut stat-chart-theme">
            <div className="stat-ring">
                <ResponsiveContainer width="100%" height="100%" minWidth={1}>
                    <PieChart accessibilityLayer title={labels[field] + '分布'}>
                        <Pie
                            data={data}
                            dataKey="value"
                            nameKey="label"
                            innerRadius="58%"
                            outerRadius="90%"
                            startAngle={90}
                            endAngle={-270}
                            cornerRadius={2}
                            paddingAngle={data.length > 1 ? 1 : 0}
                            stroke="hsl(var(--background))"
                            isAnimationActive={false}
                            onMouseEnter={(_, i) => setHover(data[i].key)}
                            onMouseLeave={() => setHover(undefined)}
                            onClick={(_, i) => onPick?.(data[i].row)}
                        >
                            {data.map((d) => (
                                <Cell
                                    key={d.key}
                                    fill={d.color}
                                    opacity={hover && hover !== d.key ? 0.53 : 1}
                                    cursor={onPick ? 'pointer' : undefined}
                                />
                            ))}
                        </Pie>
                        <Tooltip
                            isAnimationActive={false}
                            content={({ active, payload }) => {
                                const item = active && payload?.[0]?.payload;
                                return item ? (
                                    <ChartTip
                                        title={item.label}
                                        entries={[
                                            {
                                                name: labels[field],
                                                value:
                                                    item.value.toLocaleString() +
                                                    ' ' +
                                                    unit +
                                                    ' · ' +
                                                    item.percent,
                                                color: item.color,
                                            },
                                        ]}
                                    />
                                ) : null;
                            }}
                        />
                    </PieChart>
                </ResponsiveContainer>
                <div className="stat-ring-total" aria-hidden="true">
                    <strong>{total.toLocaleString()}</strong>
                    <span>{unit}</span>
                </div>
            </div>
            <ul className="stat-pie-legend">
                {data.map((d) => {
                    const parts = (
                        <>
                            <i className="stat-swatch" style={{ background: d.color }} />
                            <span className="stat-category">{d.label}</span>
                            <b>
                                {d.value.toLocaleString()} {unit}
                            </b>
                            <span className="stat-share">{d.percent}</span>
                        </>
                    );
                    return (
                        <li
                            key={d.key}
                            onMouseEnter={() => setHover(d.key)}
                            onMouseLeave={() => setHover(undefined)}
                        >
                            {onPick ? (
                                <button
                                    type="button"
                                    className="stat-legend-row"
                                    onFocus={() => setHover(d.key)}
                                    onBlur={() => setHover(undefined)}
                                    onClick={() => onPick(d.row)}
                                    aria-haspopup="dialog"
                                >
                                    {parts}
                                </button>
                            ) : (
                                <div className="stat-legend-row">{parts}</div>
                            )}
                        </li>
                    );
                })}
            </ul>
        </div>
    );
}
