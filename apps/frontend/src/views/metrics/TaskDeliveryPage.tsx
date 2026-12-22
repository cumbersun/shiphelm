import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { useMemo, useRef, useState, type ReactNode } from 'react';
import dayjs from 'dayjs';
import { Skeleton, Tooltip } from '@gate/gate-ui';
import type { ExpandedState, OnChangeFn, SortingState } from '@tanstack/react-table';
import { BusinessLineMultiCascader } from '@/components/BusinessLineMultiCascader';
import { ManagementDateRangePicker } from '@/components/advanced-entity/ManagementDatePicker';
import { getSelectableBusinessTreeCascaderOptions, useBusinessTreeQuery } from '@/api/parentBusinessApi';
import { readSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import { IconCalendarOff, IconCalendarStats, IconChevronDown, IconChevronRight, IconCircleCheck, IconClockExclamation, IconInfoCircle } from '@/ui/icons';
import { SelectChevronIcon } from '@/ui/SelectChevronIcon';
import { SelectClearButton } from '@/ui/SelectClearButton';
import { DataTable, createDataTableColumn, type DataTableColumnDef } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';
import { PageHeader } from '@/ui/PageHeader';
import { SearchInput } from '@/ui/SearchInput';
import { InlineLoading } from '@/ui/InlineLoading';
import { useTaskDelivery, type TaskDeliveryDimension, type TaskDeliveryGroup, type TaskDeliveryRange, type TaskDeliverySort, type TaskDeliveryTask } from '@/api/taskDeliveryApi';
import { formatTaskRate, taskDeliveryDimensionLabel, taskRateColor } from './taskDeliveryFormat';
import { businessDropdownPlacement, businessPanelWidth, syncBusinessSelection, type BusinessDropdownPlacement } from './taskDeliveryBusinessFilter';
import { MetricsCard, MetricsKpiStrip } from './MetricsLayout';
import { FormulaHint } from './FormulaHint';
import shellStyles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import metricsStyles from './MetricsPage.module.css';
import './TaskDeliveryPage.css';

const ranges: { id: TaskDeliveryRange; label: string }[] = [
    { id: '30', label: '近 30 天' },
    { id: '90', label: '近 90 天' },
    { id: 'quarter', label: '本季度' },
    { id: 'custom', label: '自定义' },
];

const dimensions: TaskDeliveryDimension[] = ['person', 'role', 'biz'];

const rateCellClass = '!h-auto !min-h-[52px] !py-2 align-middle';
const plainTableClass = 'task-delivery-table';

export function TaskDeliveryPage() {
    const [range, setRange] = useState<TaskDeliveryRange>('30');
    const [customRange, setCustomRange] = useState<[Date | null, Date | null]>(() => [dayjs().subtract(29, 'day').toDate(), dayjs().toDate()]);
    const [dimension, setDimension] = useState<TaskDeliveryDimension>('person');
    const [keyword, setKeyword] = useState('');
    const [businessIds, setBusinessIds] = useState<string[]>([]);
    const [sort, setSort] = useState<TaskDeliverySort>('onTimeRate');
    const [dir, setDir] = useState<'asc' | 'desc'>('asc');
    const [expanded, setExpanded] = useState<ExpandedState>({});
    const pageRef = useRef<HTMLDivElement>(null);
    const businessTriggerRef = useRef<HTMLDivElement>(null);
    const [businessPlacement, setBusinessPlacement] = useState<BusinessDropdownPlacement>({ position: 'bottom-end' });
    const businessTree = useBusinessTreeQuery(readSelectedProjectSpaceId());
    const businessOptions = useMemo(() => getSelectableBusinessTreeCascaderOptions(businessTree.data?.list ?? []), [businessTree.data?.list]);
    const [from, to] = customRange.map((date) => (date ? dayjs(date).format('YYYY-MM-DD') : ''));
    usePublishPageSnapshot({ filters: { range, from, to, dimension, keyword, businessIds, sort, dir },
        read: { unavailable: '此页仅限超级管理员，现有工作量工具没有任务交付度量的等价指标' } });
    const query = useTaskDelivery({ range, from, to, dimension, q: keyword, businessIds, sort, dir });
    const summary = query.data?.summary;
    const initialLoading = query.isLoading && !summary;
    const refreshing = query.isFetching && Boolean(summary);
    const groups = query.data?.groups ?? [];
    const shownDimension = query.data?.dimension ?? dimension;
    const filtered = Boolean(keyword.trim() || businessIds.length);
    const sorting = useMemo<SortingState>(() => [{ id: sort, desc: dir === 'desc' }], [sort, dir]);
    const columns = useMemo(() => taskDeliveryColumns(shownDimension), [shownDimension]);

    const resetExpanded = () => setExpanded({});
    const changeBusinessIds = (next: string[]) => { setBusinessIds(next); resetExpanded(); };
    const placeBusinessDropdown = () => {
        const trigger = businessTriggerRef.current?.getBoundingClientRect();
        const page = pageRef.current?.getBoundingClientRect();
        if (trigger && page) setBusinessPlacement(businessDropdownPlacement(trigger, page, businessPanelWidth(businessOptions)));
    };
    const onSortingChange: OnChangeFn<SortingState> = (updater) => {
        const next = typeof updater === 'function' ? updater(sorting) : updater;
        const column = next[0];
        if (!column || column.id === sort) {
            setDir((current) => current === 'asc' ? 'desc' : 'asc');
            return;
        }
        setSort(column.id as TaskDeliverySort);
        setDir(column.desc ? 'desc' : 'asc');
    };

    return (
        <div ref={pageRef} className={`task-delivery-page flex min-h-0 min-w-0 flex-1 flex-col ${shellStyles.page} ${metricsStyles.page}`}>
            <div className={shellStyles.surface}>
                <PageHeader title="任务度量" showIcon={false} variant="management" className={shellStyles.header} />
                <div className={`${shellStyles.body} ${shellStyles.scrollBody} task-delivery-body`}>
                    <div className={metricsStyles.filters}>
                        <div className="task-delivery-filters flex flex-wrap items-center gap-3">
                            <Segment value={range} options={ranges} onChange={(value) => { setRange(value); resetExpanded(); }} />
                            {range === 'custom' ? (
                                <div className="task-delivery-date-range w-[260px]">
                                    <ManagementDateRangePicker
                                        aria-label="自定义时间范围"
                                        value={customRange}
                                        inputFormat="YYYY-MM-DD"
                                        dropdownPosition="bottom-start"
                                        popoverOffset={4}
                                        withinPortal
                                        h="32px"
                                        r="99px"
                                        px="12px"
                                        fw={400}
                                        onChange={(value) => { setCustomRange(value ?? [null, null]); resetExpanded(); }}
                                    />
                                </div>
                            ) : null}
                            <SearchInput
                                value={keyword}
                                placeholder="搜索人名"
                                aria-label="搜索人名"
                                className="task-delivery-search w-[200px]"
                                onChange={(event) => { setKeyword(event.currentTarget.value); resetExpanded(); }}
                            />
                            <div className="task-delivery-business flex w-[260px] items-center gap-2">
                                <div ref={businessTriggerRef} className="min-w-0 flex-1">
                                    <BusinessLineMultiCascader
                                        value={businessIds}
                                        options={businessOptions}
                                        loading={businessTree.isLoading}
                                        searchable
                                        selectParentAsValue
                                        dropdownPosition={businessPlacement.position}
                                        popoverMaxWidth={businessPlacement.maxWidth}
                                        withinPortal
                                        className="w-full"
                                        targetComponent={(props) => <BusinessFilterTarget {...props} onClear={() => changeBusinessIds([])} />}
                                        onOpenChange={(opened) => { if (opened) placeBusinessDropdown(); }}
                                        onChange={(value) => changeBusinessIds(syncBusinessSelection(businessOptions, businessIds, value ?? []))}
                                    />
                                </div>
                                <Tooltip label="按任务创建时间统计" position="top" events={{ hover: true, focus: true }}>
                                    <span className="metrics-formula-hint-trigger shrink-0" tabIndex={0} role="img" aria-label="统计时间说明">
                                        <IconInfoCircle size={12} stroke={1.75} aria-hidden />
                                    </span>
                                </Tooltip>
                            </div>
                        </div>
                        <div className="task-delivery-filter-notes">
                            <span>{initialLoading ? <Skeleton w={106} h={11} aria-hidden /> : query.data?.asOf ? `数据截至 ${query.data.asOf}` : ''}</span>
                        </div>
                    </div>
                    {query.isError && !summary ? <EmptyState label="任务度量加载失败" /> : null}
                    {summary || initialLoading ? (
                        <div className={`${metricsStyles.content} task-delivery-content`} aria-busy={initialLoading || refreshing}>
                            {initialLoading ? <span role="status" className="sr-only">正在加载任务度量</span> : null}
                            <MetricsCard title="任务概览" plain>
                                <MetricsKpiStrip
                                    className="task-delivery-kpis"
                                    aria-label="任务概览"
                                    aria-busy={initialLoading || refreshing}
                                    items={[
                                        {
                                            key: 'onTimeRate', label: '按时完成率', value: summary ? <RateValue rate={summary.onTimeRate} /> : <Skeleton w={64} h="1.25em" aria-hidden />,
                                            detail: summary ? `按时完成 ${summary.onTime} / 应完成 ${summary.due}` : <Skeleton w="85%" h="1.4em" aria-hidden />,
                                            icon: <IconCircleCheck size={16} stroke={1.75} aria-hidden />,
                                            labelSuffix: <FormulaHint label="按时完成率计算逻辑" formula={'按时完成率 = 按时完成任务数 ÷ 应完成任务数。\n按时完成：任务完成日期未晚于计划完成日期；应完成：有计划完成日期，且已完成或已过计划完成日期。'} />,
                                        },
                                        {
                                            key: 'scheduleRate', label: '任务排期率', value: summary ? <RateValue rate={summary.scheduleRate} /> : <Skeleton w={64} h="1.25em" aria-hidden />,
                                            detail: summary ? `已排期 ${summary.scheduled} / 任务总数 ${summary.total}` : <Skeleton w="85%" h="1.4em" aria-hidden />,
                                            icon: <IconCalendarStats size={16} stroke={1.75} aria-hidden />,
                                            labelSuffix: <FormulaHint label="任务排期率计算逻辑" formula={'任务排期率 = 已排期任务数 ÷ 任务总数。\n已排期：有计划完成时间；验收/发布类只填截止日的任务按单日排期计，开始时间补为截止日。'} />,
                                        },
                                        {
                                            key: 'overdue', label: '逾期未完成',
                                            value: summary ? <span className={summary.overdueOpen > 0 ? 'text-[var(--color-function-error,#f04438)]' : ''}>{summary.overdueOpen}</span> : <Skeleton w={64} h="1.25em" aria-hidden />,
                                            detail: '已过计划完成日期仍未完成',
                                            icon: <IconClockExclamation size={16} stroke={1.75} aria-hidden />,
                                        },
                                        {
                                            key: 'unscheduled', label: '未排期任务', value: summary ? <span>{summary.unscheduled}</span> : <Skeleton w={64} h="1.25em" aria-hidden />,
                                            detail: '没有计划完成时间',
                                            icon: <IconCalendarOff size={16} stroke={1.75} aria-hidden />,
                                        },
                                    ]}
                                />
                            </MetricsCard>
                            <MetricsCard title="任务表现" desc="点击行查看任务明细 · 点击表头排序" plain extra={
                                <div className="flex flex-wrap items-center gap-3">
                                    {refreshing ? <span role="status" className="inline-flex items-center gap-1.5"><InlineLoading label="" aria-hidden />更新中</span> : null}
                                    <Segment
                                        value={dimension}
                                        options={dimensions.map((id) => ({ id, label: `按${taskDeliveryDimensionLabel[id]}` }))}
                                        onChange={(value) => { setDimension(value); resetExpanded(); }}
                                    />
                                </div>
                            }>
                                <DataTable
                                    className="task-delivery-list w-full !rounded-none !border-0"
                                    tableClassName={plainTableClass}
                                    loading={initialLoading}
                                    loadingVariant="skeleton"
                                    skeletonRowCount={8}
                                    bodyClassName={refreshing ? 'pointer-events-none opacity-60' : undefined}
                                    data={groups}
                                    columns={columns}
                                    getRowId={(group) => group.key}
                                    minTableWidth={960}
                                    sorting={sorting}
                                    onSortingChange={onSortingChange}
                                    manualSorting
                                    bordered={false}
                                    surface={false}
                                    hoverable
                                    onRowClick={({ row }) => row.toggleExpanded()}
                                    expandable={{
                                        hideExpandColumn: true,
                                        expanded,
                                        onExpandedChange: setExpanded,
                                        getCanExpand: () => true,
                                        renderExpanded: (row) => <TaskDetail dimension={shownDimension} tasks={row.original.tasks} />,
                                    }}
                                    empty={<EmptyState label={filtered ? '没有符合筛选条件的任务' : '暂无数据'} />}
                                />
                            </MetricsCard>
                        </div>
                    ) : null}
                </div>
            </div>
        </div>
    );
}

function RateValue({ rate }: { rate: number | null }) {
    return <span style={{ color: taskRateColor(rate) }}>{formatTaskRate(rate)}</span>;
}

function RateCell({ rate, part, total }: { rate: number | null; part: number; total: number }) {
    const color = taskRateColor(rate);
    const percent = rate == null ? null : Math.round(rate * 100);
    return (
        <div className="w-full min-w-[108px] pr-6 tabular-nums">
            <div className="flex items-center justify-between gap-2">
                <span style={{ color }}>{formatTaskRate(rate)}</span>
                {percent != null ? <span className="text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">{part}/{total}</span> : null}
            </div>
            {percent != null ? (
                <div className="relative z-[1] mt-1 h-1 w-full overflow-hidden rounded-full" style={{ background: 'color-mix(in srgb, var(--color-text-text-primary) 8%, transparent)' }}>
                    <div className="h-full rounded-full" style={{ width: `${percent}%`, background: color }} />
                </div>
            ) : null}
        </div>
    );
}

function taskDeliveryColumns(dimension: TaskDeliveryDimension): DataTableColumnDef<TaskDeliveryGroup>[] {
    const dimensionLabel = taskDeliveryDimensionLabel[dimension];
    return [
        createDataTableColumn<TaskDeliveryGroup>({
            id: 'name', header: dimensionLabel, accessorKey: 'name', minWidth: 180,
            cell: ({ row }) => (
                <span className="inline-flex min-w-0 items-center gap-1.5">
                    {row.getIsExpanded()
                        ? <IconChevronDown size={14} stroke={1.75} className="shrink-0 text-[var(--color-text-text-secondary)]" aria-hidden />
                        : <IconChevronRight size={14} stroke={1.75} className="shrink-0 text-[var(--color-text-text-secondary)]" aria-hidden />}
                    <span className="truncate">{row.original.name}</span>
                    {dimension === 'person' ? null : <span className="shrink-0 rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1.5 text-[12px] leading-5 text-[var(--color-text-text-secondary,#84888c)]">{row.original.people} 人</span>}
                </span>
            ),
        }),
        createDataTableColumn<TaskDeliveryGroup>({ id: 'total', header: '任务总数', accessorKey: 'total', align: 'right', enableSorting: true, width: 96 }),
        createDataTableColumn<TaskDeliveryGroup>({
            id: 'scheduleRate', header: '任务排期率', accessorFn: (row) => row.scheduleRate ?? -1, enableSorting: true, minWidth: 160,
            cell: ({ row }) => <RateCell rate={row.original.scheduleRate} part={row.original.scheduled} total={row.original.total} />,
            meta: { cellClassName: rateCellClass },
        }),
        createDataTableColumn<TaskDeliveryGroup>({
            id: 'onTimeRate', header: '按时完成率', accessorFn: (row) => row.onTimeRate ?? -1, enableSorting: true, minWidth: 160,
            cell: ({ row }) => <RateCell rate={row.original.onTimeRate} part={row.original.onTime} total={row.original.due} />,
            meta: { cellClassName: rateCellClass },
        }),
        createDataTableColumn<TaskDeliveryGroup>({ id: 'overdue', header: '逾期未完成', accessorKey: 'overdueOpen', align: 'right', enableSorting: true, width: 110 }),
        createDataTableColumn<TaskDeliveryGroup>({ id: 'unscheduled', header: '未排期', accessorKey: 'unscheduled', align: 'right', enableSorting: true, width: 96 }),
    ];
}

function TaskDetail({ dimension, tasks }: { dimension: TaskDeliveryDimension; tasks: TaskDeliveryTask[] }) {
    const columns = useMemo(() => taskDetailColumns(dimension), [dimension]);
    return (
        <div className="task-delivery-detail py-2">
            <DataTable
                data={tasks}
                columns={columns}
                getRowId={(task) => task.id}
                fixedHeader
                bordered={false}
                surface={false}
                hoverable
                tableClassName={plainTableClass}
                minTableWidth={dimension === 'person' ? 880 : 980}
                maxBodyHeight={360}
                virtualizeRows={{ estimatedRowHeight: 40, overscan: 6, threshold: 40 }}
                className="shrink-0 !rounded-none !border-0"
            />
        </div>
    );
}

function taskDetailColumns(dimension: TaskDeliveryDimension): DataTableColumnDef<TaskDeliveryTask>[] {
    const columns: DataTableColumnDef<TaskDeliveryTask>[] = [
        createDataTableColumn<TaskDeliveryTask>({ id: 'title', header: '任务', accessorKey: 'title', minWidth: 160, ellipsis: true, cell: ({ row }) => <CellText value={row.original.title || '未命名任务'} /> }),
    ];
    if (dimension !== 'person') {
        columns.push(createDataTableColumn<TaskDeliveryTask>({ id: 'ownerName', header: '负责人', accessorKey: 'ownerName', minWidth: 120, ellipsis: true, cell: ({ row }) => <CellText value={row.original.ownerName} /> }));
    }
    columns.push(
        createDataTableColumn<TaskDeliveryTask>({ id: 'requirementTitle', header: '所属需求', accessorKey: 'requirementTitle', minWidth: 180, ellipsis: true, cell: ({ row }) => <CellText value={row.original.requirementTitle || '—'} /> }),
        createDataTableColumn<TaskDeliveryTask>({ id: 'business', header: '业务线', accessorKey: 'business', minWidth: 120, ellipsis: true, cell: ({ row }) => <CellText value={row.original.business} /> }),
        createDataTableColumn<TaskDeliveryTask>({ id: 'start', header: '开始时间', accessorKey: 'start', width: 110, ellipsis: true, cell: ({ row }) => <DateText value={row.original.start} /> }),
        createDataTableColumn<TaskDeliveryTask>({ id: 'due', header: '计划完成', accessorKey: 'due', width: 110, ellipsis: true, cell: ({ row }) => <DateText value={row.original.due} /> }),
        createDataTableColumn<TaskDeliveryTask>({ id: 'done', header: '实际完成', accessorKey: 'done', width: 110, ellipsis: true, cell: ({ row }) => <DateText value={row.original.done} /> }),
        createDataTableColumn<TaskDeliveryTask>({ id: 'status', header: '状态', accessorKey: 'status', minWidth: 140, ellipsis: true, cell: ({ row }) => <CellText value={row.original.status} /> }),
    );
    return columns;
}

function CellText({ value, muted = false }: { value: string; muted?: boolean }) {
    return (
        <OverflowTooltipText className={`block w-full min-w-0 truncate ${muted ? 'text-[var(--color-text-text-tertiary,#a0a3a7)]' : ''}`} position="top">
            {value}
        </OverflowTooltipText>
    );
}

function DateText({ value }: { value: string }) {
    return <CellText value={value || '未填'} muted={!value} />;
}

const VISIBLE_BUSINESS_TAGS = 2;
const businessTagClass = 'inline-flex h-5 shrink-0 items-center rounded-full bg-[var(--color-bg-primary,#fff)] px-2 text-[12px] font-normal text-[var(--color-text-text-primary)]';

function BusinessFilterTarget({ value, selectedOptions, dropdownOpened, onClick, onClear }: {
    value: string[];
    selectedOptions: { value: string; label: ReactNode }[];
    dropdownOpened?: boolean;
    onClick: () => void;
    onClear: () => void;
}) {
    const labels = value.map((id) => String(selectedOptions.find((option) => option.value === id)?.label ?? id));
    const hidden = labels.length - VISIBLE_BUSINESS_TAGS;
    return (
        <div
            role="button"
            tabIndex={0}
            aria-label="业务线"
            aria-expanded={Boolean(dropdownOpened)}
            title={labels.join('、') || undefined}
            className="management-filter-control flex h-8 w-full cursor-pointer items-center gap-1 rounded-full pl-3 pr-2 text-[var(--color-text-text-secondary)]"
            onClick={(event) => { event.stopPropagation(); onClick(); }}
            onKeyDown={(event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); onClick(); } }}
        >
            <span className="flex min-w-0 flex-1 items-center gap-1 overflow-hidden">
                {labels.length ? (
                    <>
                        {labels.slice(0, VISIBLE_BUSINESS_TAGS).map((label, index) => <span key={value[index]} className={`${businessTagClass} min-w-0 max-w-[80px]`}><span className="truncate">{label}</span></span>)}
                        {hidden > 0 ? <span className={businessTagClass}>+{hidden}</span> : null}
                    </>
                ) : <span className="truncate text-[12px] text-[color-mix(in_srgb,var(--color-text-text-secondary)_75%,var(--color-text-text-primary))]">全部业务线</span>}
            </span>
            <SelectClearButton visible={labels.length > 0} onClear={onClear} />
            <SelectChevronIcon opened={dropdownOpened} />
        </div>
    );
}

function Segment<T extends string>({ value, options, onChange }: { value: T; options: { id: T; label: string }[]; onChange: (value: T) => void }) {
    return (
        <div className="box-border inline-flex h-8 items-stretch rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] p-0.5">
            {options.map((option) => (
                <button
                    key={option.id}
                    type="button"
                    aria-pressed={value === option.id}
                    className={`h-full cursor-pointer rounded-full px-3 text-[12px] ${value === option.id ? 'bg-[var(--color-bg-primary,#fff)] text-[var(--color-text-text-primary,#070808)]' : 'text-[var(--color-text-text-secondary,#84888c)]'}`}
                    onClick={() => onChange(option.id)}
                >
                    {option.label}
                </button>
            ))}
        </div>
    );
}
