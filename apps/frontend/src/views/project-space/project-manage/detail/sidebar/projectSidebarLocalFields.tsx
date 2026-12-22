import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { propertyMenuProps } from '@/ui/propertyPresentation';
import { usePropertyEditFocus } from '@/ui/usePropertyEditFocus';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
/**
 * @file src/views/project-space/project-manage/detail/sidebar/projectSidebarLocalFields.tsx
 * @module project-space/project-manage
 * @description 项目新建/详情右侧属性栏本地态字段（点击编辑、无边框 mirror 交互）。
 * @owner miquel-fe
 */
import { useEffect, useRef, useState, type ComponentProps, type ReactNode } from 'react';
import {
    MultiSelect as GateMultiSelect,
    Select as GateSelect,
} from '@gate/gate-ui';
import { PropertySelect, PropertyMultiSelect } from '@/ui/PropertySelect';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { usePropertySelectionDraft } from '@/ui/usePropertySelectionDraft';
import { PROPERTY_SEARCH_CLASS } from '@/ui/propertyPresentation';
import { SIDEBAR_USER_SELECT_DROPDOWN_CLASS } from '@/ui/SidebarUserSelect';
import {
    SIDEBAR_MIRROR_SELECT_RENDER_VALUE,
    SidebarFieldEditor,
    SidebarFieldSelectSlot,
    SidebarFieldTrigger,
    sidebarFieldValueTextClass,
} from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';
import {
    PROJECT_SIDEBAR_DROPDOWN_Z_INDEX,
    PROJECT_SIDEBAR_FIELD_LABEL_CLASS,
    PROJECT_SIDEBAR_FIELD_ROW_CLASS,
    PROJECT_SIDEBAR_MIRROR_SELECT_ROOT_CLASS,
    PROJECT_SIDEBAR_TRANSPARENT_SELECT_CLASS_NAMES,
    ProjectSidebarFieldRow,
    projectSidebarMirrorLeading,
} from './projectSidebarLayout';
import { useSidebarSelectionDraft } from '../../../detail-sidebar/useSidebarSelectionDraft';
import type { ProjectSidebarSelectOption } from './projectSidebarOptions';

export function ProjectSidebarLocalSelectField({
    ariaLabel,
    fieldLabel,
    icon,
    value,
    options,
    placeholder,
    onChange,
    searchable,
    renderOption,
    withinPortal = true,
    popoverWidth,
    dropdownClassName,
    optionClassName,
    readOnly = false,
}: {
    ariaLabel: string;
    fieldLabel: string;
    icon?: ReactNode;
    value?: string | null;
    options: readonly ProjectSidebarSelectOption[];
    placeholder: string;
    onChange?: (value: string) => void | Promise<void>;
    searchable?: boolean;
    renderOption?: ComponentProps<typeof GateSelect>['renderOption'];
    withinPortal?: boolean;
    popoverWidth?: ComponentProps<typeof GateSelect>['popoverWidth'];
    dropdownClassName?: string;
    optionClassName?: string;
    readOnly?: boolean;
}) {
    const triggerRef = useRef<HTMLButtonElement>(null);
    const [searchText, setSearchText] = useState('');
    const withSearch = searchable ?? options.length > 6;
    const selection = usePropertySelectionDraft({
        value: value ?? '', onSave: next => onChange?.(next), readOnly,
        closeOnCommit: true, triggerRef,
    });
    const label = options.find((option) => option.value === value)?.label ?? placeholder;

    if (readOnly) {
        return (
            <div className={PROJECT_SIDEBAR_FIELD_ROW_CLASS}>
                <span className={PROJECT_SIDEBAR_FIELD_LABEL_CLASS}>{fieldLabel}</span>
                <div className="flex h-6 w-full min-w-0 items-center gap-1 px-2">
                    {projectSidebarMirrorLeading(icon)}
                    <span className={sidebarFieldValueTextClass(!value)}>{value ? label : <PropertyEmptyValue field={fieldLabel} readOnly={readOnly} />}</span>
                </div>
            </div>
        );
    }

    return (
        <div>
        <div className={PROJECT_SIDEBAR_FIELD_ROW_CLASS} aria-busy={selection.localSaving}>
            <span className={PROJECT_SIDEBAR_FIELD_LABEL_CLASS}>{fieldLabel}</span>
            {selection.opened ? (
                <SidebarFieldEditor className="!h-[28px] !w-full min-w-0" innerClassName="!px-2">
                    <SidebarFieldSelectSlot
                        leading={projectSidebarMirrorLeading(icon)}
                        label={value ? label : <PropertyEmptyValue field={fieldLabel} />}
                        labelClassName={sidebarFieldValueTextClass(!value)}
                    >
                        <PropertySelect
                            size="xs"
                            h={24}
                            value={selection.draft || null}
                            data={withSearch ? options.filter(option => option.label.toLowerCase().includes(searchText.trim().toLowerCase())) : options}
                            search={withSearch ? { value: searchText, onChange: setSearchText, placeholder: '搜索选项' } : undefined}
                            allowDeselect={false}
                            noDefaultIcon
                            defaultDropdownOpened
                            withinPortal={withinPortal}
                            popoverWidth={popoverWidth ?? "min(240px, calc(100vw - 32px))"}
                            zIndex={PROJECT_SIDEBAR_DROPDOWN_Z_INDEX}
                            className={PROJECT_SIDEBAR_MIRROR_SELECT_ROOT_CLASS}
                            classNames={{
                                ...PROJECT_SIDEBAR_TRANSPARENT_SELECT_CLASS_NAMES,
                                dropdown: `${PROPERTY_SEARCH_CLASS} ${dropdownClassName ?? ''}`,
                                option: `${PROJECT_SIDEBAR_TRANSPARENT_SELECT_CLASS_NAMES.option} ${optionClassName ?? ''}`,
                            }}
                            renderValue={SIDEBAR_MIRROR_SELECT_RENDER_VALUE}
                            renderOption={renderOption}
                            onChange={(nextValue: string | null) => {
                                if (nextValue) {
                                    selection.updateDraft(nextValue);
                                    void selection.commit(nextValue);
                                }
                            }}
                            onDropdownClose={() => selection.cancel()}
                        />
                    </SidebarFieldSelectSlot>
                </SidebarFieldEditor>
            ) : (
                <SidebarFieldTrigger
                    aria-label={ariaLabel}
                    className="!h-[28px] !w-full min-w-0"
                    innerClassName="!px-2"
                    buttonRef={triggerRef}
                    readOnly={selection.localSaving}
                    onClick={() => { setSearchText(''); selection.open(); }}
                >
                    {projectSidebarMirrorLeading(icon)}
                    <span className={sidebarFieldValueTextClass(!value)}>{value ? label : <PropertyEmptyValue field={fieldLabel} readOnly={readOnly} />}</span>
                </SidebarFieldTrigger>
            )}
        </div>
        <PropertySelectionFeedback saving={selection.localSaving} error={selection.error} onRetry={() => void selection.commit()} />
        </div>
    );
}

function ProjectSidebarMultiSelectValue({ labels, readOnly, editing = false }: { labels: string[]; placeholder: string; readOnly?: boolean; editing?: boolean }) {
    return <PropertyValueTags label="关联项目" values={labels} readOnly={readOnly} editing={editing} />;
}

/** 多选项的镜像字段，专供关联项目使用，避免改变通用单选属性字段的交互。 */
export function ProjectSidebarLocalMultiSelectField({
    ariaLabel,
    fieldLabel,
    icon,
    value,
    options,
    placeholder,
    onChange,
    searchable,
    searchPlaceholder = '搜索',
    withinPortal = true,
    popoverWidth,
    dropdownClassName,
    optionClassName,
    readOnly = false,
    onDraftSaveStateChange,
}: {
    ariaLabel: string;
    fieldLabel: string;
    icon?: ReactNode;
    value: string[];
    options: readonly ProjectSidebarSelectOption[];
    placeholder: string;
    onChange: (value: string[]) => void | Promise<void>;
    searchable?: boolean;
    searchPlaceholder?: string;
    withinPortal?: boolean;
    popoverWidth?: ComponentProps<typeof GateMultiSelect>['popoverWidth'];
    dropdownClassName?: string;
    optionClassName?: string;
    readOnly?: boolean;
    onDraftSaveStateChange?: (state: { saving: boolean; error: boolean }) => void;
}) {
    const selection = useSidebarSelectionDraft(value, onChange);
    const draftRef = useRef(selection.draft);
    draftRef.current = selection.draft;
    const openedRef = useRef(selection.opened);
    openedRef.current = selection.opened;
    useEffect(() => {
        onDraftSaveStateChange?.({ saving: selection.saving, error: selection.error });
    }, [onDraftSaveStateChange, selection.error, selection.saving]);
    const editing = selection.opened;
    const triggerRef = usePropertyEditFocus(editing);
    const draft = selection.draft;
    const labels = draft.map((selectedValue) => (
        options.find((option) => option.value === selectedValue)?.label ?? selectedValue
    ));
    if (readOnly) {
        return (
            <div className={PROJECT_SIDEBAR_FIELD_ROW_CLASS}>
                <span className={PROJECT_SIDEBAR_FIELD_LABEL_CLASS}>{fieldLabel}</span>
                <div className="flex h-6 w-full min-w-0 items-center gap-1 px-2">
                    {projectSidebarMirrorLeading(icon)}
                    <ProjectSidebarMultiSelectValue labels={labels} placeholder={placeholder} readOnly={readOnly} />
                </div>
            </div>
        );
    }
    // Gate MultiSelect 在 value 中包含尚未出现在 data 的 ID 时会直接读取
    // undefined.label。详情数据和项目列表并行加载，编辑入口需先过滤未加载选项。
    const availableValueSet = new Set(options.map((option) => option.value));
    const selectValue = draft.filter((selectedValue) => availableValueSet.has(selectedValue));
    const unavailableValue = draft.filter((selectedValue) => !availableValueSet.has(selectedValue));
    const mirror = <ProjectSidebarMultiSelectValue labels={labels} placeholder={placeholder} readOnly={readOnly} editing={editing} />;
    const mergedDropdownClassName = [
        searchable ? SIDEBAR_USER_SELECT_DROPDOWN_CLASS : '',
        dropdownClassName,
    ].filter(Boolean).join(' ');
    const renderOption = ({ option, checked }: { option: unknown; checked?: boolean }) => {
        const optionLabel = typeof option === 'string'
            ? option
            : String((option as { label?: string; value?: string }).label ?? (option as { value?: string }).value);
        return <PropertySelectOption checked={checked}><CascaderOptionLabel text={optionLabel} lines={2}>{optionLabel}</CascaderOptionLabel></PropertySelectOption>;
    };
    const targetComponent = ({ onClick, dropdownOpened }: { onClick: () => void; dropdownOpened?: boolean }) => (
        <button
            type="button"
            aria-label={ariaLabel}
            aria-expanded={Boolean(dropdownOpened)}
            className="flex h-6 w-full min-w-0 cursor-pointer items-center gap-1 rounded-full border-0 bg-transparent px-0 text-left shadow-none"
            disabled={selection.saving}
            onClick={onClick}
        >
            {projectSidebarMirrorLeading(icon)}
            {mirror}
        </button>
    );
    const sharedMultiSelectProps = {
        size: 'xs' as const,
        h: 24,
        value: selectValue,
        data: options,
        enablePill: false,
        dropdownOpened: editing,
        withinPortal,
        popoverWidth: popoverWidth ?? propertyMenuProps('project').popoverWidth,
        zIndex: PROJECT_SIDEBAR_DROPDOWN_Z_INDEX,
        classNames: {
            dropdown: `${PROPERTY_SEARCH_CLASS} ${mergedDropdownClassName}`,
            option: `${PROJECT_SIDEBAR_TRANSPARENT_SELECT_CLASS_NAMES.option} ${optionClassName ?? ''}`,
        },
        renderOption,
        targetComponent,
        onChange: (nextValue: string[]) => {
            const merged = [...new Set([...unavailableValue, ...nextValue])];
            // 关闭下拉时组件会先抛一次 []；延后处理，若随后已 close 则丢弃，避免把已选清空
            if (merged.length === 0 && draftRef.current.length > 0) {
                window.setTimeout(() => {
                    if (!openedRef.current) return;
                    selection.change(merged);
                }, 0);
                return;
            }
            selection.change(merged);
        },
        disabled: selection.saving,
        noDefaultCheckIcon: true,
        onDropdownClose: () => { void selection.close(); },
    };

    return (
        <div>
            <div className={PROJECT_SIDEBAR_FIELD_ROW_CLASS}>
                <span className={PROJECT_SIDEBAR_FIELD_LABEL_CLASS}>{fieldLabel}</span>
                {editing ? (
                    <SidebarFieldEditor className="!h-[28px] !w-full min-w-0" innerClassName="!px-2">
                        <div className="h-6 min-w-0 flex-1" onKeyDown={(event) => {
                            if (event.key === 'Escape') {
                                event.preventDefault();
                                event.stopPropagation();
                                void selection.close();
                            }
                        }}>
                            <PropertyMultiSelect
                                {...sharedMultiSelectProps}
                                menuKind="project"
                                withSearchBox={Boolean(searchable)}
                                triggerSearchBoxFocus
                                searchPlaceholder={searchPlaceholder}
                            />
                        </div>
                    </SidebarFieldEditor>
                ) : (
                    <SidebarFieldTrigger
                        buttonRef={triggerRef}
                        aria-label={ariaLabel}
                        className="!h-[28px] !w-full min-w-0"
                        innerClassName="!px-2"
                        onClick={selection.open}
                    >
                        {projectSidebarMirrorLeading(icon)}
                        {mirror}
                    </SidebarFieldTrigger>
                )}
            </div>
            {!onDraftSaveStateChange && selection.saving && <span role="status" className="pl-[80px] text-[11px] text-[var(--app-text-muted)]">保存中…</span>}
            <PropertySelectionFeedback saving={selection.saving} error={selection.error ? '保存失败，修改已保留' : ''} onRetry={() => void selection.close()} />
        </div>
    );
}

export function ProjectSidebarReadonlyValueRow({
    label,
    ariaLabel,
    leading,
    children,
    onClick,
}: {
    label: string;
    ariaLabel: string;
    leading?: ReactNode;
    children: ReactNode;
    onClick?: () => void;
}) {
    return (
        <ProjectSidebarFieldRow label={label}>
            <SidebarFieldTrigger
                aria-label={ariaLabel}
                className={`!h-[28px] !w-full min-w-0 ${onClick ? '' : '!cursor-default'}`}
                innerClassName="!px-2"
                onClick={onClick}
                editable={Boolean(onClick)}
            >
                {projectSidebarMirrorLeading(leading)}
                {children}
            </SidebarFieldTrigger>
        </ProjectSidebarFieldRow>
    );
}
