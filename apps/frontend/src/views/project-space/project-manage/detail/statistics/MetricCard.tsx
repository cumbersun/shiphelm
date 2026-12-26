import { StatisticsIconButton } from './StatisticsIconButton';
import { useChartFocus } from './useChartFocus';
import { createContext, useContext, useEffect, useId, useMemo, useState } from 'react';
import { Button, Input, Select, Tabs } from '@/ui/compat';
import { DateRangePickerDesktop } from '@/ui/DatePicker';
import dayjs from 'dayjs';
import { MetricPlot } from './MetricPlot';
import { IconGripVertical, IconInfoCircle, IconTable, IconTrash } from '@/ui/icons';
import type { ChartProps } from './ChartCard';
import { defaultMetricView, metrics, views, type MetricKind } from './metricCatalog';
import { ChartPoint } from './ChartPoint';
import { buildMetric, type Snapshot, type DetailRow, type MetricGroup } from './metricData';

export const SnapshotContext = createContext<Snapshot | null>(null);
type Drill = (label: string, rows: DetailRow[], member?: MetricGroup['member'], seriesLabel?: string) => void;
export function MetricCard({
    card,
    kind,
    editing: editMode,
    allowFocus,
    narrow,
    onDetail,
    onChange,
    onRemove,
    onMove,
    first,
    last,
}: ChartProps & { kind: MetricKind }) {
    const data = useContext(SnapshotContext);
    const [window, setWindow] = useState(kind === 'releasePlan' ? 0 : 30);
    const [onlySuspended, setOnlySuspended] = useState(false);
    const [range, setRange] = useState<[Date | null, Date | null]>([null, null]);
    const [table, setTable] = useState(false);
    const [info, setInfo] = useState(false);
    const heading = useId();
    const def = metrics[kind],
        title = card.title || def.title;
    const focus = useChartFocus(title);
    const editing = editMode && !focus.expanded;
    const [temporaryView, setTemporaryView] = useState<number | null>(null);
    const view = (editing ? card.view : (temporaryView ?? card.view)) ?? defaultMetricView(kind);
    const [selectedFilter, setSelectedFilter] = useState(0);
    const [branch, setBranch] = useState('');
    useEffect(() => {
        setTemporaryView(null);
        setBranch('');
    }, [card.id, card.view, editMode]);
    useEffect(() => setSelectedFilter(0), [card.id, kind, editMode]);
    const modes = views[kind];
    const filters =
        kind === 'taskEffort' ? ['任务数', '预估人天', '缺估时任务历时'] : kind === 'schedule'
            ? ['未来 7 天', '过去 7 天']
            : kind === 'bugTypes'
              ? ['全部 Bug', '未关闭', '未关闭 P0/P1']
              : kind === 'bugStatus' && view
                ? ['未关闭', '全部 Bug']
                : kind === 'bugFinders' || (kind === 'discovery' && view)
                  ? ['全部严重度', '仅 P0/P1']
                  : kind === 'punctuality' && !view
                    ? ['近 28 个完整日', '近 7 个完整日']
                    : [];
    const filter = selectedFilter < filters.length ? selectedFilter : 0;
    const model = useMemo(
        () =>
            data &&
            buildMetric(
                kind,
                data,
                Math.max(0, window),
                onlySuspended,
                window === -1 && range[0] && range[1]
                    ? [dayjs(range[0]).format('YYYY-MM-DD'), dayjs(range[1]).format('YYYY-MM-DD')]
                    : undefined,
                view,
                filter,
                branch,
            ),
        [kind, data, window, onlySuspended, range, view, filter, branch],
    );
    if (!model) return null;
    const periodFilter = kind === 'bugDaily' || kind === 'bugCycle' || !view && ['releasePlan', 'cycle', 'discovery'].includes(kind);
    const windows =
        kind === 'bugDaily' ? [{ value: '7', label: '近 7 天' }, { value: '30', label: '近 30 天' }] : kind === 'releasePlan'
            ? [
                  { value: '0', label: '全量 · 按周' },
                  { value: '7', label: '未来 7 天' },
                  { value: '14', label: '未来 14 天' },
                  { value: '-1', label: '自选日期' },
              ]
            : [
                  { value: '30', label: '近 30 天' },
                  { value: '90', label: '近 90 天' },
                  { value: '0', label: '全部时间' },
              ];
    const drill: Drill = (label, rows, member, seriesLabel) => {
        if (!rows.length) return;
        onDetail({ title: title + ' · ' + label, chartTitle: title, rows, member, seriesLabel });
    };
    return focus.present(
        <section className="project-stat-card metric-card" aria-label={editing ? title : undefined} aria-labelledby={editing ? undefined : heading}>
            <header>
                {editing && !narrow && (
                    <span className="stat-grip" title="拖动卡片">
                        <IconGripVertical size={16} />
                    </span>
                )}
                {editing ? (
                    <Input
                        className="stat-card-title-input"
                        size="xs"
                        aria-label="卡片标题"
                        placeholder={def.title}
                        value={card.title}
                        maxLength={80}
                        onChange={(e) => onChange?.({ ...card, title: e.target.value })}
                    />
                ) : <h3 id={heading}>{title}</h3>}
                {editing ? (
                    onRemove && (
                        <StatisticsIconButton tooltip="移除卡片" aria-label={'移除' + title} onClick={onRemove}>
                            <IconTrash size={14} stroke={1.5} aria-hidden />
                        </StatisticsIconButton>
                    )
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
                    <Button type="text" size="xs" disabled={first} onClick={() => onMove?.(-1)}>
                        前移
                    </Button>
                    <Button type="text" size="xs" disabled={last} onClick={() => onMove?.(1)}>
                        后移
                    </Button>
                </div>
            )}
            {info && (
                <p className="stat-rule">
                    {view && kind === 'progress'
                        ? '按自然日计算创建至今的天数，进行中与挂起需求分别查看。'
                        : view && kind === 'releasePlan'
                          ? '按当前实际发布登记日计数，每条需求只计一次。'
                          : view && kind === 'discovery'
                            ? '按生产阶段 Bug 的登记日归日，可筛选 P0、P1。'
                            : def.rule}
                </p>
            )}
            {((modes && modes.length > 1) || filters.length > 0) && (
                <div className="stat-template-filters">
                    {modes && modes.length > 1 && (
                        <Tabs
                            type="capsules"
                            size="xs"
                            className="stat-view-tabs"
                            value={String(view)}
                            onChange={(value) => {
                                if (value === null || value === String(view)) return;
                                const next = Number(value);
                                setTemporaryView(next);
                                setBranch('');
                                if (editing) onChange?.({ ...card, view: next });
                            }}
                        >
                            <Tabs.List aria-label={title + '视图'}>
                                {modes.map((mode, index) => (
                                    <Tabs.Tab key={mode.label} value={String(index)}
                                        id={heading + '-view-' + index} aria-controls={heading + '-plot'}>
                                        {mode.label}
                                    </Tabs.Tab>
                                ))}
                            </Tabs.List>
                        </Tabs>
                    )}
                    {!!filters.length && (
                        <Select
                            size="xs"
                            aria-label={title + '范围'}
                            value={String(filter)}
                            allowDeselect={false}
                            data={filters.map((label, i) => ({ label, value: String(i) }))}
                            withinPortal={!!allowFocus}
                            zIndex={1040}
                            onChange={(v) => {
                                if (v === null) return;
                                setSelectedFilter(Number(v));
                                setBranch('');
                            }}
                        />
                    )}
                    {kind === 'bugTypes' && branch && (
                        <Button type="text" size="xs" onClick={() => setBranch('')}>
                            返回业务线
                        </Button>
                    )}
                </div>
            )}
            <div className="stat-meta">
                <div className="metric-summary">
                    <strong>{model.headline ?? model.total}</strong> {model.headlineUnit ?? model.unit}{' '}
                    <span>
                        {model.note ?? (kind === 'discovery' ? '按创建日期' : '当前快照')}
                        {kind === 'discovery' && !view && !table && ' · 表头表示严重度，色块深浅表示数量'}
                    </span>
                </div>
                {periodFilter && (
                    <Select
                        size="xs"
                        w={117}
                        aria-label={title + '时间窗口'}
                        value={String(window)}
                        data={windows}
                        allowDeselect={false}
                        withinPortal
                        zIndex={1040}
                        onChange={(v) => { if (v !== null) setWindow(Number(v)); }}
                    />
                )}
            </div>
            {kind === 'releasePlan' && !view && (
                <div className="metric-filters">
                    <button aria-pressed={onlySuspended} onClick={() => setOnlySuspended(!onlySuspended)}>
                        仅看挂起
                    </button>
                    {window === -1 && (
                        <DateRangePickerDesktop
                            size="xs"
                            locale="zh"
                            placeholder="选择起止日期"
                            inputFormat="YYYY-MM-DD"
                            allowSingleDateInRange
                            withinPortal
                            zIndex={1040}
                            value={range}
                            onChange={setRange}
                        />
                    )}
                </div>
            )}
            <div className="metric-scroll" id={heading + '-plot'}
                role={modes && modes.length > 1 ? 'tabpanel' : undefined}
                aria-labelledby={modes && modes.length > 1 ? heading + '-view-' + view : undefined}>
                <MetricPlot
                    kind={kind}
                    model={model}
                    selectBranch={setBranch}
                    canExpand={!branch}
                    table={table}
                    drill={drill}
                />
            </div>
            {!table && model.series.length > 1 && model.form !== 'matrix' && (
                <div className="metric-legend">
                    {model.series.map((s) => (
                        <span key={s.label}>
                            <i style={{ background: 'var(--stat-' + s.tone + ')' }} />
                            {s.label}
                        </span>
                    ))}
                </div>
            )}
            {!!model.lists?.length && (
                <div className="metric-lists">
                    {model.lists.map((l) => (
                        <ChartPoint
                            key={l.label}
                            group={l.label}
                            series="数量"
                            value={l.rows.length}
                            unit={kind === 'taskEffort' ? '项' : model.unit}
                            onClick={l.rows.length ? () => drill(l.label, l.rows) : undefined}
                        >
                            {l.label} <b>{l.rows.length}</b>
                        </ChartPoint>
                    ))}
                </div>
            )}
        </section>,
    );
}
