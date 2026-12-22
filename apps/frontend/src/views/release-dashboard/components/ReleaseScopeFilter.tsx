import { MANAGEMENT_FILTER_HINT_TEXT_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { useMemo } from 'react';
import { MultiCascaderSelect, SelectChevronIcon, SelectClearButton, type CascaderOption } from '@/ui';
import { IconSitemap } from '@/ui/icons';
import type { ReleaseDashboardResponse } from '@/types/releaseDashboard';
import { parseReleaseScopePaths, serializeReleaseScopePaths } from '../releaseDashboardViewModel';

/** 选项值使用完整路径（空间/业务/子业务），同一业务挂在多个空间下时仍能区分，网址中的 releaseScope 格式保持不变。 */
export function buildReleaseScopeOptions(spaces: ReleaseDashboardResponse['spaceOptions']): CascaderOption[] {
    const toKey = (path: string[]) => serializeReleaseScopePaths([path]);
    return spaces.map((space) => ({
        value: toKey([space.id]),
        label: space.name,
        children: (space.businessOptions ?? []).map((parent) => ({
            value: toKey([space.id, parent.id]),
            label: parent.name,
            children: parent.children?.map((child) => ({ value: toKey([space.id, parent.id, child.id]), label: child.name })),
        })),
    }));
}

export function ReleaseScopeFilter({
    spaces,
    paths,
    onChange,
}: {
    spaces: ReleaseDashboardResponse['spaceOptions'];
    paths: string[][];
    onChange: (paths: string[][]) => void;
}) {
    const options = useMemo(() => buildReleaseScopeOptions(spaces), [spaces]);
    const value = useMemo(() => paths.map((path) => serializeReleaseScopePaths([path])), [paths]);

    return (
        <MultiCascaderSelect
            options={options}
            value={value}
            onChange={(next) => onChange(next.flatMap((key) => parseReleaseScopePaths(key)))}
            selectParentChildren
            searchable
            searchPlaceholder="搜索空间/业务"
            placeholder="全部空间/业务"
            matchTriggerWidth={false}
            className="w-[240px] max-w-full shrink-0"
            data-testid="release-scope-filter"
            targetComponent={({ onClick, dropdownOpened, selectedOptions }) => {
                const labels = selectedOptions.map((option) => String(option.label));
                const summary = labels.length > 1 ? `${labels[0]} 等 ${labels.length} 项` : labels[0];
                return (
                    <div
                        role="button"
                        tabIndex={0}
                        aria-expanded={dropdownOpened}
                        aria-label={labels.length > 0 ? `空间/业务：${labels.join('、')}` : '全部空间/业务'}
                        title={labels.length > 0 ? labels.join('、') : undefined}
                        className="box-border flex h-8 w-full min-w-0 cursor-pointer items-center gap-1.5 management-filter-control rounded-full pl-3 pr-2.5 text-[14px] font-normal text-[var(--color-text-text-primary,var(--app-text))] outline-none focus-visible:outline focus-visible:outline-1 focus-visible:outline-[var(--color-line-border-strong,var(--app-border))]"
                        onClick={(event) => onClick(event)}
                        onKeyDown={(event) => {
                            if (event.key === 'Enter' || event.key === ' ') {
                                event.preventDefault();
                                onClick();
                            }
                        }}
                    >
                        <IconSitemap size={14} aria-hidden className="shrink-0 text-[color-mix(in_srgb,var(--color-text-text-secondary)_75%,var(--color-text-text-primary))]" />
                        <span className={`min-w-0 flex-1 truncate ${summary ? '' : MANAGEMENT_FILTER_HINT_TEXT_CLASS_NAME}`}>{summary ?? '全部空间/业务'}</span>
                        <SelectClearButton visible={labels.length > 0} onClear={() => onChange([])} />
                        <SelectChevronIcon opened={Boolean(dropdownOpened)} />
                    </div>
                );
            }}
        />
    );
}
