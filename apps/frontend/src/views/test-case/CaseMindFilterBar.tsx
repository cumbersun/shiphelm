import { useTranslation } from 'react-i18next';
import { PopupMenu } from '@/ui';
import type { CaseGraphGroup } from '@/api/testCase';
import { countCaseFilterSelections, NONE_FILTER_VALUE, type CaseFilterOptions, type CaseFilterState, type FilterOption } from './caseFilters';

/**
 * 脑图筛选条（照 qc-infra 脑图页 mind-filter-bar）：重要性四档平铺直点；模块 / 日期 / 类型 / 状态走下拉多选（日期单选）。
 * 只改筛选状态，放行集由 caseFilters.filterCaseIds 算。
 */

const CHIP = 'inline-flex h-[22px] cursor-pointer items-center gap-1 rounded-full border border-solid px-2 text-[11px] transition-colors';
const CHIP_OFF = 'border-[var(--color-line-divider-strong,var(--app-border))] bg-transparent text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))]';
const CHIP_ON = 'border-[var(--color-brand-primary,#2e90fa)] bg-[var(--color-brand-primary-light,rgba(46,144,250,0.12))] text-[var(--color-brand-primary,#2e90fa)]';

export interface CaseMindFilterBarProps {
    options: CaseFilterOptions;
    groups: CaseGraphGroup[];
    filters: CaseFilterState;
    onChange: (next: CaseFilterState) => void;
}

function toggle(set: Set<string>, value: string): Set<string> {
    const next = new Set(set);
    if (next.has(value)) next.delete(value);
    else next.add(value);
    return next;
}

/** 分组树扁平成带缩进的菜单项（文档序 = sort_key 序） */
function flattenGroups(groups: CaseGraphGroup[]): Array<{ id: string; label: string }> {
    const children = new Map<string, CaseGraphGroup[]>();
    for (const group of groups) {
        const key = group.parent_id ?? '';
        children.set(key, [...(children.get(key) ?? []), group]);
    }
    const out: Array<{ id: string; label: string }> = [];
    const walk = (parentId: string, depth: number) => {
        for (const group of [...(children.get(parentId) ?? [])].sort((a, b) => (a.sort_key < b.sort_key ? -1 : a.sort_key > b.sort_key ? 1 : 0))) {
            out.push({ id: group.id, label: `${'　'.repeat(depth)}· ${group.name}` });
            walk(group.id, depth + 1);
        }
    };
    walk('', 0);
    return out;
}

export function CaseMindFilterBar({ options, groups, filters, onChange }: CaseMindFilterBarProps) {
    const { t } = useTranslation();
    const total = countCaseFilterSelections(filters);
    const category = (key: 'module' | 'date' | 'type' | 'status', label: string, hint: string, count: number, items: Array<{ key: string; label: string; checked: boolean; onClick: () => void }>) => (
        <PopupMenu key={key}>
            <PopupMenu.Trigger>
                <button type="button" className={`${CHIP} ${count > 0 ? CHIP_ON : CHIP_OFF}`} title={hint}>
                    {label}{count > 0 ? <b className="tabular-nums">{count}</b> : null}<span aria-hidden>▾</span>
                </button>
            </PopupMenu.Trigger>
            <PopupMenu.Content
                size="sm"
                menu={items.length > 0
                    ? items.map((item) => ({ key: item.key, label: `${item.checked ? '✓ ' : '　 '}${item.label}`, onClick: item.onClick }))
                    : [{ key: 'empty', label: key === 'date' ? t('caseManagement.mindmap.filterNoDates') : '—', disabled: true }]}
            />
        </PopupMenu>
    );
    const optionItems = (list: FilterOption[], selected: Set<string>, apply: (next: Set<string>) => void) => list.map((option) => ({
        key: option.value,
        label: `${option.label} (${option.count})`,
        checked: selected.has(option.value),
        onClick: () => apply(toggle(selected, option.value)),
    }));
    return (
        <div className="flex shrink-0 flex-wrap items-center gap-2 bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-1.5">
            {total > 0 ? (
                <button
                    type="button"
                    className={`${CHIP} ${CHIP_OFF}`}
                    onClick={() => onChange({ status: new Set(), prio: new Set(), type: new Set(), module: new Set(), date: '' })}
                >
                    ✕ {t('caseManagement.mindmap.filterClear')} <b className="tabular-nums">{total}</b>
                </button>
            ) : null}
            <span className="inline-flex items-center gap-1">
                <span className="text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.mindmap.filterPrio')}</span>
                {options.prio.map((option) => {
                    const on = filters.prio.has(option.value);
                    return (
                        <button
                            key={option.value}
                            type="button"
                            aria-pressed={on}
                            className={`${CHIP} ${on ? CHIP_ON : CHIP_OFF}`}
                            onClick={() => onChange({ ...filters, prio: toggle(filters.prio, option.value) })}
                        >
                            {option.label}<span className="tabular-nums opacity-70">{option.count}</span>
                        </button>
                    );
                })}
            </span>
            <span aria-hidden className="h-4 w-px bg-[var(--color-line-divider-strong,var(--app-border))]" />
            {category('module', t('caseManagement.mindmap.filterModule'), t('caseManagement.mindmap.filterModuleHint'), filters.module.size,
                flattenGroups(groups).map((group) => ({
                    key: group.id,
                    label: group.label,
                    checked: filters.module.has(group.id),
                    onClick: () => onChange({ ...filters, module: toggle(filters.module, group.id) }),
                })))}
            {category('date', t('caseManagement.mindmap.filterDate'), t('caseManagement.mindmap.filterDateHint'), filters.date ? 1 : 0, [
                ...(options.date.length > 0 ? [{ key: '__all__', label: t('caseManagement.mindmap.filterAll'), checked: !filters.date, onClick: () => onChange({ ...filters, date: '' }) }] : []),
                ...options.date.map((option) => ({
                    key: option.value,
                    label: `${option.label} (${option.count})`,
                    checked: filters.date === option.value,
                    onClick: () => onChange({ ...filters, date: filters.date === option.value ? '' : option.value }),
                })),
            ])}
            {category('type', t('caseManagement.mindmap.filterType'), t('caseManagement.mindmap.filterTypeHint'), filters.type.size,
                optionItems(options.type, filters.type, (next) => onChange({ ...filters, type: next })))}
            {category('status', t('caseManagement.mindmap.filterStatus'), t('caseManagement.mindmap.filterStatusHint'), filters.status.size,
                optionItems(options.status, filters.status, (next) => onChange({ ...filters, status: next })))}
            {filters.prio.has(NONE_FILTER_VALUE) ? null : null}
        </div>
    );
}
