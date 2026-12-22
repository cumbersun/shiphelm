import { RecommendedPlot } from './RecommendedPlot';
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties } from 'react';
import { createPortal } from 'react-dom';
import { chartTooltipStyle } from './chartTooltipStyle';
import { EmptyState } from '@/ui/EmptyState';
import { chartDensity, densityFill } from './chartDensity';
import { MetricPerson } from './MetricPerson';
import type { MetricKind } from './metricCatalog';
import { requirementStatusFill, requirementStatusTone, type DetailRow, type MetricGroup, type MetricModel } from './metricData';

const groupTitle = (g: MetricGroup) => g.member ? <MetricPerson person={g.member} /> : g.label;
type Hit = { index: number; series: number | null; anchor: HTMLElement };
type Props = { selectBranch?: (key: string) => void; canExpand?: boolean; model: MetricModel; kind: MetricKind; table: boolean; drill: (label: string, rows: DetailRow[], member?: MetricGroup['member'], seriesLabel?: string) => void };

export function MetricPlot({ model, kind, table, drill, selectBranch, canExpand }: Props) {
    const { groups, series, unit } = model;
    const weighted = model.form === 'bars' && !!model.valueUnit;
    const matrix = table || model.form === 'matrix';
    const columns = !matrix && model.form === 'columns';
    const totals = useMemo(() => groups.map(g => g.cells.reduce((sum, rows) => sum + rows.length, 0)), [groups]);
    const max = Math.max(0, ...(weighted ? groups.map(g => g.value ?? 0) : totals)) || 1;
    const maxCell = useMemo(() => matrix ? Math.max(1, ...groups.flatMap(g => g.cells.map(c => c.length))) : 1, [groups, matrix]);
    const [hit, setHit] = useState<Hit | null>(null);
    const active = hit !== null;
    const group = hit && groups[hit.index];
    const tooltip = useRef<HTMLDivElement>(null);
    const tooltipId = useId();

    function activate(target: EventTarget | null) {
        if (!(target instanceof Element)) return;
        const band = target.closest<HTMLElement>('[data-metric-band]');
        if (!band) { setHit(null); return; }
        const mark = target.closest<HTMLElement>('[data-series]');
        const index = Number(band.dataset.metricBand);
        const s = mark ? Number(mark.dataset.series) : null;
        if (matrix && !mark) { setHit(null); return; }
        // Moving between stacked segments changes the content, but keeps the band anchor.
        const anchor = matrix && mark ? mark : band;
        setHit(previous => previous?.anchor === anchor && previous.series === s ? previous : { index, series: s, anchor });
    }

    useLayoutEffect(() => {
        const tip = tooltip.current;
        if (!hit || !tip) return;
        const rect = hit.anchor.getBoundingClientRect();
        const x = Math.max(8, Math.min(window.innerWidth - tip.offsetWidth - 8, rect.left + rect.width / 2 - tip.offsetWidth / 2));
        const y = rect.top > tip.offsetHeight + 16 ? rect.top - tip.offsetHeight - 6 : Math.min(window.innerHeight - tip.offsetHeight - 8, rect.bottom + 6);
        // A new portal has no previous anchor. Only animate moves after its first placement.
        tip.toggleAttribute('data-moving', Boolean(tip.style.transform));
        tip.style.transform = `translate(${Math.round(x)}px, ${Math.round(Math.max(8, y))}px)`;
    }, [hit, group]);
    useEffect(() => {
        if (!active) return;
        const hide = () => setHit(null);
        window.addEventListener('scroll', hide, true);
        window.addEventListener('resize', hide);
        return () => { window.removeEventListener('scroll', hide, true); window.removeEventListener('resize', hide); };
    }, [active]);
    useEffect(() => { setHit(null); }, [model, table]);

    if (!model.total) return <EmptyState label={model.empty || '暂无数据'} />;
    if(!table && !['bars','columns','matrix'].includes(model.form)) return <RecommendedPlot model={model} drill={drill} selectBranch={key=>selectBranch?.(key)} canExpand={!!canExpand}/>;
    const tone = (g: MetricGroup, i: number) => kind === 'progress' && model.form === 'bars' ? requirementStatusTone(g.label) : series[i].tone;
    function markFill(g: MetricGroup, i: number) {
        const family = tone(g, i);
        if (matrix && !table) return densityFill(kind==='bugStatus' ? (g.tone||'blue') : family, chartDensity(g.cells[i].length, maxCell));
        if (kind === 'progress' && model.form === 'bars') return requirementStatusFill(g.label);
        return `var(--stat-${family})`;
    }
    function point(g: MetricGroup, index: number, i: number) {
        const rows = g.cells[i], count = rows.length;
        const value = weighted ? g.value : count;
        if (!matrix && !count) return null;
        const label = g.label + ' · ' + series[i].label;
        const markTone = tone(g, i);
        const density = matrix ? chartDensity(count, maxCell) : undefined;
        const style: CSSProperties & { '--mark-outline': string; '--mark-fill'?: string } = {
            '--mark-outline': `var(--stat-${markTone}-strong)`,
            ...(density ? { '--mark-fill': markFill(g, i) } : {
                [columns ? 'height' : 'width']: (100 * (value ?? 0) / max) + '%',
                background: markFill(g, i),
            }),
        };
        return <button key={i} type="button" data-series={i} data-density={density} style={style}
            aria-label={label + '，' + (value ?? '无样本') + (weighted ? model.valueUnit : '')} aria-disabled={!count}
            aria-describedby={hit?.index === index && hit.series === i ? tooltipId : undefined}
            onClick={count ? () => drill(label, rows, g.member, series[i].label) : undefined}>{matrix ? (model.form==='duration' ? g.value+' 天' : value ?? '—') : null}</button>;
    }
    function total(g: MetricGroup, index: number) {
        const value = weighted ? g.value ?? '—' : totals[index];
        return <button type="button" className={columns ? 'metric-column-count' : 'metric-count'}
            aria-label={g.label + '合计，' + value} aria-disabled={!totals[index]}
            onClick={totals[index] ? () => drill(g.label, g.cells.flat(), g.member) : undefined}>{value}</button>;
    }
    return <div className={'metric-interactive-plot' + (columns ? ' vertical' : '')}
        onMouseOver={e => activate(e.target)} onMouseLeave={() => setHit(null)}
        onFocus={e => activate(e.target)} onBlur={e => { if (!e.currentTarget.contains(e.relatedTarget)) setHit(null); }}
        onKeyDown={e => { if (e.key === 'Escape' && hit) { e.stopPropagation(); setHit(null); } }}
        onClickCapture={() => setHit(null)}>
        {matrix ? <table className={'metric-matrix' + (table ? ' plain' : '')}>
            <thead><tr><th>{kind === 'discovery' && model.form === 'matrix' ? '发现阶段' : '分组'}</th>{series.map((s,i) => <th key={s.label} data-severity={kind === 'discovery' ? s.label : undefined}
                    data-schedule={kind === 'assignment' || undefined}
                    style={kind === 'assignment' ? { '--series-fill': `var(--stat-${s.tone})` } as CSSProperties : undefined} data-highlight={hit?.series === i || undefined}>{s.label}</th>)}</tr></thead>
            <tbody>{groups.map((g,index) => <tr key={g.key} data-metric-band={index} data-highlight={hit?.index === index || undefined}>
                <th>{groupTitle(g)}</th>{g.cells.map((_,i) => <td key={i} data-highlight={hit?.series === i || undefined}>{point(g,index,i)}</td>)}
            </tr>)}</tbody>
        </table> : <div className={columns ? 'metric-columns' : 'metric-bars'}>
            {groups.map((g,index) => <div key={g.key} data-metric-band={index} data-highlight={hit?.index === index || undefined} className={columns ? 'metric-column' : 'metric-bar'}>
                {columns ? total(g,index) : <button type="button" className="metric-group-label" aria-disabled={!totals[index]}
                    onClick={totals[index] ? () => drill(g.label,g.cells.flat(),g.member) : undefined}>{groupTitle(g)}</button>}
                <div className={columns ? 'metric-column-track' : 'metric-track'}>{g.cells.map((_,i) => point(g,index,i))}</div>
                {columns ? <span>{g.label}</span> : total(g,index)}
            </div>)}
        </div>}
        {hit && group && createPortal(<div ref={tooltip} role="tooltip" id={tooltipId} className="metric-shared-tooltip" style={chartTooltipStyle}>
            <strong>{groupTitle(group)}</strong>
            {series.map((s,i) => (!matrix || hit.series === i) && <div className="metric-tooltip-series" key={s.label} data-current={hit.series === i || undefined}>
                {!table && <i style={{ background: markFill(group, i) }} />}{s.label} · {weighted ? group.value ?? '—' : group.cells[i].length} {weighted ? model.valueUnit : s.unit ?? unit}{weighted && ' · ' + group.cells[i].length + ' 项任务'}{model.form==='duration' && ' · 逾期 '+group.value+' 天'}
            </div>)}
            {kind === 'bugOwners' && hit.series !== 0 && <small>其他严重度含 P2–P4 及未定级，其中未定级 {group.ungradedBugs ?? 0} 个</small>}
            {!matrix && series.length > 1 && <div className="metric-tooltip-total">分组合计 · {totals[hit.index]} {unit}</div>}
        </div>, document.body)}
    </div>;
}
