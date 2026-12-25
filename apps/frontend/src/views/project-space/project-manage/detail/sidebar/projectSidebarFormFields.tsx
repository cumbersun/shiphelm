import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
import { PropertyTag } from '@/ui/PropertyTag';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { resolveBusinessLineOptionLabels } from '@/api/parentBusinessApi';
/**
 * @file src/views/project-space/project-manage/detail/sidebar/projectSidebarFormFields.tsx
 * @module project-space/project-manage
 * @description 项目详情右侧属性栏 Form 绑定字段（Select / Date / 业务线 cascader）。
 * @owner miquel-fe
 */
import { useEffect, useRef, useState, type ComponentProps, type ReactNode } from 'react';
import { PropertySelect as GateSelect } from '@/ui/PropertySelect';
import { DatePickerDesktop } from '@/ui/DatePicker';
import type { Dayjs } from 'dayjs';
import dayjs from 'dayjs';
import { SidebarBusinessLineMultiCascader } from '@/components/SidebarBusinessLineMultiCascader';
import { SidebarBusinessLineSelect } from '@/components/SidebarBusinessLineSelect';
import {
    SIDEBAR_FIELD_LEADING_CLASS,
    SIDEBAR_MIRROR_SELECT_RENDER_VALUE,
    SidebarFieldSelectSlot,
    sidebarFieldValueTextClass,
} from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';
import { ProjectScheduleIcon } from '../../../detail-sidebar/icons';
import {
    PROJECT_SIDEBAR_DATE_EDITOR_CLASS,
    PROJECT_SIDEBAR_DROPDOWN_Z_INDEX,
    PROJECT_SIDEBAR_MIRROR_SELECT_ROOT_CLASS,
    PROJECT_SIDEBAR_TRANSPARENT_SELECT_CLASS_NAMES,
    projectSidebarMirrorLeading,
} from './projectSidebarLayout';
import type { ProjectSidebarSelectOption } from './projectSidebarOptions';

const PROJECT_SIDEBAR_BUSINESS_MULTI_CASCADER_OVERLAY_CLASS = [
    'h-full w-full',
    '[--gui-multiSelect-active-bg:transparent]',
    '[--gui-multiSelect-bg:transparent]',
    '[--gui-multiSelect-border-c:transparent]',
    '[--gui-multiSelect-border-w:0px]',
    '[--gui-multiSelect-fz:14px]',
    '[--gui-multiSelect-h:24px]',
    '[--gui-multiSelect-hover-bg:transparent]',
    '[--gui-multiSelect-input-py:0px]',
    '[--gui-multiSelect-pressed-bg:transparent]',
    '[--gui-multiSelect-r:999px]',
    '[&_.gui-multiSelect-pill]:!hidden',
    '[&_input]:!h-[24px]',
    '[&_input]:!min-h-[24px]',
    '[&_input]:!rounded-full',
    '[&_input]:!border-0',
    '[&_input]:!bg-transparent',
    '[&_input]:!text-transparent',
    '[&_input]:!caret-transparent',
].join(' ');

function ProjectSidebarDateTarget({
    'data-dropdown-open': dropdownOpen,
}: {
    value?: string;
    onClick?: () => void;
    'data-dropdown-open'?: boolean;
}) {
    return (
        <span
            data-dropdown-open={dropdownOpen}
            className="block h-6 w-full border-0 bg-transparent p-0 shadow-none"
        ><span className="sr-only">选择立项时间</span></span>
    );
}

export function ProjectSidebarFormSelect({
    value,
    onChange,
    leading,
    displayLabel,
    muted,
    options,
    renderOption,
    onDropdownClose,
    allowDeselect = false,
    searchable,
    popoverWidth,
}: {
    value?: string | null;
    onChange?: (value: string | null) => void;
    leading?: ReactNode;
    displayLabel: string;
    muted?: boolean;
    options: ProjectSidebarSelectOption[];
    renderOption?: ComponentProps<typeof GateSelect>['renderOption'];
    onDropdownClose?: () => void;
    allowDeselect?: boolean;
    searchable?: boolean;
    popoverWidth?: ComponentProps<typeof GateSelect>['popoverWidth'];
}) {
    const [searchText, setSearchText] = useState('');
    const withSearch = searchable ?? options.length > 6;
    const filteredOptions = withSearch ? options.filter(option => option.label.toLowerCase().includes(searchText.trim().toLowerCase())) : options;
    const mirrorLabel = options.find((option) => option.value === value)?.label ?? displayLabel;
    const mirrorMuted = muted ?? !value;

    return (
        <SidebarFieldSelectSlot
            leading={projectSidebarMirrorLeading(leading)}
            label={mirrorMuted ? <PropertyEmptyValue label={displayLabel} /> : mirrorLabel}
            labelClassName={sidebarFieldValueTextClass(mirrorMuted)}
        >
            <GateSelect
                size="xs"
                h={24}
                value={value || null}
                data={filteredOptions}
                allowDeselect={allowDeselect}
                search={withSearch ? { value: searchText, onChange: setSearchText, placeholder: "搜索选项" } : undefined}
                noDefaultIcon
                defaultDropdownOpened
                withinPortal
                popoverWidth={popoverWidth ?? "min(240px, calc(100vw - 32px))"}
                zIndex={PROJECT_SIDEBAR_DROPDOWN_Z_INDEX}
                className={PROJECT_SIDEBAR_MIRROR_SELECT_ROOT_CLASS}
                classNames={PROJECT_SIDEBAR_TRANSPARENT_SELECT_CLASS_NAMES}
                renderValue={SIDEBAR_MIRROR_SELECT_RENDER_VALUE}
                renderOption={renderOption}
                onChange={onChange}
                onDropdownClose={onDropdownClose}
            />
        </SidebarFieldSelectSlot>
    );
}

export function ProjectSidebarFormDatePicker({
    value,
    onChange,
    displayLabel,
    muted,
    onCommit,
    onCancel,
}: {
    value?: Dayjs | null;
    onChange?: (value: Dayjs | null) => void;
    displayLabel: string;
    muted?: boolean;
    /**
     * 选中日期后紧跟着触发保存。不能挂在组件的 onDropdownClose 上——那个事件先于 onChange 派发，
     * 保存时读到的还是旧值，会被判成「没变化」而直接退出编辑、请求根本不发。
     */
    onCommit?: () => void;
    onCancel?: () => void;
}) {
    const selectionCommitted = useRef(false);
    useEffect(() => {
        if (!onCancel) return;
        // The date panel owns a separate portal. Consume Escape before Gate's document listener.
        const cancel = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.isComposing) return;
            event.preventDefault(); event.stopPropagation(); onCancel();
        };
        document.addEventListener('keydown', cancel, true);
        return () => document.removeEventListener('keydown', cancel, true);
    }, [onCancel]);
    const mirrorLabel = value?.isValid() ? value.format('YYYY-MM-DD') : displayLabel;
    const mirrorMuted = muted ?? !value;

    return (
        <SidebarFieldSelectSlot
            leading={<span className={SIDEBAR_FIELD_LEADING_CLASS}><ProjectScheduleIcon /></span>}
            label={mirrorMuted ? <PropertyEmptyValue field="立项时间" /> : mirrorLabel}
            labelClassName={sidebarFieldValueTextClass(mirrorMuted)}
            overlayFullBleed
        >
            <div className={PROJECT_SIDEBAR_DATE_EDITOR_CLASS}>
                <DatePickerDesktop
                    locale="zh"
                    inputFormat="YYYY-MM-DD"
                    value={value ? value.toDate() : null}
                    targetComponent={ProjectSidebarDateTarget}
                    initiallyOpened
                    hideIcons
                    withinPortal
                    zIndex={PROJECT_SIDEBAR_DROPDOWN_Z_INDEX}
                    dropdownPosition="bottom-end"
                    popoverOffset={4}
                    placeholder="立项时间"
                    w="100%"
                    onDropdownClose={() => {
                        // Gate closes before onChange; defer dismissal so a picked date still saves.
                        queueMicrotask(() => { if (!selectionCommitted.current) onCancel?.(); });
                    }}
                    onChange={(date) => {
                        selectionCommitted.current = true;
                        // Form.Item 注入的 onChange 同步写表单值，写完立刻保存，顺序才有保证
                        onChange?.(date ? dayjs(date) : null);
                        onCommit?.();
                    }}
                />
            </div>
        </SidebarFieldSelectSlot>
    );
}

export function ProjectSidebarBusinessLineSelectEditor({
    value,
    onChange,
    options,
    loading,
    displayLabel,
    muted,
    onDropdownClose,
    testId,
}: {
    value?: string;
    onChange?: (value?: string) => void;
    leading?: ReactNode;
    options: ComponentProps<typeof SidebarBusinessLineSelect>['options'];
    loading?: boolean;
    displayLabel: string;
    muted?: boolean;
    onDropdownClose?: () => void;
    testId?: string;
}) {
    return (
        <SidebarFieldSelectSlot
            leading={null}
            label={muted ? <PropertyEmptyValue field="主导业务线" /> : <PropertyTag variant="mono" tone="brand" className="requirement-business-tag"><CascaderOptionLabel text={displayLabel} disabled>{displayLabel.split(' / ').pop() || displayLabel}</CascaderOptionLabel></PropertyTag>}
            labelClassName={sidebarFieldValueTextClass(muted)}
            overlayFullBleed
        >
            <SidebarBusinessLineSelect
                appearance="mirror"
                value={value}
                options={options}
                loading={loading}
                placeholder="选择主导业务线"
                defaultOpened
                testId={testId}
                onChange={onChange}
                onDropdownClose={onDropdownClose}
            />
        </SidebarFieldSelectSlot>
    );
}

export function ProjectSidebarCollaborationBusinessEditor({
    value,
    onChange,
    options,
    loading,
    displayLabel,
    muted,
    onBlur,
    onDropdownClose,
}: {
    value?: string[];
    onChange?: (value?: string[]) => void;
    leading?: ReactNode;
    options: ComponentProps<typeof SidebarBusinessLineMultiCascader>['options'];
    loading?: boolean;
    displayLabel: string;
    muted?: boolean;
    onBlur?: () => void;
    onDropdownClose?: () => void;
}) {
    return (
        <SidebarFieldSelectSlot
            leading={null}
            label={<PropertyValueTags label="协作业务线" editing values={resolveBusinessLineOptionLabels(options, value ?? []).map(label => label.split(' / ').pop() || label)} />}
            labelClassName={sidebarFieldValueTextClass(muted)}
            overlayFullBleed
        >
            <div className="absolute inset-0 z-[1] flex min-w-0 items-center">
                <SidebarBusinessLineMultiCascader
                    value={value}
                    options={options}
                    loading={loading}
                    placeholder="选择协作业务线"
                    zIndex={PROJECT_SIDEBAR_DROPDOWN_Z_INDEX}
                    className={PROJECT_SIDEBAR_BUSINESS_MULTI_CASCADER_OVERLAY_CLASS}
                    targetComponent={({ onClick, dropdownOpened }) => (
                        <button
                            type="button"
                            aria-expanded={dropdownOpened}
                            aria-label={displayLabel}
                            className="absolute inset-0 z-[1] h-full w-full border-0 bg-transparent p-0"
                            onClick={onClick}
                        />
                    )}
                    onChange={onChange}
                    onBlur={onBlur}
                    onDropdownClose={onDropdownClose}
                />
            </div>
        </SidebarFieldSelectSlot>
    );
}
