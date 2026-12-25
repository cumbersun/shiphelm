import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { propertyPersonName } from '@/ui/propertyPresentation';
import { ListPersonCell } from '@/components/advanced-entity/ListPeopleCell';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { CreateButton } from '@/ui';
import { AppliedFilterItems } from '@/components/advanced-entity/AppliedFilterItems';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import { MANAGEMENT_DATA_TABLE_CLASS_NAME, managementFilterSelectClassNames, MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_STYLES, MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { useEffect, useMemo, useRef, useState, type ComponentRef } from 'react';
import { Form } from 'antd';
import { IconFilter as Filter, IconCheck as Check, IconChevronDown as ChevronDown, IconPencil, IconTrash, IconCalendar, IconChevronRight } from '@/ui/icons';
import {
    Avatar,
    Button as GateButton,
    Input as GateInput,
    Loading,
    Modal as GateModal,
    Select as GateSelect,
    Tag as GateTag,
    Selector,
    showNotification,
} from '@gate/gate-ui';
import {
    DatePickerDesktop,
    DateRangePickerDesktop,
    type DateRangePickerRef,
} from '@/ui/DatePicker';
import dayjs, { type Dayjs } from 'dayjs';
import {
    formatIterationName,
    type IterationCalendarItem,
    type IterationPhaseDTO,
    type IterationType,
    useBatchCreateIterationCalendarsMutation,
    useCreateIterationMutation,
    useDeleteIterationMutation,
    useIterationCalendarPreviewMutation,
    useIterationCalendarsQuery,
    usePatchIterationCalendarMutation,
} from '@/api/iterationApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import styles from './ProjectSpaceManagementRenewal.module.css';
import {
    DataTable,
    PageHeader,
    SearchInput,
    SectionHeaderTitle,
    Tag as UiTag,
    createDataTableColumn,
    type DataTableColumnDef,
} from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import {
    CALENDAR_FILTER_MAX_DAYS,
    buildCalendarQuery,
    createDefaultCalendarRange,
    getCalendarRangeDays,
} from './iterationCalendarRange';
import { SprintDeleteConfirm } from './SprintDeleteConfirm';

type SprintType = IterationType;

type SprintRow = {
    iterationId?: string;
    id: string;
    name: string;
    displayName: string;
    type: SprintType;
    startDate: string;
    endDate: string;
    period: string;
    source: 'manual' | 'auto' | string;
    sourceLabel: string;
    creator: string;
    creatorAvatarUrl?: string;
    phases: IterationPhaseDTO[];
};

type AutoGeneratePreviewRow = {
    id: string;
    name: string;
    displayName: string;
    phases: IterationPhaseDTO[];
};

const sourceOptions = [
    { label: '全部来源', value: 'all' },
    { label: '手工新建', value: 'manual' },
    { label: '自动生成', value: 'auto' },
];

const weekdayText = ['日', '一', '二', '三', '四', '五', '六'];
const calendarLabelColumnWidth = 136;
const calendarDayColumnWidth = 100;
const systemAdminRoles = new Set(['ADMIN', 'SYSTEM_ADMIN', 'SUPER_ADMIN']);

function isSystemAdminUser(user?: { is_super_admin?: boolean; roles?: string[] } | null) {
    return user?.is_super_admin === true || (user?.roles ?? []).some((role) => systemAdminRoles.has(role.toUpperCase()));
}

function getSprintSequencePlaceholder(type: SprintType) {
    return type === 'week' ? '单周示例：30，对应Week30' : '双周示例：30，对应Sprint30';
}

function getSprintCreateTypeLabel(type: SprintType) {
    return type === 'week' ? '单周迭代 (Week)' : '双周迭代 (Sprint)';
}

function SprintCreateFieldLabel({ children }: { children: string }) {
    return (
        <span className="inline-flex items-center gap-1 text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
            <span className="text-[var(--color-text-text-error,var(--app-danger))]">*</span>
            {children}
        </span>
    );
}

function AutoGenerateStepChevronIcon() {
    return <IconChevronRight size={12} stroke={1.5} className="shrink-0 text-[var(--color-text-text-tertiary,var(--app-text-muted))]" aria-hidden />;
}

function AutoGenerateSteps({ step }: { step: 1 | 2 }) {
    return (
        <div
            className="inline-flex h-[28px] w-[214px] items-center gap-2 self-start rounded-md bg-[var(--color-cmpt-input,var(--app-surface-alt))] p-0.5"
            data-node-id="2338:318567"
        >
            <div className={`flex h-6 w-[62px] items-center gap-1.5 rounded px-2 text-[12px] font-medium leading-[1.3] ${step === 1 ? 'bg-[var(--color-layer-active,var(--app-surface))] text-[var(--color-text-text-primary,var(--app-text))]' : 'text-[var(--color-text-text-success,#2BC235)]'}`}>
                <span className={`inline-flex size-4 shrink-0 items-center justify-center rounded-[3px] text-center text-[12px] font-semibold leading-none text-[var(--color-text-inverse-primary,white)] ${step === 1 ? 'bg-[var(--color-bg-inverse-primary,var(--app-text))]' : 'bg-[var(--color-text-text-success,#2BC235)]'}`}>
                    {step === 2 ? <Check size={11} strokeWidth={3} aria-hidden /> : '1'}
                </span>
                参数
            </div>
            <AutoGenerateStepChevronIcon />
            <div className={`flex h-6 w-[120px] items-center gap-1.5 rounded px-2 text-[12px] font-medium leading-[1.3] ${step === 2 ? 'bg-[var(--color-layer-active,var(--app-surface))] text-[var(--color-text-text-primary,var(--app-text))]' : 'text-[var(--color-text-text-secondary,var(--app-text-secondary))]'}`}>
                <span className={`inline-flex size-4 shrink-0 items-center justify-center rounded-[3px] text-center text-[12px] font-semibold leading-none text-[var(--color-text-inverse-primary,white)] ${step === 2 ? 'bg-[var(--color-bg-inverse-primary,var(--app-text))]' : 'bg-[var(--color-text-text-tertiary,var(--app-text-muted))]'}`}>2</span>
                预览-编辑-生成
            </div>
        </div>
    );
}

function isWorkday(date: Dayjs) {
    const day = date.day();
    return day >= 1 && day <= 5;
}

function buildWorkdaysBetween(start: string, end: string) {
    const days: Dayjs[] = [];
    let cursor = dayjs(start).startOf('day');
    const last = dayjs(end).startOf('day');
    while (!cursor.isAfter(last, 'day')) {
        if (isWorkday(cursor)) {
            days.push(cursor);
        }
        cursor = cursor.add(1, 'day');
    }
    return days.length > 0 ? days : [dayjs(start).startOf('day')];
}

function getSourceLabel(source?: string) {
    if (source === 'auto') return '自动生成';
    if (source === 'manual') return '手工新建';
    return source || '-';
}

function toSprintRow(item: IterationCalendarItem): SprintRow {
    return {
        iterationId: item.iteration.id,
        id: item.iteration.id || `${item.iteration.iterationType}-${item.iteration.year}-${item.iteration.sequence}`,
        name: item.iteration.name,
        displayName: formatIterationName(item.iteration),
        type: item.iteration.iterationType,
        startDate: item.iteration.startDate,
        endDate: item.iteration.endDate,
        period: `${item.iteration.startDate} — ${item.iteration.endDate}`,
        source: item.iteration.source || '',
        sourceLabel: getSourceLabel(item.iteration.source),
        creator: item.iteration.creator?.username || (item.iteration.createdBy ? '未知用户' : '-'),
        creatorAvatarUrl: item.iteration.creator?.avatarUrl,
        phases: item.phases ?? [],
    };
}

function CalendarActionIcon() {
    return <IconCalendar size={14} stroke={1.5} className="shrink-0" aria-hidden />;
}

function CalendarEditIcon() {
    return <IconPencil size={16} stroke={1.5} className="shrink-0" aria-hidden />;
}

function DeleteActionIcon() {
    return <IconTrash size={16} stroke={1.5} className="shrink-0" aria-hidden />;
}

function getPhaseStyle(phase: IterationPhaseDTO) {
    if (phase.key === 'requirement_sort' || phase.name.includes('梳理')) {
        return '!bg-[var(--codrive-v5-iteration-requirement-sort)] text-[var(--codrive-v5-iteration-text)]';
    }
    if (phase.key === 'design' || phase.name.includes('设计')) {
        return '!bg-[var(--codrive-v5-iteration-design)] text-[var(--codrive-v5-iteration-text)]';
    }
    if (phase.category === 'execution' || phase.key === 'execution') {
        return '!bg-[var(--codrive-v5-iteration-execution)] text-[var(--codrive-v5-iteration-text)]';
    }
    if (phase.key.includes('review') || phase.name.includes('评审')) {
        return '!bg-[var(--codrive-v5-iteration-review)] text-[var(--codrive-v5-iteration-text)]';
    }
    if (phase.key.includes('planning') || phase.name.includes('排期') || phase.name.includes('计划')) {
        return '!bg-[var(--codrive-v5-iteration-planning)] text-[var(--codrive-v5-iteration-text)]';
    }
    if (phase.key.includes('retrospective') || phase.name.includes('复盘') || phase.name.includes('回顾')) {
        return '!bg-[var(--codrive-v5-iteration-retrospective)] text-[var(--codrive-v5-iteration-text)]';
    }
    return '!bg-[var(--codrive-v5-iteration-other-release)] text-[var(--codrive-v5-iteration-text)]';
}

function getReleaseHeaderClass(type: SprintType, day: Dayjs) {
    if (type === 'week') {
        return day.day() === 1 ? '!bg-[var(--codrive-v5-iteration-app-release)] !text-white' : '';
    }
    if (type === 'biweek') {
        if (day.day() === 1) return '!bg-[var(--codrive-v5-iteration-app-release)] !text-white';
        if (day.day() === 4) return '!bg-[var(--codrive-v5-iteration-other-release)] !text-white';
    }
    return '';
}

function getPhaseGridRange(phase: IterationPhaseDTO, previewDays: Dayjs[]) {
    const start = dayjs(phase.startDate).startOf('day');
    const end = dayjs(phase.endDate).startOf('day');
    const startIndex = previewDays.findIndex((day) => !day.isBefore(start, 'day'));
    let endIndex = -1;
    for (let index = previewDays.length - 1; index >= 0; index -= 1) {
        if (!previewDays[index].isAfter(end, 'day')) {
            endIndex = index;
            break;
        }
    }
    if (startIndex < 0 || endIndex < 0 || endIndex < startIndex) return null;
    return {
        start: startIndex + 1,
        span: endIndex - startIndex + 1,
    };
}

function buildCalendarDaysFromRows(rows: SprintRow[]) {
    const allDates = rows.flatMap((row) => [
        row.startDate,
        row.endDate,
        ...row.phases.flatMap((phase) => [phase.startDate, phase.endDate]),
    ]).filter(Boolean);
    if (allDates.length === 0) return [];

    const minDate = allDates.reduce((min, value) => (dayjs(value).isBefore(dayjs(min), 'day') ? value : min), allDates[0]);
    const maxDate = allDates.reduce((max, value) => (dayjs(value).isAfter(dayjs(max), 'day') ? value : max), allDates[0]);
    return buildWorkdaysBetween(minDate, maxDate);
}

function cloneCalendarItems(items: IterationCalendarItem[]) {
    return items.map((item) => ({
        iteration: { ...item.iteration },
        phases: item.phases.map((phase) => ({ ...phase })),
    }));
}

function sprintRowToCalendarItem(row: SprintRow): IterationCalendarItem {
    return {
        iteration: {
            id: row.id,
            year: dayjs(row.startDate).year(),
            sequence: Number(row.name.match(/\d+/)?.[0] ?? 0),
            name: row.name,
            iterationType: row.type,
            startDate: row.startDate,
            endDate: row.endDate,
            source: row.source,
        },
        phases: row.phases.map((phase) => ({ ...phase })),
    };
}

function getPhaseColumns(items: IterationCalendarItem[]) {
    const seen = new Set<string>();
    const columns: IterationPhaseDTO[] = [];
    items.forEach((item) => {
        item.phases.forEach((phase) => {
            if (seen.has(phase.key)) return;
            seen.add(phase.key);
            columns.push(phase);
        });
    });
    return columns;
}

function SprintTypeTag({ type }: { type: SprintType }) {
    return (
        <UiTag variant="priority" tone="p2">
            {type === 'week' ? '单周' : '双周'}
        </UiTag>
    );
}

function CalendarBlank({ text = '暂无已生成的迭代日历' }: { text?: string }) {
    return (
        <div className="flex h-[132px] items-center justify-center rounded-lg border border-dashed border-[var(--app-border)] bg-[var(--app-surface)]">
            <div className="text-center">
                <EmptyState className="!py-0" label={text} />
                <div className="mt-2 text-[13px] text-[var(--app-text-muted)]">
                    管理员点击「自动生成迭代日历」，预览编辑并生成后展示于此。
                </div>
            </div>
        </div>
    );
}

function IterationPermissionDenied() {
    return (
        <div className="flex h-full min-h-[520px] flex-col items-center justify-center bg-[var(--app-surface-alt)] px-6 text-center">
            <div className="mb-8 text-[58px] leading-none">🔒</div>
            <div className="text-[24px] font-semibold text-[var(--app-text)]">无权限访问</div>
            <div className="mt-5 max-w-[620px] text-[18px] font-medium leading-8 text-[var(--app-text-muted)]">
                「空间配置」「迭代管理」均在管理员能力范围内。迭代管理挂载于系统管理，仅空间管理员 / 系统管理员可进入与维护。
            </div>
            <GateButton
                type="primary"
                size="lg"
                h={48}
                radius={8}
                className="mt-8 !px-7 !text-[16px] !font-semibold"
                onClick={() => showNotification({
                    type: 'information',
                    message: '请联系系统管理员将当前账号设为空间管理员后刷新页面',
                })}
            >
                切换为空间管理员并进入迭代管理
            </GateButton>
        </div>
    );
}

function SprintTable({
    rows,
    loading,
    canManage,
    onDelete,
    deletingId,
    onOpenDetail,
}: {
    rows: SprintRow[];
    loading?: boolean;
    canManage: boolean;
    onDelete: (id: string) => void;
    deletingId?: string;
    onOpenDetail: (row: SprintRow) => void;
}) {
    const columns = useMemo<DataTableColumnDef<SprintRow>[]>(() => {
        const baseColumns: DataTableColumnDef<SprintRow>[] = [
            createDataTableColumn<SprintRow>({
                id: 'displayName',
                header: '迭代名称',
                accessorKey: 'displayName',
                width: '22%',
                cell: ({ row }) => (
                    <ListTitleCell title={row.original.displayName} onOpen={() => onOpenDetail(row.original)}
                        icon={<SidebarMenuItemIcon itemKey="/project-space/sprints" fallback={null} />} />
                ),
            }),
            createDataTableColumn<SprintRow>({
                id: 'period',
                header: '时间周期',
                accessorKey: 'period',
                width: '24%',
                meta: { cellClassName: 'tabular-nums' },
            }),
            createDataTableColumn<SprintRow>({
                id: 'sourceLabel',
                header: '来源',
                accessorKey: 'sourceLabel',
                width: '18%',
            }),
            createDataTableColumn<SprintRow>({
                id: 'creator',
                header: '创建人',
                accessorKey: 'creator',
                width: canManage ? '26%' : '36%',
                cell: ({ row }) => <ListPersonCell name={row.original.creator} avatarUrl={row.original.creatorAvatarUrl} />,
            }),
        ];

        if (canManage) {
            baseColumns.push(
                createDataTableColumn<SprintRow>({
                    id: 'actions',
                    header: '操作',
                    width: '10%',
                    nowrap: true,
                    cell: ({ row }) => (
                        <div className="flex items-center gap-2">
                            <SprintDeleteConfirm
                                title="删除迭代"
                                description="删除后该迭代及对应日历阶段会一并移除，确认删除？"
                                onConfirm={() => onDelete(row.original.id)}
                            >
                                <GateButton
                                    type="secondary"
                                    size="xs"
                                    h={28}
                                    w={28}
                                    p={0}
                                    radius={99}
                                    loading={deletingId === row.original.id}
                                    aria-label={`删除 ${row.original.displayName}`}
                                >
                                    <DeleteActionIcon />
                                </GateButton>
                            </SprintDeleteConfirm>
                            <GateButton
                                type="secondary"
                                size="xs"
                                h={28}
                                w={48}
                                p={0}
                                radius={99}
                                fz={12}
                                onClick={() => onOpenDetail(row.original)}
                            >
                                查看
                            </GateButton>
                        </div>
                    ),
                }),
            );
        }

        return baseColumns;
    }, [canManage, deletingId, onDelete, onOpenDetail]);

    if (!loading && rows.length === 0) {
        return <CalendarBlank text="暂无匹配的迭代" />;
    }

    return (
        <DataTable
            data={rows}
            columns={columns}
            loading={loading}
            loadingVariant="skeleton"
            skeletonRowCount={4}
            getRowId={(row) => row.id}
            stickyHeader={false}
            bordered={false}
            hoverable={false}
            surface
            className={tableStyles.table}
            tableClassName={MANAGEMENT_DATA_TABLE_CLASS_NAME}
        />
    );
}

function getPhaseDescription(phase: IterationPhaseDTO) {
    return phase.startDate === phase.endDate ? '单日' : `${phase.startDate} — ${phase.endDate}`;
}

function SprintDetailModal({
    open,
    row,
    canManage,
    onClose,
}: {
    open: boolean;
    row?: SprintRow;
    canManage: boolean;
    onClose: () => void;
}) {
    const [editMode, setEditMode] = useState(false);
    const [draftItem, setDraftItem] = useState<IterationCalendarItem | null>(null);
    const [originalItem, setOriginalItem] = useState<IterationCalendarItem | null>(null);
    usePublishPageSnapshot({ object: row?.iterationId ? { type: 'iteration', id: row.iterationId, title: row.displayName } : undefined }, open && Boolean(row?.iterationId));
    const [detailDatePickerOpen, setDetailDatePickerOpen] = useState(false);
    const patchCalendarMutation = usePatchIterationCalendarMutation();

    useEffect(() => {
        if (!open || !row) return;
        const item = sprintRowToCalendarItem(row);
        setDraftItem(cloneCalendarItems([item])[0]);
        setOriginalItem(cloneCalendarItems([item])[0]);
        setEditMode(false);
        setDetailDatePickerOpen(false);
    }, [open, row]);

    function handleClose() {
        setEditMode(false);
        setDraftItem(null);
        setOriginalItem(null);
        setDetailDatePickerOpen(false);
        onClose();
    }

    function resetDraft() {
        if (!row) return;
        const item = sprintRowToCalendarItem(row);
        setDraftItem(cloneCalendarItems([item])[0]);
        setOriginalItem(cloneCalendarItems([item])[0]);
        setEditMode(false);
        setDetailDatePickerOpen(false);
    }

    function updatePhaseRange(phaseKey: string, dates: [Dayjs | null, Dayjs | null] | null) {
        if (!dates?.[0] || !dates?.[1]) {
            showNotification({ type: 'warning', message: '阶段需要填写完整的起止时间' });
            return;
        }
        const nextStart = dates[0].format('YYYY-MM-DD');
        const nextEnd = dates[1].format('YYYY-MM-DD');
        setDraftItem((item) => {
            if (!item) return item;
            let executionStart = item.iteration.startDate;
            let executionEnd = item.iteration.endDate;
            const phases = item.phases.map((phase) => {
                if (phase.key !== phaseKey) return phase;
                const original = originalItem?.phases.find((candidate) => candidate.key === phase.key);
                const isManual = !original || original.startDate !== nextStart || original.endDate !== nextEnd || Boolean(original.isManual);
                if (phase.category === 'execution' || phase.key === 'execution') {
                    executionStart = nextStart;
                    executionEnd = nextEnd;
                }
                return {
                    ...phase,
                    startDate: nextStart,
                    endDate: nextEnd,
                    isManual,
                };
            });
            return {
                ...item,
                iteration: {
                    ...item.iteration,
                    startDate: executionStart,
                    endDate: executionEnd,
                },
                phases,
            };
        });
    }

    function updatePhaseDate(phaseKey: string, boundary: 'start' | 'end', date: Date | null) {
        const phase = draftItem?.phases.find((candidate) => candidate.key === phaseKey);
        if (!date || !phase) return;
        const nextDate = dayjs(date);
        updatePhaseRange(
            phaseKey,
            boundary === 'start'
                ? [nextDate, dayjs(phase.endDate)]
                : [dayjs(phase.startDate), nextDate],
        );
    }

    async function saveDetail() {
        if (!draftItem?.iteration.id) {
            showNotification({ type: 'warning', message: '当前迭代缺少 ID，无法保存' });
            return;
        }
        await patchCalendarMutation.mutateAsync({
            iterationId: draftItem.iteration.id,
            input: {
                phases: draftItem.phases.map((phase) => ({
                    key: phase.key,
                    startDate: phase.startDate,
                    endDate: phase.endDate,
                    isManual: phase.isManual,
                })),
            },
        });
        showNotification({ type: 'success', message: '迭代时间节点已保存' });
        setOriginalItem(cloneCalendarItems([draftItem])[0]);
        setEditMode(false);
        setDetailDatePickerOpen(false);
    }

    const visibleRow = useMemo<SprintRow | undefined>(() => {
        if (!row || !draftItem) return row;
        return {
            ...row,
            startDate: draftItem.iteration.startDate,
            endDate: draftItem.iteration.endDate,
            period: `${draftItem.iteration.startDate} — ${draftItem.iteration.endDate}`,
            phases: draftItem.phases,
        };
    }, [draftItem, row]);

    return (
        <GateModal
            opened={open}
            onClose={handleClose}
            title={<span className="text-[20px] font-semibold text-[var(--app-text)]">{row?.displayName ?? '迭代'} · 时间节点</span>}
            type="lg"
            data-node-id="2338:302806"
            closeOnClickOutside={!patchCalendarMutation.isPending && !detailDatePickerOpen}
            closeOnEscape={!patchCalendarMutation.isPending && !detailDatePickerOpen}
            classNames={{ content: '!w-[840px] !max-w-[calc(100vw-32px)]' }}
            styles={{
                title: { lineHeight: 1.3 },
                content: { width: 840, maxWidth: 'calc(100vw - 32px)', maxHeight: 'calc(100vh - 32px)', flex: '0 1 840px', display: 'flex', flexDirection: 'column' },
                body: { minHeight: 0, overflowY: 'auto' },
            }}
        >
            {visibleRow ? (
                <div className="flex flex-col gap-6">
                    <div className="flex items-center justify-between gap-4 rounded-lg bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-4 py-3">
                        <div className="flex min-w-0 flex-col gap-[4px]">
                            <div className="text-[14px] font-medium text-[var(--app-text)]">
                                开发周期 {visibleRow.period}
                            </div>
                            <div className="flex min-w-0 items-center gap-2 text-[12px] text-[var(--app-text-secondary)]">
                                <Avatar
                                    size={16}
                                    src={visibleRow.creatorAvatarUrl}
                                    name={visibleRow.creator}
                                />
                                <span className="truncate text-[var(--color-text-text-secondary,var(--app-text-secondary,#84888c))]" title={visibleRow.creator}>{propertyPersonName(visibleRow.creator)}</span>
                            </div>
                        </div>
                        <div className="flex shrink-0 items-center gap-2">
                            <SprintTypeTag type={visibleRow.type} />
                            <UiTag variant="status" tone={visibleRow.source === 'auto' ? 'success' : 'warning'}>
                                {visibleRow.sourceLabel}
                            </UiTag>
                        </div>
                    </div>

                    <SprintCalendarTimeline rows={[visibleRow]} type={visibleRow.type} hideVerticalScrollbar />

                    <div className="overflow-x-auto">
                        <div className="min-w-[704px]">
                            <div className="grid h-[28px] min-h-[28px] grid-cols-[minmax(156px,1.2fr)_140px_140px_minmax(160px,1.1fr)] items-center gap-4 rounded-[4px] bg-[var(--color-bg-secondary,#FAFAFA)] px-2 py-0 text-[12px] font-normal text-[var(--color-text-text-secondary,var(--app-text-secondary,#84888c))]">
                                <div>阶段</div>
                                <div>开始日</div>
                                <div>结束日</div>
                                <div>说明</div>
                            </div>
                            {visibleRow.phases.map((phase) => (
                                <div
                                    key={phase.key}
                                    className="grid min-h-11 grid-cols-[minmax(156px,1.2fr)_140px_140px_minmax(160px,1.1fr)] items-center gap-4 px-2 py-1.5 text-[13px] font-normal text-[var(--color-text-text-primary,var(--app-text,#070808))]"
                                >
                                    <div className="font-normal">{phase.name}</div>
                                    {editMode ? (
                                        <>
                                            <DatePickerDesktop
                                                locale="zh"
                                                inputFormat="YYYY/MM/DD"
                                                value={dayjs(phase.startDate).toDate()}
                                                maxDate={dayjs(phase.endDate).toDate()}
                                                type="primary"
                                                size="sm"
                                                w="100%"
                                                withClear={false}
                                                withinPortal
                                                modal
                                                zIndex={240}
                                                onDropdownOpen={() => setDetailDatePickerOpen(true)}
                                                onDropdownClose={() => setDetailDatePickerOpen(false)}
                                                onChange={(date) => updatePhaseDate(phase.key, 'start', date)}
                                            />
                                            <DatePickerDesktop
                                                locale="zh"
                                                inputFormat="YYYY/MM/DD"
                                                value={dayjs(phase.endDate).toDate()}
                                                minDate={dayjs(phase.startDate).toDate()}
                                                type="primary"
                                                size="sm"
                                                w="100%"
                                                withClear={false}
                                                withinPortal
                                                modal
                                                zIndex={240}
                                                onDropdownOpen={() => setDetailDatePickerOpen(true)}
                                                onDropdownClose={() => setDetailDatePickerOpen(false)}
                                                onChange={(date) => updatePhaseDate(phase.key, 'end', date)}
                                            />
                                            <div className="truncate">{getPhaseDescription(phase)}</div>
                                        </>
                                    ) : (
                                        <>
                                            <div>{phase.startDate}</div>
                                            <div>{phase.endDate}</div>
                                            <div className="truncate">{getPhaseDescription(phase)}</div>
                                        </>
                                    )}
                                </div>
                            ))}
                        </div>
                    </div>
                </div>
            ) : (
                <CalendarBlank text="未找到迭代详情" />
            )}
            {canManage ? (
                <GateModal.Footer>
                    <div className="flex justify-end gap-3">
                        {editMode ? (
                            <>
                                <GateButton type="secondary" size="md" onClick={resetDraft}>
                                    取消编辑
                                </GateButton>
                                <GateButton type="primary" size="md" loading={patchCalendarMutation.isPending} onClick={saveDetail}>
                                    保存时间节点
                                </GateButton>
                            </>
                        ) : (
                            <GateButton type="primary" size="md" onClick={() => setEditMode(true)}>
                                编辑时间节点
                            </GateButton>
                        )}
                    </div>
                </GateModal.Footer>
            ) : null}
        </GateModal>
    );
}

function CalendarLegend({ type }: { type: SprintType }) {
    if (type === 'week') {
        return (
            <div className="flex flex-wrap items-center gap-4 text-[12px] leading-[130%] text-[var(--codrive-v5-iteration-text)]">
                <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-review)] align-[-1px]" />需求评审</span>
                <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-execution)] align-[-1px]" />开发-测试-发布</span>
                <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-app-release)] align-[-1px]" />APP发布日</span>
            </div>
        );
    }

    return (
        <div className="flex flex-wrap items-center gap-4 text-[12px] leading-[130%] text-[var(--codrive-v5-iteration-text)]">
            <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-requirement-sort)] align-[-1px]" />需求梳理</span>
            <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-design)] align-[-1px]" />需求设计</span>
            <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-review)] align-[-1px]" />需求评审</span>
            <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-planning)] align-[-1px]" />迭代计划</span>
            <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-execution)] align-[-1px]" />开发-测试-发布</span>
            <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-retrospective)] align-[-1px]" />回顾</span>
            <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-app-release)] align-[-1px]" />APP发布日</span>
            <span><span className="mr-2 inline-block h-3 w-3 rounded-sm bg-[var(--codrive-v5-iteration-other-release)] align-[-1px]" />其他版本发布日</span>
        </div>
    );
}

function AutoGenerateCalendarLegend({ type }: { type: SprintType }) {
    if (type !== 'week') return <CalendarLegend type={type} />;

    return (
        <div className="flex flex-wrap items-center gap-4 text-[12px] leading-[130%] text-[var(--codrive-v5-iteration-text)]">
            <span><span className="mr-2 inline-block size-2.5 rounded-sm bg-[var(--codrive-v5-iteration-review)] align-[-1px]" />需求评审（周五）</span>
            <span><span className="mr-2 inline-block size-2.5 rounded-sm bg-[var(--codrive-v5-iteration-execution)] align-[-1px]" />开发-测试-发布（周一-下周一）</span>
            <span><span className="mr-2 inline-block size-2.5 rounded-sm bg-[var(--codrive-v5-iteration-app-release)] align-[-1px]" />APP发布日（周一）</span>
        </div>
    );
}

function AutoGeneratePreviewTimeline({
    rows,
    type,
    days,
}: {
    rows: AutoGeneratePreviewRow[];
    type: SprintType;
    days: Dayjs[];
}) {
    const labelColumnWidth = 104;
    const dayColumnWidth = 96;
    const columns = useMemo<DataTableColumnDef<AutoGeneratePreviewRow>[]>(() => {
        const labelColumn = createDataTableColumn<AutoGeneratePreviewRow>({
            id: 'iteration',
            header: '迭代/类型',
            width: labelColumnWidth,
            sticky: 'left',
            meta: {
                headerClassName: '!h-[28px] !min-h-[28px] !bg-[var(--color-bg-primary,var(--app-surface))] !px-3',
                cellClassName: '!h-9 !min-h-9 !bg-[var(--color-bg-primary,var(--app-surface))] !px-3',
            },
            cell: ({ row }) => (
                <span className="block truncate text-[12px] font-medium" title={row.original.displayName}>
                    {row.original.displayName}
                </span>
            ),
        });

        const dayColumns = days.map((day, dayIndex) => {
            const releaseHeaderClass = getReleaseHeaderClass(type, day);
            return createDataTableColumn<AutoGeneratePreviewRow>({
                id: `preview-calendar-${day.format('YYYY-MM-DD')}`,
                header: `周${weekdayText[day.day()]} ${day.format('M/D')}`,
                width: dayColumnWidth,
                align: 'center',
                headerAlign: 'center',
                meta: {
                    headerClassName: `!h-[28px] !min-h-[28px] !px-2 ${releaseHeaderClass || '!bg-[var(--color-bg-primary,var(--app-surface))]'}`,
                    cellClassName: ({ row }) => {
                        const phase = row.original.phases.find((candidate) => {
                            const range = getPhaseGridRange(candidate, days);
                            return range?.start === dayIndex + 1;
                        });
                        return `!h-9 !min-h-9 !px-2 text-center text-[11px] font-semibold ${phase ? getPhaseStyle(phase) : '!bg-[var(--color-bg-primary,var(--app-surface))]'}`;
                    },
                    colSpan: ({ row }) => {
                        const phase = row.original.phases.find((candidate) => {
                            const range = getPhaseGridRange(candidate, days);
                            return range?.start === dayIndex + 1;
                        });
                        return phase ? getPhaseGridRange(phase, days)?.span ?? 1 : 1;
                    },
                },
                cell: ({ row }) => {
                    const phase = row.original.phases.find((candidate) => {
                        const range = getPhaseGridRange(candidate, days);
                        return range?.start === dayIndex + 1;
                    });
                    return phase ? <span className="block truncate">{phase.name}</span> : null;
                },
            });
        });

        return [labelColumn, ...dayColumns];
    }, [days, type]);

    return (
        <DataTable
            data={rows}
            columns={columns}
            getRowId={(row) => row.id}
            stickyHeader={false}
            bordered
            withColumnBorders
            hoverable={false}
            surface
            minTableWidth={labelColumnWidth + days.length * dayColumnWidth}
            className="[--color-border-subtle:var(--color-line-border-subtle)]"
            tableClassName="text-[12px] text-[var(--app-text)]"
            bodyClassName="!overflow-x-auto !overflow-y-hidden"
            footer={(
                <div className="bg-[var(--codrive-v5-iteration-legend-bg)] px-3 py-2 text-[12px] leading-[130%] text-[var(--codrive-v5-iteration-text)]">
                    <AutoGenerateCalendarLegend type={type} />
                </div>
            )}
        />
    );
}

function SprintCalendarTimeline({
    rows,
    type,
    loading,
    calendarRange,
    hideVerticalScrollbar,
}: {
    rows: SprintRow[];
    type: SprintType;
    loading?: boolean;
    calendarRange?: [Dayjs | null, Dayjs | null] | null;
    hideVerticalScrollbar?: boolean;
}) {
    const calendarDays = useMemo(() => {
        const rowCalendarDays = buildCalendarDaysFromRows(rows);
        if (rowCalendarDays.length > 0) return rowCalendarDays;
        if (calendarRange?.[0] && calendarRange?.[1]) {
            return buildWorkdaysBetween(
                calendarRange[0].format('YYYY-MM-DD'),
                calendarRange[1].format('YYYY-MM-DD'),
            );
        }
        return [];
    }, [calendarRange, rows]);
    const columns = useMemo<DataTableColumnDef<SprintRow>[]>(() => {
        const labelColumn = createDataTableColumn<SprintRow>({
            id: 'iteration',
            header: '迭代/类型',
            width: calendarLabelColumnWidth,
            sticky: 'left',
            meta: {
                headerClassName: '!h-[28px] !min-h-[28px] !bg-[var(--project-space-content-bg,var(--color-bg-primary))] !px-4',
                cellClassName: '!h-[54px] !min-h-[54px] !bg-[var(--project-space-content-bg,var(--color-bg-primary))] !px-4',
            },
            cell: ({ row }) => (
                <div className="flex min-w-0 flex-col justify-center">
                    <span className="truncate text-[13px] font-semibold">{row.original.displayName}</span>
                    <span className="mt-0.5 inline-flex w-fit items-center rounded-[2px] bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1 py-0.5 text-[11px] leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                        {row.original.sourceLabel}
                    </span>
                </div>
            ),
        });

        const dayColumns = calendarDays.map((day, dayIndex) => {
            const releaseHeaderClass = getReleaseHeaderClass(type, day);
            return createDataTableColumn<SprintRow>({
                id: `calendar-${day.format('YYYY-MM-DD')}`,
                header: `周${weekdayText[day.day()]} ${day.format('M/D')}`,
                width: calendarDayColumnWidth,
                align: 'center',
                headerAlign: 'center',
                meta: {
                    headerClassName: `!h-[28px] !min-h-[28px] !px-4 ${releaseHeaderClass || '!bg-[var(--project-space-content-bg,var(--color-bg-primary))]'}`,
                cellClassName: ({ row }) => {
                    const phase = row.original.phases.find((candidate) => {
                        const range = getPhaseGridRange(candidate, calendarDays);
                        return range?.start === dayIndex + 1;
                    });
                    return `!h-[54px] !min-h-[54px] !px-4 text-center text-[11px] font-semibold ${phase ? getPhaseStyle(phase) : '!bg-[var(--project-space-content-bg,var(--color-bg-primary))]'}`;
                },
                colSpan: ({ row }) => {
                    const phase = row.original.phases.find((candidate) => {
                        const range = getPhaseGridRange(candidate, calendarDays);
                        return range?.start === dayIndex + 1;
                    });
                    return phase ? getPhaseGridRange(phase, calendarDays)?.span ?? 1 : 1;
                },
                },
                cell: ({ row }) => {
                const phase = row.original.phases.find((candidate) => {
                    const range = getPhaseGridRange(candidate, calendarDays);
                    return range?.start === dayIndex + 1;
                });
                return phase ? (
                    <span
                        className="block truncate"
                        title={`${row.original.displayName} / ${phase.name}: ${phase.startDate} ~ ${phase.endDate}`}
                    >
                        {phase.name}
                    </span>
                ) : null;
                },
            });
        });

        return [labelColumn, ...dayColumns];
    }, [calendarDays, type]);

    if (!loading && (rows.length === 0 || calendarDays.length === 0)) {
        return <CalendarBlank />;
    }

    return (
        <DataTable
            data={rows}
            columns={columns}
            loading={loading}
            loadingVariant="skeleton"
            skeletonRowCount={4}
            getRowId={(row) => `${row.id}-calendar`}
            stickyHeader={false}
            bordered
            withColumnBorders
            hoverable={false}
            surface
            minTableWidth={calendarLabelColumnWidth + calendarDays.length * calendarDayColumnWidth}
            className="[--color-border-subtle:var(--color-line-border-subtle)]"
            tableClassName="text-[12px] text-[var(--app-text)]"
            bodyClassName={hideVerticalScrollbar ? '!overflow-x-auto !overflow-y-hidden' : undefined}
            footer={(
                <div className="flex flex-wrap items-center gap-4 bg-[var(--project-space-content-bg,var(--codrive-v5-iteration-legend-bg))] px-3 py-2 text-[12px] leading-[130%] text-[var(--codrive-v5-iteration-text)]">
                    <CalendarLegend type={type} />
                </div>
            )}
        />
    );
}

function IterationCalendarEditTable({
    items,
    originalItems,
    onPhaseRangeChange,
    onDatePickerOpenChange,
}: {
    items: IterationCalendarItem[];
    originalItems: IterationCalendarItem[];
    onPhaseRangeChange: (iterationIndex: number, phaseKey: string, dates: [Dayjs | null, Dayjs | null] | null) => void;
    onDatePickerOpenChange?: (opened: boolean) => void;
}) {
    const phaseColumns = useMemo(() => getPhaseColumns(items), [items]);

    function getOriginalPhase(iterationIndex: number, phaseKey: string) {
        return originalItems[iterationIndex]?.phases.find((phase) => phase.key === phaseKey);
    }

    function isManualPhase(iterationIndex: number, phase: IterationPhaseDTO) {
        const original = getOriginalPhase(iterationIndex, phase.key);
        if (!original) return Boolean(phase.isManual);
        return original.startDate !== phase.startDate || original.endDate !== phase.endDate || Boolean(original.isManual);
    }

    return (
        <div className="overflow-x-auto">
            <table className="w-full min-w-max border-separate border-spacing-0 text-left text-[13px]">
                <thead>
                    <tr>
                        <th className="sticky left-0 z-20 w-[220px] min-w-[220px] whitespace-nowrap !h-[28px] !min-h-[28px] !rounded-l-[4px] !bg-[var(--color-bg-secondary,#FAFAFA)] !px-2 !py-0 !text-[12px] !font-normal !text-[var(--color-text-text-secondary,var(--app-text-secondary,#84888c))]">
                            迭代名称
                        </th>
                        {phaseColumns.map((phase) => (
                            <th key={phase.key} className="min-w-[260px] !h-[28px] !min-h-[28px] !bg-[var(--color-bg-secondary,#FAFAFA)] !px-2 !py-0 !text-[12px] !font-normal !text-[var(--color-text-text-secondary,var(--app-text-secondary,#84888c))] last:!rounded-r-[4px]">
                                {phase.name}
                            </th>
                        ))}
                    </tr>
                </thead>
                <tbody>
                    {items.map((item, itemIndex) => (
                        <tr key={`${item.iteration.id || item.iteration.name}-edit`} className="bg-[var(--app-surface)]">
                            <td className="sticky left-0 z-10 w-[220px] min-w-[220px] whitespace-nowrap bg-[var(--app-surface)] px-3 py-2">
                                <GateInput
                                    type="primary"
                                    size="sm"
                                    h={32}
                                    fw={600}
                                    className="!rounded-md"
                                    value={formatIterationName(item.iteration)}
                                    readOnly
                                />
                            </td>
                            {phaseColumns.map((column) => {
                                const phase = item.phases.find((candidate) => candidate.key === column.key);
                                return (
                                    <td key={`${item.iteration.id || item.iteration.name}-${column.key}`} className="px-3 py-2">
                                        {phase ? (
                                            <div className="flex items-center gap-2">
                                                <DateRangePickerDesktop
                                                    defaultValue={[
                                                        dayjs(phase.startDate).toDate(),
                                                        dayjs(phase.endDate).toDate(),
                                                    ]}
                                                    locale="zh"
                                                    inputFormat="YYYY/MM/DD"
                                                    size="sm"
                                                    type="primary"
                                                    w="240px"
                                                    withClear={false}
                                                    allowSingleDateInRange
                                                    withinPortal
                                                    modal
                                                    zIndex={240}
                                                    onDropdownOpen={() => onDatePickerOpenChange?.(true)}
                                                    onDropdownClose={() => onDatePickerOpenChange?.(false)}
                                                    onChange={(dates) => {
                                                        if (!dates[0] || !dates[1]) return;
                                                        onPhaseRangeChange(itemIndex, phase.key, [
                                                            dayjs(dates[0]),
                                                            dayjs(dates[1]),
                                                        ]);
                                                    }}
                                                />
                                                {isManualPhase(itemIndex, phase) && (
                                                    <GateTag
                                                        h={22}
                                                        radius={6}
                                                        px={8}
                                                        fz={12}
                                                        bg="var(--tag-status-warning-bg)"
                                                        c="var(--tag-status-warning-fg)"
                                                    >
                                                        手动
                                                    </GateTag>
                                                )}
                                            </div>
                                        ) : (
                                            <span className="text-[var(--app-text-muted)]">-</span>
                                        )}
                                    </td>
                                );
                            })}
                        </tr>
                    ))}
                </tbody>
            </table>
        </div>
    );
}

function SprintSection({
    type,
    title,
    description,
    canManage,
    onAutoGenerate,
    rows,
    loading,
    onDelete,
    deletingId,
    calendarRange,
    onCalendarRangeChange, keyword, setKeyword, source, setSource,
}: {
    type: SprintType;
    title: string;
    description: string;
    canManage: boolean;
    onAutoGenerate: () => void;
    rows: SprintRow[];
    loading?: boolean;
    onDelete: (id: string) => void;
    deletingId?: string;
    calendarRange: [Dayjs | null, Dayjs | null] | null;
    keyword: string; setKeyword: (value: string) => void;
    source: string; setSource: (value: string) => void;
    onCalendarRangeChange: (value: [Dayjs | null, Dayjs | null] | null) => void;
}) {
    const [calendarEditMode, setCalendarEditMode] = useState(false);
    const [calendarDraftRange, setCalendarDraftRange] = useState(calendarRange);
    const [calendarEditItems, setCalendarEditItems] = useState<IterationCalendarItem[]>([]);
    const [originalCalendarEditItems, setOriginalCalendarEditItems] = useState<IterationCalendarItem[]>([]);
    const [detailRowId, setDetailRowId] = useState<string>();
    const patchCalendarMutation = usePatchIterationCalendarMutation();
    const filteredRows = useMemo(() => {
        const normalizedKeyword = keyword.trim().toLowerCase();
        return rows.filter((row) => {
            const matchKeyword = !normalizedKeyword
                || row.name.toLowerCase().includes(normalizedKeyword)
                || row.displayName.toLowerCase().includes(normalizedKeyword);
            const matchSource = source === 'all' || row.source === source;
            return matchKeyword && matchSource;
        });
    }, [keyword, rows, source]);
    const rowCalendarItems = useMemo<IterationCalendarItem[]>(() => rows.map((row) => ({
        iteration: {
            id: row.id,
            year: dayjs(row.startDate).year(),
            sequence: Number(row.name.match(/\d+/)?.[0] ?? 0),
            name: row.name,
            iterationType: row.type,
            startDate: row.startDate,
            endDate: row.endDate,
            source: row.source,
        },
        phases: row.phases.map((phase) => ({ ...phase })),
    })), [rows]);
    const detailRow = useMemo(() => (
        detailRowId ? rows.find((row) => row.id === detailRowId) : undefined
    ), [detailRowId, rows]);

    useEffect(() => {
        if (!calendarEditMode) return;
        const nextItems = cloneCalendarItems(rowCalendarItems);
        setCalendarEditItems(nextItems);
        setOriginalCalendarEditItems(cloneCalendarItems(nextItems));
    }, [calendarEditMode, rowCalendarItems]);

    useEffect(() => {
        setCalendarDraftRange(calendarRange);
    }, [calendarRange]);

    function openCalendarEdit() {
        if (rowCalendarItems.length === 0) {
            showNotification({ type: 'warning', message: '当前时间段暂无可编辑的迭代日历' });
            return;
        }
        const nextItems = cloneCalendarItems(rowCalendarItems);
        setCalendarEditItems(nextItems);
        setOriginalCalendarEditItems(cloneCalendarItems(nextItems));
        setCalendarEditMode(true);
    }

    function closeCalendarEdit() {
        setCalendarEditMode(false);
        setCalendarEditItems([]);
        setOriginalCalendarEditItems([]);
    }

    function getOriginalCalendarPhase(iterationIndex: number, phaseKey: string) {
        return originalCalendarEditItems[iterationIndex]?.phases.find((phase) => phase.key === phaseKey);
    }

    function updateCalendarEditPhaseRange(iterationIndex: number, phaseKey: string, dates: [Dayjs | null, Dayjs | null] | null) {
        if (!dates?.[0] || !dates?.[1]) {
            showNotification({ type: 'warning', message: '阶段需要填写完整的起止时间' });
            return;
        }
        const nextStart = dates[0].format('YYYY-MM-DD');
        const nextEnd = dates[1].format('YYYY-MM-DD');
        setCalendarEditItems((items) => items.map((item, itemIndex) => {
            if (itemIndex !== iterationIndex) return item;
            let executionStart = item.iteration.startDate;
            let executionEnd = item.iteration.endDate;
            const phases = item.phases.map((phase) => {
                if (phase.key !== phaseKey) return phase;
                const original = getOriginalCalendarPhase(iterationIndex, phase.key);
                const isManual = !original || original.startDate !== nextStart || original.endDate !== nextEnd || Boolean(original.isManual);
                if (phase.category === 'execution' || phase.key === 'execution') {
                    executionStart = nextStart;
                    executionEnd = nextEnd;
                }
                return {
                    ...phase,
                    startDate: nextStart,
                    endDate: nextEnd,
                    isManual,
                };
            });
            return {
                ...item,
                iteration: {
                    ...item.iteration,
                    startDate: executionStart,
                    endDate: executionEnd,
                },
                phases,
            };
        }));
    }

    async function saveCalendarEdit() {
        if (calendarEditItems.length === 0) {
            showNotification({ type: 'warning', message: '暂无可保存的迭代日历' });
            return;
        }
        await Promise.all(calendarEditItems.map((item) => {
            if (!item.iteration.id) {
                throw new Error(`${item.iteration.name} 缺少迭代 ID`);
            }
            return patchCalendarMutation.mutateAsync({
                iterationId: item.iteration.id,
                input: {
                    phases: item.phases.map((phase) => ({
                        key: phase.key,
                        startDate: phase.startDate,
                        endDate: phase.endDate,
                        isManual: phase.isManual,
                    })),
                },
            });
        }));
        showNotification({ type: 'success', message: '迭代日历已更新' });
        closeCalendarEdit();
    }

    return (
        <section className="flex flex-col gap-8 bg-transparent p-0">
            <div className="flex flex-wrap items-start justify-between gap-4">
                <div>
                    <h2 className="m-0 text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{title}</h2>
                    <p className="mb-0 mt-0.5 text-[12px] leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{description}</p>
                </div>
                {canManage && (
                    <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">
                        <GateButton
                            type="secondary"
                            size="xs"
                            h={32}
                            className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME}
                            leftSection={<CalendarActionIcon />}
                            onClick={onAutoGenerate}
                        >
                            自动生成迭代日历
                        </GateButton>
                    </div>
                )}
            </div>

            <div className="flex flex-col gap-4">
                <div className="flex min-h-8 flex-wrap items-center justify-between gap-3">
                    <SectionHeaderTitle title="已经生成的迭代日历" />
                    <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">
                        {canManage && (
                            calendarEditMode ? (
                                <>
                                    <GateButton type="secondary" size="xs" onClick={closeCalendarEdit}>
                                        取消编辑
                                    </GateButton>
                                    <GateButton type="primary" size="xs" loading={patchCalendarMutation.isPending} onClick={saveCalendarEdit}>
                                        保存日历
                                    </GateButton>
                                </>
                            ) : (
                                <GateButton
                                    type="secondary"
                                    size="xs"
                                    h={28}
                                    w={28}
                                    p={0}
                                    radius={99}
                                    aria-label="编辑迭代日历"
                                    onClick={openCalendarEdit}
                                >
                                    <CalendarEditIcon />
                                </GateButton>
                            )
                        )}
                        <div className="w-[240px] max-w-full shrink-0 [&>*]:!w-full">
                            <DateRangePickerDesktop
                                value={[
                                    calendarDraftRange?.[0]?.toDate() ?? null,
                                    calendarDraftRange?.[1]?.toDate() ?? null,
                                ]}
                                locale="zh"
                                inputFormat="YYYY-MM-DD"
                                startTimePlaceholder="开始日期"
                                endTimePlaceholder="结束日期"
                                size="xs"
                                h="32px"
                                r="99px"
                                type="primary"
                                w="100%"
                                withClear={false}
                                allowSingleDateInRange
                                withinPortal
                                disabled={calendarEditMode}
                                onDropdownClose={() => {
                                    setCalendarDraftRange((draftRange) => (
                                        draftRange?.[0] && draftRange?.[1] ? draftRange : calendarRange
                                    ));
                                }}
                                onChange={(dates) => {
                                    const nextRange: [Dayjs | null, Dayjs | null] = [
                                        dates[0] ? dayjs(dates[0]) : null,
                                        dates[1] ? dayjs(dates[1]) : null,
                                    ];
                                    setCalendarDraftRange(nextRange);
                                    const [nextStart, nextEnd] = nextRange;
                                    if (!nextStart || !nextEnd) return;

                                    const selectedDays = getCalendarRangeDays([nextStart, nextEnd]);
                                    if (selectedDays > CALENDAR_FILTER_MAX_DAYS) {
                                        showNotification({ type: 'warning', message: '日期范围最多选择 90 天' });
                                        setCalendarDraftRange(calendarRange);
                                        return;
                                    }

                                    onCalendarRangeChange(nextRange);
                                }}
                            />
                        </div>
                    </div>
                </div>
                {calendarEditMode ? (
                    <div className="overflow-hidden rounded-lg">
                        <IterationCalendarEditTable
                            items={calendarEditItems}
                            originalItems={originalCalendarEditItems}
                            onPhaseRangeChange={updateCalendarEditPhaseRange}
                        />
                    </div>
                ) : (
                    <SprintCalendarTimeline
                        rows={rows}
                        type={type}
                        loading={Boolean(loading)}
                        calendarRange={calendarRange}
                    />
                )}
            </div>

            <div className="flex flex-col gap-4">
                <div className="flex min-h-8 flex-wrap items-center justify-between gap-3">
                    <SectionHeaderTitle title="迭代列表" />
                </div>
                <div className="flex min-h-8 flex-wrap items-center gap-3">
                    <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">
                        <SearchInput
                            size="xs"
                            iconVariant="management-list"
                            h={32}
                            styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                            placeholder="搜索名称"
                            aria-label={`${title}搜索名称`}
                            className={`${MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME} !w-[168px] max-w-full`}
                            value={keyword}
                            onClear={() => setKeyword('')}
                            onChange={(event) => setKeyword(event.target.value)}
                        />
                        <GateSelect
                            size="xs"
                            h={32}
                            classNames={managementFilterSelectClassNames(source !== 'all')}
                            leftSection={<Filter size={14} stroke={1.5} aria-hidden />}
                            value={source}
                            data={sourceOptions}
                            allowDeselect={false}
                            onChange={(value: string | null) => setSource(value ?? 'all')}
                            className="w-[124px]"
                        />
                    </div>
                </div>
                <AppliedFilterItems items={source === 'all' ? [] : [{ key: 'source', label: '来源', value: sourceOptions.find(item => item.value === source)?.label ?? source, onRemove: () => setSource('all') }]} />
                <SprintTable
                    rows={filteredRows}
                    loading={Boolean(loading)}
                    canManage={canManage}
                    onDelete={onDelete}
                    deletingId={deletingId}
                    onOpenDetail={(row) => setDetailRowId(row.id)}
                />
            </div>
            <SprintDetailModal
                open={Boolean(detailRowId)}
                row={detailRow}
                canManage={canManage}
                onClose={() => setDetailRowId(undefined)}
            />
        </section>
    );
}

function AutoGenerateModal({
    open,
    type,
    onClose,
}: {
    open: boolean;
    type: SprintType;
    onClose: () => void;
}) {
    const [form] = Form.useForm();
    const startDatePickerRef = useRef<ComponentRef<typeof DatePickerDesktop>>(null);
    const [startDatePickerOpen, setStartDatePickerOpen] = useState(false);
    const [phaseDatePickerOpen, setPhaseDatePickerOpen] = useState(false);
    const [step, setStep] = useState<1 | 2>(1);
    const [previewStart, setPreviewStart] = useState<Dayjs>(() => dayjs('2026-07-21'));
    const [previewCount, setPreviewCount] = useState(12);
    const [previewItems, setPreviewItems] = useState<IterationCalendarItem[]>([]);
    const [originalPreviewItems, setOriginalPreviewItems] = useState<IterationCalendarItem[]>([]);
    const [editMode, setEditMode] = useState(false);
    const previewMutation = useIterationCalendarPreviewMutation();
    const batchCreateMutation = useBatchCreateIterationCalendarsMutation();
    const isWeek = type === 'week';
    const previewDays = useMemo(() => {
        if (previewItems.length === 0) {
            return buildWorkdaysBetween(previewStart.format('YYYY-MM-DD'), previewStart.add(isWeek ? 6 : 13, 'day').format('YYYY-MM-DD'));
        }
        const allDates = previewItems.flatMap((item) => [
            item.iteration.startDate,
            item.iteration.endDate,
            ...item.phases.flatMap((phase) => [phase.startDate, phase.endDate]),
        ]);
        const minDate = allDates.reduce((min, value) => (dayjs(value).isBefore(dayjs(min), 'day') ? value : min), allDates[0]);
        const maxDate = allDates.reduce((max, value) => (dayjs(value).isAfter(dayjs(max), 'day') ? value : max), allDates[0]);
        return buildWorkdaysBetween(minDate, maxDate);
    }, [isWeek, previewItems, previewStart]);
    const previewRows = useMemo<AutoGeneratePreviewRow[]>(() => previewItems.map((item, index) => ({
        id: item.iteration.id || `${item.iteration.name}-${index}`,
        name: item.iteration.name,
        displayName: formatIterationName(item.iteration),
        phases: item.phases ?? [],
    })), [previewItems]);

    useEffect(() => {
        if (!open) return;
        setStep(1);
        setPreviewItems([]);
        setOriginalPreviewItems([]);
        setEditMode(false);
        setPhaseDatePickerOpen(false);
        const defaultStart = dayjs('2026-07-21').startOf('day');
        const defaultCount = isWeek ? 12 : 6;
        setPreviewStart(defaultStart);
        setPreviewCount(defaultCount);
        form.setFieldsValue({
            startDate: defaultStart,
            count: defaultCount,
        });
    }, [form, isWeek, open]);

    useEffect(() => {
        if (!startDatePickerOpen) return undefined;

        function handleDatePickerEscape(event: KeyboardEvent) {
            if (event.key !== 'Escape') return;
            event.preventDefault();
            event.stopPropagation();
            startDatePickerRef.current?.closeDropdown();
        }

        document.addEventListener('keydown', handleDatePickerEscape, true);
        return () => document.removeEventListener('keydown', handleDatePickerEscape, true);
    }, [startDatePickerOpen]);

    function handleClose() {
        startDatePickerRef.current?.closeDropdown();
        setStartDatePickerOpen(false);
        setPhaseDatePickerOpen(false);
        setStep(1);
        setPreviewItems([]);
        setOriginalPreviewItems([]);
        setEditMode(false);
        form.resetFields();
        onClose();
    }

    function updatePreviewPhaseRange(iterationIndex: number, phaseKey: string, dates: [Dayjs | null, Dayjs | null] | null) {
        if (!dates?.[0] || !dates?.[1]) {
            showNotification({ type: 'warning', message: '阶段需要填写完整的起止时间' });
            return;
        }
        const nextStart = dates[0].format('YYYY-MM-DD');
        const nextEnd = dates[1].format('YYYY-MM-DD');
        setPreviewItems((items) => items.map((item, itemIndex) => {
            if (itemIndex !== iterationIndex) return item;
            let executionStart = item.iteration.startDate;
            let executionEnd = item.iteration.endDate;
            const phases = item.phases.map((phase) => {
                if (phase.key !== phaseKey) return phase;
                const original = originalPreviewItems[iterationIndex]?.phases.find((candidate) => candidate.key === phase.key);
                const isManual = !original || original.startDate !== nextStart || original.endDate !== nextEnd || Boolean(original.isManual);
                if (phase.category === 'execution' || phase.key === 'execution') {
                    executionStart = nextStart;
                    executionEnd = nextEnd;
                }
                return {
                    ...phase,
                    startDate: nextStart,
                    endDate: nextEnd,
                    isManual,
                };
            });
            return {
                ...item,
                iteration: {
                    ...item.iteration,
                    startDate: executionStart,
                    endDate: executionEnd,
                },
                phases,
            };
        }));
    }

    async function handleNext() {
        const values = await form.validateFields().catch(() => null);
        if (!values) return;
        const nextStart = (values.startDate ?? dayjs('2026-07-21')).startOf('day');
        const nextCount = Number(values.count);
        const resp = await previewMutation.mutateAsync({
            type,
            startDate: nextStart.format('YYYY-MM-DD'),
            count: nextCount,
        }).catch(() => null);
        if (!resp) return;
        setPreviewStart(nextStart);
        setPreviewCount(nextCount);
        const nextItems = cloneCalendarItems(resp.items ?? []);
        setPreviewItems(nextItems);
        setOriginalPreviewItems(cloneCalendarItems(nextItems));
        setEditMode(true);
        setStep(2);
    }

    async function handleSave() {
        if (previewItems.length === 0) {
            showNotification({ type: 'warning', message: '请先生成预览' });
            return;
        }
        await batchCreateMutation.mutateAsync({
            items: previewItems.map((item) => ({
                iteration: {
                    iterationType: item.iteration.iterationType,
                    startDate: item.iteration.startDate,
                    endDate: item.iteration.endDate,
                },
                phases: item.phases,
            })),
        });
        showNotification({ type: 'success', message: '迭代日历已生成' });
        handleClose();
    }

    return (
        <GateModal
            opened={open}
            onClose={handleClose}
            title="自动生成迭代日历"
            type="lg"
            data-node-id="2342:322018"
            closeOnClickOutside={!previewMutation.isPending && !batchCreateMutation.isPending && !startDatePickerOpen && !phaseDatePickerOpen}
            closeOnEscape={!previewMutation.isPending && !batchCreateMutation.isPending && !startDatePickerOpen && !phaseDatePickerOpen}
            classNames={{ content: '!w-[840px] !max-w-[calc(100vw-32px)]' }}
            styles={{
                title: { lineHeight: 1.3 },
                body: { paddingBottom: step === 1 ? 32 : undefined },
                content: {
                    width: 840,
                    maxWidth: 'calc(100vw - 32px)',
                    maxHeight: 'min(680px, calc(100vh - 32px))',
                    flex: '0 0 840px',
                },
            }}
        >
            <div className="flex flex-col gap-6">
                <AutoGenerateSteps step={step} />
                {step === 1 ? (
                    <>
                        <div
                            className="rounded-lg bg-[var(--color-cmpt-input,var(--app-surface-alt))] p-2 text-[12px] font-normal leading-[1.5] text-[var(--color-text-text-primary,var(--app-text))]"
                            data-node-id="2338:305475"
                        >
                            <ul className="m-0 list-disc pl-[18px]">
                                <li>
                                    {isWeek
                                        ? '单周迭代（Week）：仅展示周一至周五；周一至周四为开发测试，周五为需求评审。按自然周命名。'
                                        : '双周迭代（Sprint）：仅展示周一至周五；按两个工作周节奏生成，周一至周四为开发测试，周五为需求评审。'}
                                </li>
                                <li>
                                    {isWeek
                                        ? '单周迭代按自然周（ISO 周序号）自动命名，如 Week30，无需前缀 / 序号。'
                                        : '双周迭代按 Sprint 序号自动命名，生成后可在预览中编辑关键节点。'}
                                </li>
                            </ul>
                        </div>

                        <Form
                            form={form}
                            layout="vertical"
                            requiredMark={false}
                            className="[&_.ant-form-item]:!mb-0 [&_.ant-form-item-label]:!pb-1 [&_.ant-form-item-label>label]:!h-auto"
                        >
                            <div className="flex flex-col gap-6" data-node-id="2342:318660">
                                <div className="flex flex-col gap-2">
                                    <SprintCreateFieldLabel>迭代类型</SprintCreateFieldLabel>
                                    <div className="pointer-events-none w-fit" aria-readonly="true">
                                        <Selector.Group value={type} size="lg" allowDeselect={false} onChange={() => undefined}>
                                            <Selector.Item value={type} className="whitespace-nowrap">
                                                {getSprintCreateTypeLabel(type)}
                                            </Selector.Item>
                                        </Selector.Group>
                                    </div>
                                </div>

                                <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
                                    <Form.Item
                                        name="startDate"
                                        label={<SprintCreateFieldLabel>首个迭代开始日</SprintCreateFieldLabel>}
                                        rules={[{ required: true, message: '请选择开始日期' }]}
                                        getValueProps={(value?: Dayjs | Date | null) => ({
                                            value: value ? dayjs(value).toDate() : null,
                                        })}
                                        getValueFromEvent={(value: Date | null) => (value ? dayjs(value) : null)}
                                    >
                                        <DatePickerDesktop
                                            ref={startDatePickerRef}
                                            locale="zh"
                                            inputFormat="YYYY-MM-DD"
                                            placeholder="选择首个迭代开始日"
                                            size="md"
                                            type="primary"
                                            w="100%"
                                            withClear
                                            withinPortal
                                            modal
                                            zIndex={240}
                                            onDropdownOpen={() => setStartDatePickerOpen(true)}
                                            onDropdownClose={() => setStartDatePickerOpen(false)}
                                        />
                                    </Form.Item>
                                    <Form.Item
                                        name="count"
                                        label={(
                                            <span className="flex w-full items-center justify-between gap-3">
                                                <SprintCreateFieldLabel>生成个数</SprintCreateFieldLabel>
                                                <span className="text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                                    {isWeek ? '默认一个季度=12个单周' : '默认一个季度=6个双周'}
                                                </span>
                                            </span>
                                        )}
                                        className="[&_.ant-form-item-label>label]:!w-full"
                                        rules={[
                                            { required: true, message: '请输入生成个数' },
                                            {
                                                validator: (_, value) => {
                                                    const count = Number(value);
                                                    if (Number.isInteger(count) && count >= 1 && count <= (isWeek ? 52 : 26)) {
                                                        return Promise.resolve();
                                                    }
                                                    return Promise.reject(new Error(`生成个数必须是 1-${isWeek ? 52 : 26} 的整数`));
                                                },
                                            },
                                        ]}
                                    >
                                        <GateInput htmlType="number" size="md" min={1} max={isWeek ? 52 : 26} />
                                    </Form.Item>
                                </div>
                            </div>
                        </Form>
                    </>
                ) : (
                    <div className="flex flex-col gap-4">
                        <div className="rounded-lg bg-[var(--color-cmpt-input,var(--app-surface-alt))] p-2 text-[12px] leading-[1.5] text-[var(--color-text-text-primary,var(--app-text))]">
                            已按{isWeek ? '单周' : '双周'}迭代规则生成 {previewItems.length || previewCount} 个迭代。可点「编辑迭代日历」更正关键节点，确认后点「生成迭代列表」直接落库对应分区。
                        </div>

                        <AutoGeneratePreviewTimeline
                            rows={previewRows}
                            type={type}
                            days={previewDays}
                        />

                        <div>
                            <GateButton
                                type="secondary"
                                size="sm"
                                radius={99}
                                onClick={() => setEditMode((current) => !current)}
                            >
                                <span>{editMode ? '收起编辑' : '编辑迭代日历'}</span>
                                <ChevronDown
                                    size={14}
                                    strokeWidth={2}
                                    className={`shrink-0 transition-transform ${editMode ? 'rotate-180' : ''}`}
                                    aria-hidden
                                />
                            </GateButton>
                        </div>

                        {editMode ? (
                            <div className="overflow-hidden rounded-lg">
                                <IterationCalendarEditTable
                                    items={previewItems}
                                    originalItems={originalPreviewItems}
                                    onPhaseRangeChange={updatePreviewPhaseRange}
                                    onDatePickerOpenChange={setPhaseDatePickerOpen}
                                />
                            </div>
                        ) : null}
                    </div>
                )}
            </div>
            <GateModal.Footer>
                <div className="flex justify-end gap-3">
                    <GateButton
                        type="secondary"
                        size="md"
                        disabled={previewMutation.isPending || batchCreateMutation.isPending}
                        onClick={handleClose}
                    >
                        取消
                    </GateButton>
                    {step === 2 && (
                        <GateButton
                            type="secondary"
                            size="md"
                            disabled={batchCreateMutation.isPending}
                            onClick={() => {
                                setEditMode(false);
                                setStep(1);
                            }}
                        >
                            上一步
                        </GateButton>
                    )}
                    {step === 1 ? (
                        <GateButton type="primary" size="md" loading={previewMutation.isPending} onClick={() => void handleNext()}>
                            下一步: 预览
                        </GateButton>
                    ) : (
                        <GateButton type="primary" size="md" loading={batchCreateMutation.isPending} onClick={() => void handleSave()}>
                            生成迭代列表
                        </GateButton>
                    )}
                </div>
            </GateModal.Footer>
        </GateModal>
    );
}

function SprintCreateModal({
    open,
    type,
    onClose,
}: {
    open: boolean;
    type: SprintType;
    onClose: () => void;
}) {
    const [form] = Form.useForm();
    const datePickerRef = useRef<DateRangePickerRef>(null);
    const [datePickerOpen, setDatePickerOpen] = useState(false);
    const createMutation = useCreateIterationMutation();
    const isWeek = type === 'week';
    const title = isWeek ? '新建单周迭代' : '新建双周迭代';
    const typeLabel = getSprintCreateTypeLabel(type);
    const sequencePlaceholder = getSprintSequencePlaceholder(type);

    useEffect(() => {
        if (!datePickerOpen) return undefined;

        function handleDatePickerEscape(event: KeyboardEvent) {
            if (event.key !== 'Escape') return;
            event.preventDefault();
            event.stopPropagation();
            datePickerRef.current?.closeDropdown();
        }

        document.addEventListener('keydown', handleDatePickerEscape, true);
        return () => document.removeEventListener('keydown', handleDatePickerEscape, true);
    }, [datePickerOpen]);

    function handleClose() {
        datePickerRef.current?.closeDropdown();
        setDatePickerOpen(false);
        form.resetFields();
        onClose();
    }

    async function handleSave() {
        const values = await form.validateFields().catch(() => null);
        if (!values) return;
        const [start, end] = values.period ?? [];
        await createMutation.mutateAsync({
            iterationType: type,
            sequence: Number(values.sequence),
            startDate: dayjs(start).format('YYYY-MM-DD'),
            endDate: dayjs(end).format('YYYY-MM-DD'),
        });
        showNotification({ type: 'success', message: '迭代已创建' });
        handleClose();
    }

    return (
        <GateModal
            opened={open}
            onClose={handleClose}
            title={title}
            type="md"
            closeOnClickOutside={!createMutation.isPending && !datePickerOpen}
            closeOnEscape={!createMutation.isPending && !datePickerOpen}
            data-node-id={isWeek ? '2342:321406' : '2342:321516'}
            styles={{ title: { lineHeight: 1.3 } }}
        >
            <Form
                form={form}
                layout="vertical"
                preserve={false}
                requiredMark={false}
                colon={false}
                className="[&_.ant-form-item]:!mb-6 [&_.ant-form-item:last-child]:!mb-0 [&_.ant-form-item-explain-error]:!pt-1 [&_.ant-form-item-label]:!pb-1 [&_.ant-form-item-label]:!leading-[1.3] [&_.ant-form-item-label>label]:!h-auto"
            >
                <div className="mb-6 flex flex-col items-start gap-2" data-node-id={isWeek ? '2342:321417' : '2342:321521'}>
                    <SprintCreateFieldLabel>迭代类型</SprintCreateFieldLabel>
                    <div aria-label={`迭代类型：${typeLabel}`}><SprintTypeTag type={type} /></div>
                </div>

                <Form.Item
                    name="sequence"
                    label={<SprintCreateFieldLabel>迭代序号</SprintCreateFieldLabel>}
                    rules={[{ required: true, message: '请输入迭代序号' }]}
                >
                    <GateInput htmlType="number" min={1} size="md" placeholder={sequencePlaceholder} />
                </Form.Item>

                <Form.Item
                    name="period"
                    label={<SprintCreateFieldLabel>时间周期</SprintCreateFieldLabel>}
                    rules={[{
                        validator: (_, value?: [Date | null, Date | null]) => (
                            value?.[0] && value?.[1]
                                ? Promise.resolve()
                                : Promise.reject(new Error('请选择时间周期'))
                        ),
                    }]}
                    className="!mb-0"
                >
                    <DateRangePickerDesktop
                        ref={datePickerRef}
                        locale="zh"
                        inputFormat="YYYY-MM-DD"
                        startTimePlaceholder="开始日期"
                        endTimePlaceholder="结束日期"
                        type="primary"
                        size="md"
                        w="100%"
                        allowSingleDateInRange
                        withClear
                        withinPortal
                        modal
                        zIndex={240}
                        onDropdownOpen={() => setDatePickerOpen(true)}
                        onDropdownClose={() => setDatePickerOpen(false)}
                    />
                </Form.Item>
            </Form>
            <GateModal.Footer>
                <div className="flex justify-end gap-3">
                    <GateButton type="secondary" size="md" disabled={createMutation.isPending} onClick={handleClose}>
                        取消
                    </GateButton>
                    <GateButton type="primary" size="md" loading={createMutation.isPending} onClick={() => void handleSave()}>
                        保存
                    </GateButton>
                </div>
            </GateModal.Footer>
        </GateModal>
    );
}

export function ProjectSpaceSprintsPage() {
    const currentUser = useCurrentUserStore((s) => s.user);
    const isCurrentUserLoading = useCurrentUserStore((s) => s.loading);
    const [createType, setCreateType] = useState<SprintType>('week');
    const [createOpen, setCreateOpen] = useState(false);
    const [autoGenerateType, setAutoGenerateType] = useState<SprintType>('week');
    const [autoGenerateOpen, setAutoGenerateOpen] = useState(false);
    const [deletingId, setDeletingId] = useState<string>();
    const [weekCalendarRange, setWeekCalendarRange] = useState<[Dayjs | null, Dayjs | null] | null>(createDefaultCalendarRange);
    const [biweekCalendarRange, setBiweekCalendarRange] = useState<[Dayjs | null, Dayjs | null] | null>(createDefaultCalendarRange);
    const weekCalendarQuery = useMemo(() => buildCalendarQuery(weekCalendarRange), [weekCalendarRange]);
    const biweekCalendarQuery = useMemo(() => buildCalendarQuery(biweekCalendarRange), [biweekCalendarRange]);
    const [weekKeyword, setWeekKeyword] = useState('');
    const [biweekKeyword, setBiweekKeyword] = useState('');
    const [weekSource, setWeekSource] = useState('all');
    const [biweekSource, setBiweekSource] = useState('all');
    const calendar = {
        week: { ...weekCalendarQuery, keyword: weekKeyword.trim() || undefined, source: weekSource === 'all' ? undefined : weekSource },
        biweek: { ...biweekCalendarQuery, keyword: biweekKeyword.trim() || undefined, source: biweekSource === 'all' ? undefined : biweekSource },
    };
    usePublishPageSnapshot({ filters: calendar, read: { tool: 'codrive.iteration.list', args: { calendar } } });
    const isSystemAdmin = isSystemAdminUser(currentUser);
    const permissionsLoading = isCurrentUserLoading;
    const canAccessIterations = !permissionsLoading;
    const canManageIterations = isSystemAdmin;
    const weekCalendarsQuery = useIterationCalendarsQuery(weekCalendarQuery, canAccessIterations);
    const biweekCalendarsQuery = useIterationCalendarsQuery(biweekCalendarQuery, canAccessIterations);
    const deleteMutation = useDeleteIterationMutation();
    const weekRows = useMemo(() => (
        (weekCalendarsQuery.data?.list ?? []).map(toSprintRow).filter((row) => row.type === 'week')
    ), [weekCalendarsQuery.data?.list]);
    const biweekRows = useMemo(() => (
        (biweekCalendarsQuery.data?.list ?? []).map(toSprintRow).filter((row) => row.type === 'biweek')
    ), [biweekCalendarsQuery.data?.list]);

    function openCreateModal(type: SprintType) {
        setCreateType(type);
        setCreateOpen(true);
    }

    function openAutoGenerateModal(type: SprintType) {
        setAutoGenerateType(type);
        setAutoGenerateOpen(true);
    }

    async function handleDelete(id: string) {
        setDeletingId(id);
        try {
            await deleteMutation.mutateAsync(id);
            showNotification({ type: 'success', message: '迭代已删除' });
        } finally {
            setDeletingId(undefined);
        }
    }

    if (permissionsLoading) {
        return (
            <div className="flex h-full min-h-[520px] items-center justify-center bg-[var(--app-surface-alt)]">
                <Loading size={24} />
            </div>
        );
    }

    if (!canAccessIterations) {
        return <IterationPermissionDenied />;
    }

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <PageHeader title="迭代管理" showIcon={false} variant="management" className={styles.header} />
                <div className={`${styles.body} !pt-3 flex flex-col gap-4 overflow-y-auto`}>
                {canManageIterations && <div className="flex shrink-0 flex-wrap justify-end gap-2">
                    <CreateButton size="xs" h={32} radius={99} onClick={() => openCreateModal('week')}>新建单周迭代</CreateButton>
                    <CreateButton size="xs" h={32} radius={99} onClick={() => openCreateModal('biweek')}>新建双周迭代</CreateButton>
                </div>}
                <SprintSection
                    type="week"
                    title="单周迭代（Week · 自然周命名）"
                    description="已生成日历 + 迭代列表"
                    canManage={canManageIterations}
                    onAutoGenerate={() => openAutoGenerateModal('week')}
                    rows={weekRows}
                    loading={weekCalendarsQuery.isLoading}
                    onDelete={handleDelete}
                    deletingId={deletingId}
                    keyword={weekKeyword} setKeyword={setWeekKeyword} source={weekSource} setSource={setWeekSource}
                    calendarRange={weekCalendarRange}
                    onCalendarRangeChange={setWeekCalendarRange}
                />
                <SprintSection
                    type="biweek"
                    title="双周迭代（Sprint）"
                    description="已生成日历 + 迭代列表"
                    canManage={canManageIterations}
                    onAutoGenerate={() => openAutoGenerateModal('biweek')}
                    rows={biweekRows}
                    loading={biweekCalendarsQuery.isLoading}
                    onDelete={handleDelete}
                    deletingId={deletingId}
                    keyword={biweekKeyword} setKeyword={setBiweekKeyword} source={biweekSource} setSource={setBiweekSource}
                    calendarRange={biweekCalendarRange}
                    onCalendarRangeChange={setBiweekCalendarRange}
                />
                </div>
                {canManageIterations && (
                    <>
                        <AutoGenerateModal
                            open={autoGenerateOpen}
                            type={autoGenerateType}
                            onClose={() => setAutoGenerateOpen(false)}
                        />
                        <SprintCreateModal
                            open={createOpen}
                            type={createType}
                            onClose={() => setCreateOpen(false)}
                        />
                    </>
                )}
            </div>
        </div>
    );
}
