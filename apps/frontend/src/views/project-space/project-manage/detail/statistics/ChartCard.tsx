import { StatisticsIconButton } from './StatisticsIconButton';
import { useChartFocus } from './useChartFocus';
import { Button, Input, Select } from '@/ui/compat';
import { useId, useMemo, useState } from 'react';
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { IconGripVertical, IconInfoCircle, IconTable, IconTrash } from '@/ui/icons';
import { ChartPoint } from './ChartPoint';
import { chartTooltipStyle } from './chartTooltipStyle';
import { CreationHeatmap, PriorityDonut } from './DemoChartPlots';
import { chartData, chartDefinitions, type Card, type DemoRecord, type Period, type Scope } from './demoCharts';

import { isMetric } from './metricCatalog';
import { MetricCard } from './MetricCard';
import type { PropertyMember } from '@/ui/PropertyMembersList';
import { requirementStatusFill, type DetailRow } from './metricData';

const scopeOptions = [
    { value: 'all', label: '全部需求' },
    { value: 'priority', label: '高优先级' },
];
export type Detail = {
    title: string;
    rows: DetailRow[];
    sample?: boolean;
    member?: PropertyMember;
    seriesLabel?: string;
    chartTitle?: string;
};
export type ChartProps = {
    card: Card;
    period: Period;
    editing?: boolean;
    allowFocus?: boolean;
    narrow?: boolean;
    onDetail: (detail: Detail) => void;
    onChange?: (card: Card) => void;
    onRemove?: () => void;
    onMove?: (direction: number) => void;
    first?: boolean;
    last?: boolean;
};

export default function ChartCard(props: ChartProps) {
    return isMetric(props.card.kind) ? <MetricCard {...props} kind={props.card.kind} /> : <LegacyChart {...props} />;
}
function LegacyChart({
    card,
    period,
    editing: editMode,
    allowFocus,
    narrow,
    onDetail,
    onChange,
    onRemove,
    onMove,
    first,
    last,
}: ChartProps) {
    const [table, setTable] = useState(false);
    const [info, setInfo] = useState(false);
    const [temporaryScope, setTemporaryScope] = useState<Scope>('all');
    const heading = useId();
    const definition = chartDefinitions[card.kind];
    const title = card.title || definition.title;
    const focus = useChartFocus(title);
    const editing = editMode && !focus.expanded;
    const scope = card.scope === 'priority' ? 'priority' : temporaryScope;
    const { groups, days, priorities } = useMemo(() => chartData(period, scope), [period, scope]);
    const categories = card.kind === 'priority' ? priorities : groups;
    const grouped = card.kind === 'status' || card.kind === 'priority';
    const max = Math.max(1, ...groups.map((group) => group.rows.length));
    const details = (label: string, rows: DemoRecord[]) => {
        if (!rows.length) return;
        onDetail({ title: title + ' · ' + label, sample: true, rows: rows.map(({ id, title, state }) => ({ id, code: id, title, state })) });
    };
    return focus.present(
        <section className="project-stat-card" aria-label={editing ? title : undefined} aria-labelledby={editing ? undefined : heading}>
            <header>
                {editing && !narrow && (
                    <span className="stat-grip" title="拖动卡片" aria-hidden>
                        <IconGripVertical size={16} />
                    </span>
                )}
                {editing ? (
                    <Input
                        className="stat-card-title-input"
                        size="xs"
                        aria-label="卡片标题"
                        placeholder={definition.title}
                        value={card.title}
                        maxLength={80}
                        onChange={(e) => onChange?.({ ...card, title: e.target.value })}
                    />
                ) : <h3 id={heading}>{title}</h3>}
                {editing ? (
                    <StatisticsIconButton tooltip="移除卡片" aria-label={'移除' + title} onClick={onRemove}>
                        <IconTrash size={14} stroke={1.5} aria-hidden />
                    </StatisticsIconButton>
                ) : (
                    <>
                        <StatisticsIconButton
                            tooltip={info ? '收起统计口径' : '查看统计口径'}
                            aria-label={title + '统计口径'}
                            aria-expanded={info}
                            onClick={() => setInfo(!info)}
                        >
                            <IconInfoCircle size={14} aria-hidden />
                        </StatisticsIconButton>
                        <StatisticsIconButton
                            tooltip={table ? '切换为图表' : '切换为数据表'}
                            aria-label={title + '数据表'}
                            aria-pressed={table}
                            onClick={() => setTable(!table)}
                        >
                            <IconTable size={14} aria-hidden />
                        </StatisticsIconButton>
                    </>
                )}
                {allowFocus && focus.button}
            </header>
            {editing && (
                <div className="stat-card-settings">
                    <Select
                        aria-label="共享条件"
                        value={card.scope}
                        size="xs"
                        w={116}
                        data={scopeOptions}
                        allowDeselect={false}
                        withinPortal
                        keepMounted={false}
                        zIndex={1025}
                        onChange={(value) => { if (value) onChange?.({ ...card, scope: value as Scope }); }}
                    />
                    <Button size="xs" type="text" disabled={first} onClick={() => onMove?.(-1)}>
                        前移
                    </Button>
                    <Button size="xs" type="text" disabled={last} onClick={() => onMove?.(1)}>
                        后移
                    </Button>
                </div>
            )}
            <div className="stat-meta">
                <span>{card.kind === 'trend' ? '按事件日期' : '按创建日期'} · 历史示例</span>
                {!editing && (
                    <Select
                        aria-label={title + '临时筛选'}
                        value={scope}
                        disabled={card.scope === 'priority'}
                        size="xs"
                        w={116}
                        data={scopeOptions}
                        allowDeselect={false}
                        withinPortal
                        keepMounted={false}
                        zIndex={1025}
                        onChange={(value) => { if (value) setTemporaryScope(value as Scope); }}
                    />
                )}
            </div>
            {info && !editing && <p className="stat-rule">{definition.rule}</p>}
            <div className="stat-plot">
                {card.kind === 'status' &&
                    !table &&
                    groups.map((group) => (
                        <ChartPoint
                            group={group.name}
                            series="需求数"
                            value={group.rows.length}
                            unit="项"
                            key={group.name}
                            className="stat-bar"
                            onClick={!editing && group.rows.length ? () => details(group.name, group.rows) : undefined}
                            aria-label={group.name + '，' + group.rows.length + '项'}
                        >
                            <span>{group.name}</span>
                            <i>
                                <b style={{ width: (100 * group.rows.length) / max + '%', background: requirementStatusFill(group.name) }} />
                            </i>
                            <strong>{group.rows.length}</strong>
                        </ChartPoint>
                    ))}
                {card.kind === 'trend' && !table && (
                    <>
                        <div className="stat-lines">
                            <ResponsiveContainer width="100%" height="100%" debounce={editing ? 64 : 0}>
                                <LineChart
                                    data={days}
                                    margin={{ left: -22, right: 12, top: 8, bottom: 2 }}
                                    onClick={(event) => {
                                        const day = days.find((item) => item.label === event.activeLabel);
                                        if (!editing && day)
                                            details(day.label, [
                                                ...new Map(
                                                    [...day.created, ...day.completed].map((row) => [row.id, row]),
                                                ).values(),
                                            ]);
                                    }}
                                >
                                    <CartesianGrid vertical={false} stroke="var(--stat-line)" />
                                    <XAxis
                                        dataKey="label"
                                        stroke="var(--stat-axis)"
                                        tickLine={false}
                                        axisLine={false}
                                        minTickGap={22}
                                        fontSize={11}
                                    />
                                    <YAxis
                                        stroke="var(--stat-axis)"
                                        allowDecimals={false}
                                        tickLine={false}
                                        axisLine={false}
                                        fontSize={11}
                                    />
                                    <Tooltip
                                        cursor={{ stroke: 'var(--stat-axis)', strokeDasharray: '3 3' }}
                                        itemStyle={{ color: 'var(--color-text-text-primary)' }}
                                        contentStyle={chartTooltipStyle}
                                        formatter={(value, name) => [String(value) + ' 项', name]}
                                    />
                                    <Line
                                        dataKey="opened"
                                        name="新增"
                                        stroke="var(--stat-blue-strong)"
                                        strokeWidth={2}
                                        dot={{ r: 3, fill: 'var(--stat-blue-strong)', stroke: 'none' }}
                                        activeDot={{ r: 5, fill: 'var(--stat-blue-strong)', stroke: 'none' }}
                                        isAnimationActive={false}
                                    />
                                    <Line
                                        dataKey="closed"
                                        name="完成"
                                        stroke="var(--stat-green-strong)"
                                        strokeDasharray="5 3"
                                        strokeWidth={2}
                                        dot={{ r: 3, fill: 'var(--stat-green-strong)', stroke: 'none' }}
                                        activeDot={{ r: 5, fill: 'var(--stat-green-strong)', stroke: 'none' }}
                                        isAnimationActive={false}
                                    />
                                </LineChart>
                            </ResponsiveContainer>
                        </div>
                        <div className="stat-legend">
                            <span>新增</span>
                            <span>完成</span>
                        </div>
                    </>
                )}
                {!table && card.kind === 'priority' && (
                    <PriorityDonut groups={priorities} editing={editing} detail={details} />
                )}
                {!table && card.kind === 'heatmap' && (
                    <CreationHeatmap days={days} editing={editing} detail={details} />
                )}
                {table && (
                    <table>
                        <thead>
                            <tr>
                                <th>{grouped ? (card.kind === 'priority' ? '优先级' : '状态') : '日期'}</th>
                                <th>{grouped ? '需求数' : '新增'}</th>
                                {card.kind === 'trend' && <th>完成</th>}
                            </tr>
                        </thead>
                        <tbody>
                            {grouped
                                ? categories.map((g) => (
                                      <tr key={g.name}>
                                          <td>{g.name}</td>
                                          <td>
                                              <button aria-disabled={!g.rows.length} onClick={g.rows.length ? () => details(g.name, g.rows) : undefined}>{g.rows.length}</button>
                                          </td>
                                      </tr>
                                  ))
                                : days.map((d) => (
                                      <tr key={d.date}>
                                          <td>{d.date}</td>
                                          <td>
                                              <button aria-disabled={!d.created.length} onClick={d.created.length ? () => details(d.label + ' 新增', d.created) : undefined}>
                                                  {d.opened}
                                              </button>
                                          </td>
                                          {card.kind === 'trend' && (
                                              <td>
                                                  <button aria-disabled={!d.completed.length} onClick={d.completed.length ? () => details(d.label + ' 完成', d.completed) : undefined}>
                                                      {d.closed}
                                                  </button>
                                              </td>
                                          )}
                                      </tr>
                                  ))}
                        </tbody>
                    </table>
                )}
            </div>
        </section>
    );
}
