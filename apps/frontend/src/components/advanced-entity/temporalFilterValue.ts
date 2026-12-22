import type { EntityFieldDef, FilterCondition, FilterGroup, FilterOperator } from './advancedEntityTypes';

export const TEMPORAL_PRESET_OPTIONS = [
    { value: 'custom', label: '指定日期' },
    { value: 'today', label: '今天' }, { value: 'tomorrow', label: '明天' }, { value: 'yesterday', label: '昨天' },
    { value: 'this_week', label: '本周' }, { value: 'last_week', label: '上周' }, { value: 'next_week', label: '下周' },
    { value: 'this_month', label: '本月' }, { value: 'last_month', label: '上月' }, { value: 'next_month', label: '下月' },
    { value: 'past_days', label: '最近' }, { value: 'next_days', label: '未来' },
];

export type RelativeTemporalValue = { relative: string; days?: number };

export function isRelativeTemporalValue(value: unknown): value is RelativeTemporalValue {
    return Boolean(value && typeof value === 'object' && !Array.isArray(value) && 'relative' in value);
}

export function changeTemporalPreset(condition: FilterCondition, preset: string): FilterCondition {
    return { ...condition, value: preset === 'custom' ? undefined : {
        relative: preset,
        ...(['past_days', 'next_days'].includes(preset) ? { days: 7 } : {}),
    } };
}

export function getTemporalPresetLabel(value: unknown): string | undefined {
    if (!isRelativeTemporalValue(value)) return undefined;
    const label = TEMPORAL_PRESET_OPTIONS.find((option) => option.value === value.relative)?.label;
    return label && (['past_days', 'next_days'].includes(value.relative) ? `${label} ${value.days ?? ''} 天` : label);
}

const DAY_MS = 86_400_000;

function calendarDay(value: string): number | undefined {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return undefined;
    const [year, month, day] = value.split('-').map(Number);
    const date = new Date(0);
    date.setUTCFullYear(year, month - 1, day);
    date.setUTCHours(0, 0, 0, 0);
    if (year < 1 || date.getUTCFullYear() !== year || date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) return undefined;
    return date.getTime();
}

function temporalValue(value: unknown, dateType: EntityFieldDef['dateType']): { instant: number; dayOnly: boolean } | undefined {
    if (typeof value !== 'string') return undefined;
    const text = value.trim();
    const day = calendarDay(text);
    if (day !== undefined) return { instant: dateType === 'timestamptz' ? day - 8 * 3_600_000 : day, dayOnly: true };
    const match = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}):(\d{2}):(\d{2})(?:\.\d{1,9})?(Z|[+-]\d{2}:\d{2})?$/.exec(text);
    if (!match || calendarDay(match[1]) === undefined || Number(match[2]) > 23 || Number(match[3]) > 59 || Number(match[4]) > 59) return undefined;
    if (match[5] && match[5] !== 'Z' && (Number(match[5].slice(1, 3)) > 23 || Number(match[5].slice(4)) > 59)) return undefined;
    const instant = Date.parse(text.replace(' ', 'T') + (match[5] ? '' : '+08:00'));
    if (!Number.isFinite(instant)) return undefined;
    if (dateType === 'timestamptz') return { instant, dayOnly: false };
    // Natural date fields use the product calendar, even for legacy ISO values.
    return { instant: Math.floor((instant + 8 * 3_600_000) / DAY_MS) * DAY_MS, dayOnly: true };
}

export function getTemporalFilterError(field: EntityFieldDef, condition: FilterCondition): string | undefined {
    if (condition.op === 'empty' || condition.op === 'notEmpty') return undefined;
    if (isRelativeTemporalValue(condition.value)) {
        const { relative, days } = condition.value;
        if (!TEMPORAL_PRESET_OPTIONS.some((option) => option.value !== 'custom' && option.value === relative)) return '请选择有效的快捷日期';
        if (['past_days', 'next_days'].includes(relative) && (typeof days !== 'number' || !Number.isInteger(days) || days < 1 || days > 36500)) return '请输入 1～36500 的整数天数';
        return undefined;
    }
    if (condition.op !== 'between') return temporalValue(condition.value, field.dateType) ? undefined : '请选择有效日期或时间';
    if (!Array.isArray(condition.value) || condition.value.length !== 2) return '请选择完整的日期或时间范围';
    const start = temporalValue(condition.value[0], field.dateType);
    const end = temporalValue(condition.value[1], field.dateType);
    if (!start || !end) return '请选择完整的日期或时间范围';
    const exclusive = field.dateType === 'timestamptz' && end.dayOnly;
    const upper = end.instant + (exclusive ? DAY_MS : 0);
    if (start.instant > upper || (exclusive && start.instant === upper)) return '开始时间不能晚于结束时间';
    return undefined;
}

export function hasInvalidTemporalFilter(filter: FilterGroup | undefined, fields: EntityFieldDef[]): boolean {
    return filter?.children.some((node) => {
        if (node.type === 'group') return hasInvalidTemporalFilter(node, fields);
        const field = fields.find((item) => item.key === node.field);
        return field?.type === 'date' && Boolean(getTemporalFilterError(field, node));
    }) ?? false;
}

export function isWideTemporalCondition(field: EntityFieldDef | undefined, condition: FilterCondition): boolean {
    return field?.type === 'date' && condition.op !== 'empty' && condition.op !== 'notEmpty'
        && condition.op === 'between';
}

export function needsWideTemporalFilterPanel(filter: FilterGroup | undefined, fields: EntityFieldDef[]): boolean {
    return filter?.children.some((node) => node.type === 'group'
        ? needsWideTemporalFilterPanel(node, fields)
        : isWideTemporalCondition(fields.find((field) => field.key === node.field), node)) ?? false;
}

export function formatPickedFilterDate(date: Date, withTime: boolean, boundary: 'start' | 'end' = 'start'): string {
    const day = `${String(date.getFullYear()).padStart(4, '0')}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`;
    // Picker Dates represent calendar cells in the browser's zone. The query
    // Boundaries use the selected Beijing day's start/end, independent of that zone.
    return withTime ? `${day}T${boundary === 'end' ? '23:59:59' : '00:00:00'}+08:00` : day;
}

export function parsePickedFilterDate(value: unknown, withTime: boolean): Date | null {
    const parsed = temporalValue(value, withTime ? 'timestamptz' : 'date');
    if (!parsed) return null;
    const day = new Date(parsed.instant + (withTime ? 8 * 3_600_000 : 0));
    const local = new Date(0);
    local.setFullYear(day.getUTCFullYear(), day.getUTCMonth(), day.getUTCDate());
    local.setHours(0, 0, 0, 0);
    return local;
}

export function getTemporalFilterOperatorOptions(field: EntityFieldDef) {
    if (field.type !== 'date') return undefined;
    const order: Array<{ value: FilterOperator; label: string }> = [
        { value: 'eq', label: '等于' }, { value: 'neq', label: '不等于' },
        { value: 'gt', label: '大于' }, { value: 'gte', label: '大于等于' },
        { value: 'lt', label: '小于' }, { value: 'lte', label: '小于等于' },
        { value: 'empty', label: '为空' }, { value: 'notEmpty', label: '不为空' },
        { value: 'between', label: '在区间' },
    ];
    return order.filter(({ value }) => field.operators.includes(value));
}

export function formatPickedTemporalCondition(date: Date): string {
    // Date-only values let the server compare a complete Beijing calendar day.
    return formatPickedFilterDate(date, false);
}
