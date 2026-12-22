/**
 * @file src/components/advanced-entity/ViewManagementFields.tsx
 * @module query-views
 * @description 视图管理弹窗的归属与归档字段。
 * @owner hankin
 */
import { PropertySearchSelect as SearchSelect, PropertySelect as Select } from '@/ui/PropertySelect';
import { IconChevronDown } from '@/ui/icons';
import { EmptyState } from '@/ui/EmptyState';
import { useId } from 'react';
import { useFilterDropdown } from './FilterEditingContext';
import { ViewFieldHelp } from './ViewFieldHelp';
import styles from './ViewManagementPage.module.css';
import type { QueryViewSettings } from '@/api/queryViewManagementApi';
import type { EntityViewPayload, SelectOption } from './advancedEntityTypes';

export function ViewManagementFields({ value, folders, disabled, editing, canCreateSpaceView = false, fieldHeight = 32, onChange }: {
    value: QueryViewSettings;
    folders: Array<SelectOption & { scope?: 'space' | 'personal' }>;
    disabled: boolean;
    fieldHeight?: 32 | 40;
    canCreateSpaceView?: boolean;
    editing: boolean;
    onChange: (value: QueryViewSettings) => void;
}) {
    const fieldId = useId();
    const ownershipDropdown = useFilterDropdown();
    const folderDropdown = useFilterDropdown();
    const ownership = value.ownership ?? 'space';
    return <>
        <div className="grid min-w-0 gap-3 text-[13px] font-normal sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
            <div className="flex min-w-0 flex-col gap-1.5">
                <label className="flex min-h-6 items-center" htmlFor={`${fieldId}-ownership`}>视图归属</label>
                <Select h={fieldHeight} classNames={{ input: styles.fieldInput }} rightSection={<IconChevronDown size={14} stroke={1.5} aria-hidden />} zIndex={1500} {...ownershipDropdown.gateProps} id={`${fieldId}-ownership`} aria-label="视图归属" size="sm" value={ownership} data={[{ value: 'space', label: '空间视图', disabled: !canCreateSpaceView }, { value: 'personal', label: '个人视图' }]} disabled={disabled} onChange={(scope: string | null) => { if ((scope === 'space' && canCreateSpaceView) || scope === 'personal') onChange({ ...value, ownership: scope }); }} />
            </div>
            <div className="flex min-w-0 flex-col gap-1.5">
                <div className="flex min-h-6 items-center gap-1">
                    <label htmlFor={`${fieldId}-folder`}>所属文件夹 <span className="text-[var(--color-function-error)]">*</span></label>
                    <ViewFieldHelp label="所属文件夹">{`文件夹只用于组织视图，不决定视图的可见范围和编辑权限。${editing ? '移动后保留视图原有权限。' : '空间文件夹下也可以创建个人视图。'}视图数据仍按访问者原有的数据权限展示。`}</ViewFieldHelp>
                </div>
                <SearchSelect h={fieldHeight} classNames={{ input: styles.fieldInput }} rightSection={<IconChevronDown size={14} stroke={1.5} aria-hidden />} zIndex={1500} {...folderDropdown.gateProps} id={`${fieldId}-folder`} aria-label="所属文件夹" size="sm" data={folders} value={value.folderId || null}
                    searchPlaceholder="搜索文件夹名称或路径" withCloseButton={false}
                    nothingFound={<EmptyState label="暂无匹配的文件夹" variant="compact" />}
                    placeholder="请选择一级或二级文件夹" disabled={disabled}
                    onChange={(folderId: string | null) => { if (folders.some(folder => folder.value === folderId && !folder.disabled)) onChange({ ...value, folderId: folderId ?? '' }); }} />
            </div>
            {!folders.some(folder => !folder.disabled) ? <span className="text-[12px] text-[var(--color-text-text-tertiary)] sm:col-span-2">还没有可用文件夹，请先在对应的管理页新建文件夹。</span> : null}
        </div>
    </>;
}

export function ViewVisibilityOption({
    value,
    compact = false,
    checked,
    disabled,
    title,
    description,
    onChange,
}: {
    value: EntityViewPayload['visibility'];
    compact?: boolean;
    checked: boolean;
    disabled?: boolean;
    title: string;
    description: string;
    onChange: (value: EntityViewPayload['visibility']) => void;
}) {
    return (
        <label className={`box-border flex items-center rounded-[8px] border border-solid transition-colors ${compact ? 'min-h-[52px] gap-2 px-3 py-2' : 'min-h-[62px] gap-3 px-4 py-3'} ${
            disabled
                ? 'cursor-not-allowed opacity-60'
                : 'cursor-pointer'
        } ${
            checked
                ? 'border-[var(--color-text-text-primary,#070808)] bg-[var(--color-cmpt-input,#f5f6f7)]'
                : 'border-transparent bg-[var(--color-cmpt-input,#f5f6f7)] hover:border-[var(--color-text-text-primary,#070808)]'
        }`}>
            <input
                type="radio"
                name="save-view-visibility"
                value={value}
                checked={checked}
                disabled={disabled}
                className="size-4 shrink-0 accent-[var(--color-text-text-primary,#070808)]"
                onChange={() => onChange(value)}
            />
            <span className="block min-w-0">
                <span className="block text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{title}</span>
                <span className="mt-1 block text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                    {description}
                </span>
            </span>
        </label>
    );
}
