export { IterationEditableField } from '@/components/properties/IterationEditableField';
import { PropertySelect } from '@/ui/PropertySelect';
import { IterationEditableField } from '@/components/properties/IterationEditableField';
import { SidebarFieldClearButton, useSidebarFieldPointerDismiss } from '@/ui/PropertyFieldDismiss';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { PropertyMenuFeedback } from '@/ui/PropertyMenuFeedback';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { RequirementTypeIcon } from '@/components/RequirementTypeIcon';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { rememberCurrentBusinessLines } from '@/components/useRecentBusinessLines';
import { FeedbackFormItem, RequiredFieldLabel, useFormFieldFeedback } from '@/ui/FormFieldFeedback';
import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { usePropertyEditFocus } from '@/ui/usePropertyEditFocus';
import { useEffect, useMemo, useRef, useState, type ReactNode, type ComponentProps } from 'react';
import { Form } from 'antd';
import { PropertyLanguageIcon } from '@/ui/PropertyIcons';
import { PropertyTag } from '@/ui/PropertyTag';
import { IconUserPlus } from '@/ui/icons';
import {
    Avatar as GateAvatar,
    Checkbox as GateCheckbox,
} from '@gate/gate-ui';
import { PopupMenu, SidebarUserSelect, SidebarUserMultiSelect, SidebarUserOptionRow } from '@/ui';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import {
    resolveBusinessLineOptionLabels,
    type BusinessIterationMode,
    type BusinessLineCascaderOption,
    type ParentBusiness,
} from '@/api/parentBusinessApi';
import { SidebarBusinessLineSelect } from '@/components/SidebarBusinessLineSelect';
import { SidebarBusinessLineMultiCascader } from '@/components/SidebarBusinessLineMultiCascader';
import {
    getRequirementParticipantRoleLabel,
    isRequirementParticipantRoleRemovable,
} from '@/constants/roleConfig';
import type { Priority } from '@/types/requirementWorkflow';
import { ParticipantRoleRemoveButton } from '@/components/properties/ParticipantRoleRemoveButton';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from '@/views/requirement-lifecycle/requirementDetailEditSession';
import { ActualProposerField } from '@/views/requirement-lifecycle/ActualProposerField';
import {
    SIDEBAR_FIELD_LEADING_CLASS,
    SIDEBAR_FIELD_TAG_CLASS,
    SIDEBAR_FIELD_VALUE_TEXT_CLASS,
    SIDEBAR_ROW_OUTER_CLASS,
    SIDEBAR_SELECT_OPTION_CLASS,
    SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
    SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
    SidebarFieldEditor,
    SidebarFieldSelectSlot,
    SidebarFieldTrigger,
    sidebarFieldValueTextClass,
    sidebarRowInnerClass,
} from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';
import {
    CreateRequirementPriorityIcon,
} from './createRequirementSidebarIcons';


export const REQUIREMENT_CREATE_SIDEBAR_Z_INDEX = 1300;
const PRIORITY_OPTIONS: Array<{ value: Priority; label: string }> = [
    { value: 'P0', label: '紧急 P0' },
    { value: 'P1', label: '高 P1' },
    { value: 'P2', label: '中 P2' },
    { value: 'P3', label: '低 P3' },
];
const TRANSLATION_INVOLVEMENT_OPTIONS = [
    { value: 'false', label: '不涉及翻译' },
    { value: 'true', label: '涉及翻译' },
];
const BUSINESS_ITERATION_MODE_LABELS: Record<BusinessIterationMode, string> = {
    none: '不启用迭代',
    week: '单周迭代',
    biweek: '双周迭代',
};
const SIDEBAR_BUSINESS_DROPDOWN_POSITION = 'bottom-end' as const;
const SIDEBAR_SELECT_OPTION_HEIGHT = 32;
const SIDEBAR_SELECT_SEARCH_HEIGHT = SIDEBAR_SELECT_OPTION_HEIGHT;
const SIDEBAR_BUSINESS_CASCADER_OVERLAY_CLASS =
    'h-full w-full [&_[class*="gui_select"]]:!h-full [&_[data-testid$="-value"]]:!hidden [&_input]:!h-[30px] [&_input]:!min-h-[30px] [&_input]:!rounded-full [&_input]:!border-0 [&_input]:!bg-transparent [&_input]:!text-transparent';
const SIDEBAR_BUSINESS_MULTI_CASCADER_OVERLAY_CLASS = [
    'h-full w-full',
    '[--gui-multiSelect-active-bg:transparent]',
    '[--gui-multiSelect-bg:transparent]',
    '[--gui-multiSelect-border-c:transparent]',
    '[--gui-multiSelect-border-w:0px]',
    '[--gui-multiSelect-fz:14px]',
    '[--gui-multiSelect-h:30px]',
    '[--gui-multiSelect-hover-bg:transparent]',
    '[--gui-multiSelect-input-py:0px]',
    '[--gui-multiSelect-pressed-bg:transparent]',
    '[--gui-multiSelect-r:999px]',
    '[&_.gui-multiSelect-pill]:!hidden',
    '[&_input]:!h-[30px]',
    '[&_input]:!min-h-[30px]',
    '[&_input]:!rounded-full',
    '[&_input]:!border-0',
    '[&_input]:!bg-transparent',
    '[&_input]:!text-transparent',
    '[&_input]:!caret-transparent',
].join(' ');
const CREATE_SIDEBAR_INNER_PX = '!px-2';
const HIDDEN_FORM_ITEM_CLASS = '!mb-0 w-full [&_.ant-form-item-row]:!w-full [&_.ant-form-item-control]:!w-full [&_.ant-form-item-control-input]:!w-full [&_.ant-form-item-control-input]:!min-h-[28px] [&_.ant-form-item-control-input-content]:!w-full [&_.ant-form-item-label]:!hidden';
const FORM_ITEM_ERROR_CLASS = HIDDEN_FORM_ITEM_CLASS;

export interface CreateRequirementUserOption {
    value: string;
    label: string;
    avatarUrl?: string;
}

export type { PropertyIterationOption as CreateRequirementIterationOption } from '@/components/properties/IterationEditableField';
import type { PropertyIterationOption as CreateRequirementIterationOption } from '@/components/properties/IterationEditableField';

import { RequirementSitesSidebarField } from '@/views/requirement-lifecycle/RequirementSitesSidebarField';
import { RegionalRequirementFields } from '@/views/requirement-lifecycle/RegionalRequirementFields';
import type { RegionalRequirementInfo } from '@/types/requirementWorkflow';

export interface CreateRequirementSidebarProps {
    regional?: boolean;
    onChooseTemplate?: (id: string, apply?: (id: string) => void) => void;
    showSpaceSelector?: boolean;
    spaceOptions: Array<{ value: string; label: string }>;
    isSpacesLoading?: boolean;
    businessLines: ParentBusiness[];
    businessLineOptions: BusinessLineCascaderOption[];
    businessLoading?: boolean;
    businessDisabled?: boolean;
    businessError?: boolean;
    onRetryBusiness?: () => void;
    selectedIterationMode?: BusinessIterationMode;
    shouldSelectIteration?: boolean;
    iterationOptions: CreateRequirementIterationOption[];
    isIterationsLoading?: boolean;
    isIterationsError?: boolean;
    onRetryIterations?: () => void;
    projectOptions: Array<{ value: string; label: string }>;
    isProjectsLoading?: boolean;
    isProjectsError?: boolean;
    onRetryProjects?: () => void;
    isProjectSelectionBlocked?: boolean;
    participantRoles: Array<{ role: string; required: boolean }>;
    memberOptions: CreateRequirementUserOption[];
    participantSelectLoading?: boolean;
    participantSelectError?: boolean;
    onRetryParticipants?: () => void;
    addableRoleOptions: Array<{ value: string; label: string }>;
    isRolesLoading?: boolean;
    isRolesError?: boolean;
    templateOptions: Array<{ value: string; label: string }>;
    isTemplatesLoading?: boolean;
    isTemplatesError?: boolean;
    onRetryTemplates?: () => void;
    onParticipantSearch: (keyword: string) => void;
    onAddParticipantRole: (roleKey: string) => void;
    onRemoveParticipantRole: (roleKey: string) => void;
    relatedRequirementField?: ReactNode;
}

export function SidebarGroup({ title, children }: { title: string; children: ReactNode }) {
    return (
        <section className="flex w-full max-w-full flex-col items-stretch justify-center gap-2">
            <div className="flex h-[17px] items-center self-start px-0 text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                {title}
            </div>
            <div className="flex w-full flex-col items-stretch gap-1">{children}</div>
        </section>
    );
}

const SidebarSelectNothingFound = PropertyMenuFeedback;

function BusinessLabel({ children }: { children: ReactNode }) {
    return (
        <span data-sidebar-field-tag="" className={SIDEBAR_FIELD_TAG_CLASS}>
            {children}
        </span>
    );
}

function BusinessLineDisplayPill({ label, value, full = false }: { label: string; value: string; full?: boolean }) {
    const lead = label === '主导';
    const layout = full ? 'requirement-multi-tag-full whitespace-normal break-words' : 'min-w-0 !max-w-[120px] truncate';
    return (
        <PropertyTag variant={lead ? 'mono' : 'category'} tone={lead ? 'brand' : 'slate'}
            className={`requirement-multi-tag ${lead ? 'requirement-business-tag' : ''} ${layout}`}>
            {full ? value : value.split('/').map(part => part.trim()).filter(Boolean).pop()}
        </PropertyTag>
    );
}

function BusinessLinePillOverflow({ label, items, onEdit, previewDisabled = false }: { label: string; items: string[]; onEdit?: () => void; previewDisabled?: boolean }) {
    return <RequirementMultiValueCell compact preview tone="neutral" label={`${label}业务线`} previewDisabled={previewDisabled} onValueClick={onEdit}
        values={items.map((path, index) => ({ id: `${index}:${path}`, label: path }))}
        renderTag={(value, full) => <BusinessLineDisplayPill key={value.id} label={label} value={value.label} full={full} />} />;
}

export function RequiredPropertyLabel({ children }: { children: ReactNode }) {
    return <RequiredFieldLabel>{children}</RequiredFieldLabel>;
}

export function PrioritySidebarField({
    value,
    onChange,
    fieldLabel,
    rowLabel,
}: {
    fieldLabel?: string;
    rowLabel?: ReactNode;
    value?: Priority;
    onChange?: (priority: Priority) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    useRequirementDetailEditReset(() => setEditing(false));
    const priority = (value ?? 'P2') as Priority;
    const label = PRIORITY_OPTIONS.find((option) => option.value === priority)?.label ?? '中 P2';

    if (editing) {
        return (
            <SidebarFieldEditor onCancel={() => setEditing(false)} label={rowLabel} innerClassName={CREATE_SIDEBAR_INNER_PX}>
                {fieldLabel && <span className={`${SIDEBAR_FIELD_TAG_CLASS} shrink-0`}>{fieldLabel}</span>}
                <SidebarFieldSelectSlot
                    leading={(
                        <span className={SIDEBAR_FIELD_LEADING_CLASS}>
                            <CreateRequirementPriorityIcon priority={priority} />
                        </span>
                    )}
                    label={label}
                >
                    <PropertySelect
                        menuKind="enum"
                        value={priority}
                        data={PRIORITY_OPTIONS}
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                        renderOption={({ option, checked }) => {
                            const optionValue = typeof option === 'string' ? option : option.value;
                            const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                            return (
                                <PropertySelectOption checked={checked}>
                                    <CreateRequirementPriorityIcon priority={optionValue as Priority} />
                                    <CascaderOptionLabel text={optionLabel}>{optionLabel}</CascaderOptionLabel>
                                </PropertySelectOption>
                            );
                        }}
                        onChange={(nextValue: string | null) => {
                            const nextPriority = nextValue as Priority | null;
                            if (nextPriority && nextPriority !== priority) onChange?.(nextPriority);
                            setEditing(false);
                        }}
                        onDropdownClose={() => setEditing(false)}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef} label={rowLabel} innerClassName={CREATE_SIDEBAR_INNER_PX} onClick={() => { notifyRequirementDetailEditStart(); setEditing(true); }} aria-label="选择优先级">
            {fieldLabel && <span className={`${SIDEBAR_FIELD_TAG_CLASS} shrink-0`}>{fieldLabel}</span>}
            <span className={SIDEBAR_FIELD_LEADING_CLASS}>
                <CreateRequirementPriorityIcon priority={priority} />
            </span>
            <span className={SIDEBAR_FIELD_VALUE_TEXT_CLASS}>{label}</span>
        </SidebarFieldTrigger>
    );
}

function TranslationInvolvementSidebarField({
    value,
    onChange,
}: {
    value?: string;
    onChange?: (value: string) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    useRequirementDetailEditReset(() => setEditing(false));
    const currentValue = value === 'true' ? 'true' : 'false';
    const label = currentValue === 'true' ? '涉及翻译' : '不涉及翻译';

    if (editing) {
        return (
            <SidebarFieldEditor onCancel={() => setEditing(false)} label="翻译" innerClassName={CREATE_SIDEBAR_INNER_PX}>
                <SidebarFieldSelectSlot
                    leading={(
                        <span className={SIDEBAR_FIELD_LEADING_CLASS}>
                            <PropertyLanguageIcon involved={currentValue === 'true'} />
                        </span>
                    )}
                    label={label}
                >
                    <PropertySelect
                        menuKind="enum"
                        value={currentValue}
                        data={TRANSLATION_INVOLVEMENT_OPTIONS}
                        renderOption={({ option, checked }) => (
                            <PropertySelectOption checked={checked}>
                                <PropertyLanguageIcon involved={(typeof option === 'string' ? option : option.value) === 'true'} />
                                <span>{typeof option === 'string' ? option : option.label}</span>
                            </PropertySelectOption>
                        )}
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                        onChange={(nextValue: string | null) => {
                            if (nextValue && nextValue !== currentValue) onChange?.(nextValue);
                            setEditing(false);
                        }}
                        onDropdownClose={() => setEditing(false)}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef}
            label="翻译"
            innerClassName={CREATE_SIDEBAR_INNER_PX}
            onClick={() => { notifyRequirementDetailEditStart(); setEditing(true); }}
            aria-label="选择是否涉及翻译"
        >
            <span className={SIDEBAR_FIELD_LEADING_CLASS}>
                <PropertyLanguageIcon involved={currentValue === 'true'} />
            </span>
            <span className={SIDEBAR_FIELD_VALUE_TEXT_CLASS}>{label}</span>
        </SidebarFieldTrigger>
    );
}

function TemplateSidebarField({
    value,
    options,
    loading,
    disabled,
    error,
    onRetry,
    onChange,
    onChoose,
}: {
    value?: string;
    onChoose?: CreateRequirementSidebarProps['onChooseTemplate'];
    options: Array<{ value: string; label: string }>;
    loading?: boolean;
    disabled?: boolean;
    error?: boolean;
    onRetry?: () => void;
    onChange?: (templateId: string) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    useRequirementDetailEditReset(() => setEditing(false));
    const [search, setSearch] = useState('');
    const selected = options.find((option) => option.value === value);
    const label = selected?.label || (loading ? '正在加载模板…' : '选择需求类型');

    if (editing) {
        return (
            <SidebarFieldEditor onCancel={() => setEditing(false)} label={<RequiredPropertyLabel>类型</RequiredPropertyLabel>} innerClassName={CREATE_SIDEBAR_INNER_PX}>
                <SidebarFieldSelectSlot
                    leading={(
                        <span className={SIDEBAR_FIELD_LEADING_CLASS}>
                            <RequirementTypeIcon name={selected?.label} />
                        </span>
                    )}
                    label={label}
                    labelClassName={sidebarFieldValueTextClass(!selected)}
                >
                    <PropertySelect
                        menuKind="standard"
                        value={value || null}
                        data={error ? [] : options.filter(option => option.label.toLowerCase().includes(search.trim().toLowerCase()))}
                        loading={loading}
                        disabled={disabled}
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                        search={options.length > 6 ? { value: search, onChange: setSearch, placeholder: "搜索需求类型" } : undefined}
                        renderOption={({ option, checked }) => {
                            const name = typeof option === 'string' ? option : option.label ?? option.value;
                            return <PropertySelectOption checked={checked}><span className="flex min-w-0 items-center gap-2"><RequirementTypeIcon name={name} /><CascaderOptionLabel text={name}>{name}</CascaderOptionLabel></span></PropertySelectOption>;
                        }}
                        nothingFound={<SidebarSelectNothingFound loading={loading} error={error} onRetry={onRetry} label={search ? '无匹配结果' : '暂无可用模板'} />}
                        onChange={(nextValue: string | null) => {
                            if (nextValue) {
                                if (onChoose) onChoose(nextValue, onChange);
                                else onChange?.(nextValue);
                            }
                            setEditing(false);
                        }}
                        onDropdownClose={() => setEditing(false)}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef} readOnly={disabled}
            label={<RequiredPropertyLabel>类型</RequiredPropertyLabel>}
            innerClassName={CREATE_SIDEBAR_INNER_PX}
            onClick={() => {
                if (disabled) return;
                notifyRequirementDetailEditStart();
                setSearch('');
                setEditing(true);
            }}
            aria-label="选择需求类型"
        >
            <span className={SIDEBAR_FIELD_LEADING_CLASS}>
                <RequirementTypeIcon name={selected?.label} />
            </span>
            <span className={sidebarFieldValueTextClass(!selected)}>
                {label}
            </span>
        </SidebarFieldTrigger>
    );
}

function SpaceSelectField({
    value,
    options,
    loading,
    onChange,
}: {
    value?: string;
    options: Array<{ value: string; label: string }>;
    loading?: boolean;
    onChange?: (value: string) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    useRequirementDetailEditReset(() => setEditing(false));
    const displayValue = options.find((option) => option.value === value)?.label || '选择空间';
    if (editing) {
        return (
            <SidebarFieldEditor label={<RequiredPropertyLabel>所属空间</RequiredPropertyLabel>} onCancel={() => setEditing(false)} innerClassName={CREATE_SIDEBAR_INNER_PX}>
                <SidebarFieldSelectSlot
                    leading={null}
                    label={displayValue}
                    labelClassName={sidebarFieldValueTextClass(!value)}
                >
                    <PropertySelect
                        menuKind="enum"
                        value={value || null}
                        data={options}
                        loading={loading}
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                        nothingFound={<SidebarSelectNothingFound loading={loading} label="暂无可用空间" />}
                        onChange={(nextValue: string | null) => {
                            if (nextValue) onChange?.(nextValue);
                            setEditing(false);
                        }}
                        onDropdownClose={() => setEditing(false)}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }
    return (
        <SidebarFieldTrigger label={<RequiredPropertyLabel>所属空间</RequiredPropertyLabel>} buttonRef={triggerRef} innerClassName={CREATE_SIDEBAR_INNER_PX} onClick={() => { notifyRequirementDetailEditStart(); setEditing(true); }} aria-label="选择空间">
            <span className={sidebarFieldValueTextClass(!value)}>{displayValue}</span>
        </SidebarFieldTrigger>
    );
}

export function BusinessLineEditableRow({
    label,
    rowLabel,
    value,
    displayValue,
    displayItems,
    muted,
    options,
    loading,
    disabled,
    multiple,
    allowClear = false,
    placeholder,
    onChange,
}: {
    label: string;
    rowLabel?: ReactNode;
    value?: string | string[];
    displayValue: string;
    displayItems?: string[];
    muted?: boolean;
    options: BusinessLineCascaderOption[];
    loading?: boolean;
    disabled?: boolean;
    multiple?: boolean;
    allowClear?: boolean;
    placeholder: string;
    onChange?: (value?: string | string[]) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [multiDraft, setMultiDraft] = useState<string[]>(() => (Array.isArray(value) ? value : []));
    const multiDraftRef = useRef<string[]>(Array.isArray(value) ? value : []);
    const rowRef = useRef<HTMLDivElement>(null);
    const multiCommitRef = useRef(false);
    const canClear = allowClear && !multiple && Boolean(value) && !disabled;
    const clearSelection = () => {
        if (canClear) onChange?.(undefined);
        setEditing(false);
    };

    useEffect(() => {
        if (!editing && multiple) {
            const nextValue = Array.isArray(value) ? value : [];
            multiDraftRef.current = nextValue;
            setMultiDraft(nextValue);
        }
    }, [editing, multiple, value]);

    const dismissEditing = () => {
        if (multiCommitRef.current || !editing) return;
        multiCommitRef.current = true;
        if (multiple && !disabled) {
            const current = Array.isArray(value) ? value : [];
            const next = multiDraftRef.current;
            if (next.length !== current.length || next.some(id => !current.includes(id))) {
                onChange?.(next);
                rememberCurrentBusinessLines(next.filter(id => !current.includes(id)).reverse());
            }
        }
        setEditing(false);
    };
    useRequirementDetailEditReset(() => { if (editing) dismissEditing(); });

    useSidebarFieldPointerDismiss({
        editing,
        containerRef: rowRef,
        onClear: clearSelection,
        onDismiss: dismissEditing,
    });

    const startEdit = () => {
                if (disabled) return;
                notifyRequirementDetailEditStart();
                multiCommitRef.current = false;
                const nextValue = Array.isArray(value) ? value : [];
                multiDraftRef.current = nextValue;
                setMultiDraft(nextValue);
                setEditing(true);
    };

    if (editing) {
        return (
            <SidebarFieldEditor onCancel={dismissEditing} label={rowLabel} ref={rowRef} withClear={canClear} innerClassName={CREATE_SIDEBAR_INNER_PX}>
                <SidebarFieldSelectSlot
                    leading={rowLabel ? null : <BusinessLabel>{label}</BusinessLabel>}
                    label={!multiple ? (displayValue || placeholder) : undefined}
                    labelClassName={!multiple ? sidebarFieldValueTextClass(muted && !displayValue) : undefined}
                    hideMirror={multiple}
                    overlayFullBleed={!canClear}
                >
                    {multiple ? (
                        <SidebarBusinessLineMultiCascader
                            value={multiDraft}
                            options={options}
                            loading={loading}
                            disabled={disabled}
                            placeholder={placeholder}
                            allowClear
                            size="small"
                            defaultDropdownOpened
                            searchable
                            searchPlaceholder="搜索业务线"
                            dropdownPosition={SIDEBAR_BUSINESS_DROPDOWN_POSITION}
                            className={SIDEBAR_BUSINESS_MULTI_CASCADER_OVERLAY_CLASS}
                            searchInputHeight={SIDEBAR_SELECT_SEARCH_HEIGHT}
                            withinPortal
                            zIndex={REQUIREMENT_CREATE_SIDEBAR_Z_INDEX}
                            targetComponent={({ onClick, dropdownOpened }) => (
                                <button
                                    type="button"
                                    className="flex h-full w-full min-w-0 cursor-pointer items-center gap-1 rounded-full border-0 bg-transparent px-2 text-left"
                                    aria-expanded={Boolean(dropdownOpened)}
                                    aria-label={`选择${label}业务线`}
                                    onClick={onClick}
                                >
                                    {rowLabel ? null : <BusinessLabel>{label}</BusinessLabel>}
                                    {resolveBusinessLineOptionLabels(options, multiDraft).length > 0 ? (
                                        <BusinessLinePillOverflow label={label} items={resolveBusinessLineOptionLabels(options, multiDraft)} previewDisabled onEdit={() => undefined} />
                                    ) : (
                                        <span className={sidebarFieldValueTextClass(true)}>{placeholder}</span>
                                    )}
                                </button>
                            )}
                            onChange={(nextValue) => {
                                const nextDraft = nextValue ?? [];
                                multiDraftRef.current = nextDraft;
                                setMultiDraft(nextDraft);
                            }}
                            onDropdownClose={dismissEditing}
                        />
                    ) : (
                        <SidebarBusinessLineSelect appearance="mirror"
                            value={typeof value === 'string' ? value : undefined}
                            options={options}
                            loading={loading}
                            disabled={disabled}
                            placeholder={placeholder}
                            allowClear={false}
                            size="sm"
                            defaultOpened
                            searchable
                            searchPlaceholder="搜索业务线"
                            searchInputHeight={SIDEBAR_SELECT_SEARCH_HEIGHT}
                            position={SIDEBAR_BUSINESS_DROPDOWN_POSITION}
                            className={SIDEBAR_BUSINESS_CASCADER_OVERLAY_CLASS}
                            renderValue={() => null}
                            selectProps={{
                                rightSection: <span aria-hidden />,
                                classNames: { input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS },
                            }}
                            withinPortal
                            zIndex={REQUIREMENT_CREATE_SIDEBAR_Z_INDEX}
                            onChange={(nextValue) => {
                                onChange?.(nextValue);
                                setEditing(false);
                            }}
                            onDropdownClose={() => setEditing(false)}
                        />
                    )}
                </SidebarFieldSelectSlot>
                {canClear && <SidebarFieldClearButton ariaLabel={`清除${label}业务线`} onClear={clearSelection} />}
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef} readOnly={disabled} hint={!multiple && !muted ? displayValue : undefined}
            label={rowLabel}
            innerClassName={CREATE_SIDEBAR_INNER_PX}
            onClick={startEdit}
            aria-label={`选择${label}业务线`}
        >
            {rowLabel ? null : <BusinessLabel>{label}</BusinessLabel>}
            {multiple && displayItems?.length ? (
                <BusinessLinePillOverflow label={label} items={displayItems} onEdit={startEdit} />
            ) : (
                <span className={sidebarFieldValueTextClass(muted)}>
                    {muted ? <PropertyEmptyValue field={`${label}业务线`} /> : <BusinessLineDisplayPill label={label} value={displayValue} />}
                </span>
            )}
        </SidebarFieldTrigger>
    );
}

function ProjectEditableField({
    value,
    displayValue,
    muted,
    options,
    loading,
    disabled,
    required = true,
    onChange,
}: {
    value?: string;
    displayValue: string;
    muted?: boolean;
    options: Array<{ value: string; label: string }>;
    loading?: boolean;
    disabled?: boolean;
    required?: boolean;
    onChange?: (projectId?: string) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const editorRef = useRef<HTMLDivElement>(null);
    useRequirementDetailEditReset(() => setEditing(false));
    const [searchValue, setSearchValue] = useState('');
    const label = required ? <RequiredPropertyLabel>所属项目</RequiredPropertyLabel> : '所属项目';
    const canClear = !required && Boolean(value) && !disabled;
    const closeEditor = () => {
        setSearchValue('');
        setEditing(false);
    };
    const clearSelection = () => {
        onChange?.(undefined);
        closeEditor();
    };
    useSidebarFieldPointerDismiss({ editing: editing && canClear, containerRef: editorRef, onClear: clearSelection, onDismiss: closeEditor });
    const displayedOptions = useMemo(() => {
        const keyword = searchValue.trim().toLowerCase();
        if (!keyword) return options;
        return options.filter((option) => option.label.toLowerCase().includes(keyword));
    }, [options, searchValue]);

    if (editing) {
        return (
            <SidebarFieldEditor label={label} ref={editorRef} onCancel={closeEditor} withClear={canClear} innerClassName={CREATE_SIDEBAR_INNER_PX}>
                <SidebarFieldSelectSlot
                    leading={null}
                    label={value ? <PropertyTag variant="mono" tone="brand" className="requirement-multi-tag requirement-business-tag" ><span title={displayValue}>{displayValue}</span></PropertyTag> : displayValue}
                    labelClassName={sidebarFieldValueTextClass(muted)}
                >
                    <PropertySelect
                        menuKind="project"
                        value={value || null}
                        data={displayedOptions}
                        loading={loading}
                        disabled={disabled}
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                        search={{ value: searchValue, onChange: setSearchValue, placeholder: "搜索项目" }}
                        renderOption={({ option, checked }) => {
                            const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                            return (
                                <PropertySelectOption checked={checked}><CascaderOptionLabel lines={2} text={optionLabel}>{optionLabel}</CascaderOptionLabel></PropertySelectOption>
                            );
                        }}
                        nothingFound={<SidebarSelectNothingFound loading={loading} label="无匹配结果" />}
                        onChange={(projectId: string | null) => {
                            if (projectId) onChange?.(projectId);
                            setEditing(false);
                        }}
                        onDropdownClose={closeEditor}
                    />
                </SidebarFieldSelectSlot>
                {canClear && <SidebarFieldClearButton ariaLabel="清除所属项目" onClear={clearSelection} />}
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger label={label} buttonRef={triggerRef} readOnly={disabled}
            innerClassName={CREATE_SIDEBAR_INNER_PX}
            onClick={() => {
                if (disabled) return;
                setSearchValue('');
                notifyRequirementDetailEditStart();
                setEditing(true);
            }}
            aria-label="选择项目"
        >
            <span className={sidebarFieldValueTextClass(muted)}>
                {value ? <PropertyTag variant="mono" tone="brand" className="requirement-multi-tag requirement-business-tag" ><span title={displayValue}>{displayValue}</span></PropertyTag> : displayValue}
            </span>
        </SidebarFieldTrigger>
    );
}

function ParticipantAvatarStack({
    users,
    maxVisible = 4,
    compact = false,
}: {
    users: Array<{ userId: string; label: string; avatarUrl?: string }>;
    maxVisible?: number;
    compact?: boolean;
}) {
    const visibleUsers = users.slice(0, maxVisible);
    const hiddenCount = Math.max(0, users.length - visibleUsers.length);
    return (
        <span className="inline-flex min-w-0 items-center">
            {visibleUsers.map((user, index) => (
                <GateAvatar
                    key={user.userId}
                    size={compact ? 16 : 20}
                    src={user.avatarUrl || null}
                    name={user.label}
                    rounded
                    autoContrast
                    className={`${index > 0 ? (compact ? '!-ml-1' : '!-ml-1.5') : ''} shrink-0 !border !border-solid !border-[var(--color-bg-primary,#fff)]`}
                >
                    {!user.avatarUrl && user.label.slice(0, 1)}
                </GateAvatar>
            ))}
            {hiddenCount > 0 ? (
                <span className={`${compact ? '-ml-1 h-4 min-w-4' : '-ml-1.5 h-5 min-w-5'} inline-flex shrink-0 items-center justify-center rounded-full border border-solid border-[var(--color-bg-primary,#fff)] bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1 text-[11px] font-medium leading-5 text-[var(--color-icon-icon-secondary,#484b51)]`}>
                    +{hiddenCount}
                </span>
            ) : null}
        </span>
    );
}

function ParticipantUserContent({
    users,
    compact, label,
}: {
    compact?: boolean;
    label: string;
    users: Array<{ userId: string; label: string; avatarUrl?: string }>;
}) {
    return users.length > 0
        ? <ParticipantAvatarStack users={users} compact={compact} />
        : (
            <PropertyEmptyValue field={label.endsWith('人') ? label : `${label}参与人`} />
        );
}

function ParticipantRoleChip({
    roleKey,
    onDelete,
    hideLabel,
}: {
    roleKey: string;
    hideLabel?: boolean;
    onDelete?: () => void;
}) {
    if (hideLabel && !onDelete) return null;
    return (
        <span
            data-sidebar-field-tag=""
            className={`${SIDEBAR_FIELD_TAG_CLASS} ml-auto inline-flex h-5 shrink-0 items-center gap-1 leading-5`}
        >
            {hideLabel ? null : <span>{getRequirementParticipantRoleLabel(roleKey)}</span>}
            {onDelete ? (
                <ParticipantRoleRemoveButton
                    roleLabel={getRequirementParticipantRoleLabel(roleKey)}
                    onRemove={onDelete}
                />
            ) : null}
        </span>
    );
}

const PARTICIPANT_MULTI_SELECT_HIDDEN_INPUT_CLASS =
    '[&_input]:!h-6 [&_input]:!min-h-6 [&_input]:!border-0 [&_input]:!bg-transparent [&_input]:!text-transparent [&_input]:!caret-transparent [&_input]:!shadow-none [&_input+div]:!invisible';

export function ParticipantRoleRow({
    roleKey,
    required = false,
    detailLayout = false,
    multiple = true,
    selectedIds = [],
    options,
    loading,
    error,
    onRetry,
    onSelectedIdsChange,
    onSearch,
    onDelete,
}: {
    roleKey: string;
    required?: boolean;
    detailLayout?: boolean;
    multiple?: boolean;
    selectedIds?: string[];
    options: CreateRequirementUserOption[];
    loading?: boolean;
    error?: boolean;
    onRetry?: () => void;
    onSelectedIdsChange?: (userIds: string[]) => void;
    onSearch: (keyword: string) => void;
    onDelete?: () => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [dropdownOpened, setDropdownOpened] = useState(false);
    const [draft, setDraft] = useState<string[]>([]);
    const draftRef = useRef<string[]>([]);
    const editingRef = useRef(false);
    const activeIds = editing && multiple ? draft : selectedIds;
    const optionCache = useRef(new Map(options.map(option => [option.value, option])));
    useEffect(() => { options.forEach(option => optionCache.current.set(option.value, option)); }, [options]);
    const cancel = () => { editingRef.current = false; onSearch(''); setSearching(false); setDropdownOpened(false); setEditing(false); };
    const dismiss = () => {
        if (!editingRef.current) return;
        editingRef.current = false;
        const next = draftRef.current;
        if (multiple && (next.length !== selectedIds.length || next.some(id => !selectedIds.includes(id)))) {
            rememberPicks(next.filter(id => !selectedIds.includes(id)), next.flatMap(id => { const user = resolveUser(id); return user ? [user] : []; }));
            onSelectedIdsChange?.(next);
        }
        cancel();
    };
    useRequirementDetailEditReset(dismiss);
    const [searching, setSearching] = useState(false);
    const { orderOptions, rememberPicks, recentOptions } = useUserPickerOrder();
    const fieldFeedback = useFormFieldFeedback();
    // 下拉会补入「最近选过」但不在当前页的人员，名称和头像也要能从这里取到；只有 ID 的占位项排在有名称的后面
    const resolveUser = (userId: string): CreateRequirementUserOption | undefined => {
        const candidates = [options.find((option) => option.value === userId), optionCache.current.get(userId), recentOptions.find((option) => option.value === userId)];
        return candidates.find((option) => option?.label && option.label !== option.value) ?? candidates.find(Boolean);
    };
    const selectedUsers = activeIds.map((userId) => {
        const matched = resolveUser(userId);
        return {
            userId,
            label: matched?.label ?? '成员信息暂不可用',
            avatarUrl: matched?.avatarUrl,
        };
    });
    const selectOptions = orderOptions(
        [...options, ...selectedUsers.map((user) => ({ value: user.userId, label: user.label, avatarUrl: user.avatarUrl }))],
        { selectedIds: activeIds, searching },
    ).map((option) => ({ value: option.value, label: option.label }));
    const roleChip = <ParticipantRoleChip roleKey={roleKey} onDelete={onDelete} hideLabel={detailLayout} />;

    const roleLabel = detailLayout ? <span className="flex w-[72px] shrink-0 items-center property-label">{required ? <RequiredPropertyLabel>{getRequirementParticipantRoleLabel(roleKey)}</RequiredPropertyLabel> : getRequirementParticipantRoleLabel(roleKey)}</span> : null;

    const pickerProps = {
        size: 'xs', h: 30, data: error ? [] : selectOptions,
        withSearchBox: true, triggerSearchBoxFocus: true, searchPlaceholder: '搜索成员',
        nothingFound: <PropertyMenuFeedback loading={loading} error={error} onRetry={onRetry} label={searching ? '无匹配结果' : '暂无可选成员'} />,
        dropdownOpened, withinPortal: true, zIndex: REQUIREMENT_CREATE_SIDEBAR_Z_INDEX,
        maxDropdownHeight: 260, loading, searchBoxLoading: loading, placeholder: '',
        // gate-ui MultiSelect 不消费 classNames.input，多选需在根节点上隐藏内部 input 及其已选文案，否则编辑态会露出灰底描边框并与左侧头像重影
        className: multiple ? `h-full w-full ${PARTICIPANT_MULTI_SELECT_HIDDEN_INPUT_CLASS}` : 'h-full w-full', noDefaultIcon: true, noDefaultCheckIcon: true,
        classNames: { dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS, input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS, section: '!hidden', option: SIDEBAR_SELECT_OPTION_CLASS },
        renderOption: ({ option }) => {
            const id = typeof option === 'string' ? option : option.value;
            const user = resolveUser(id);
            const label = user?.label ?? selectedUsers.find(item => item.userId === id)?.label ?? (typeof option === 'string' ? option : option.label ?? id);
            return <SidebarUserOptionRow avatarUrl={user?.avatarUrl} label={label} trailing={<GateCheckbox size={16} checked={activeIds.includes(id)} readOnly tabIndex={-1} className="pointer-events-none ml-auto shrink-0" />} />;
        },
        onSearchChange: (keyword: string) => { setSearching(keyword.trim().length > 0); onSearch(keyword); },
        onDropdownOpen: () => setDropdownOpened(true), onDropdownClose: dismiss,
    } satisfies Partial<ComponentProps<typeof SidebarUserSelect>>;

    if (editing) {
        return (
            <div className={SIDEBAR_ROW_OUTER_CLASS} onKeyDownCapture={(event) => {
                if (event.key !== 'Escape' || event.nativeEvent.isComposing || event.keyCode === 229) return;
                event.preventDefault(); event.stopPropagation();
                dismiss();
            }}>
                {roleLabel}
                <div
                    data-editing=""
                    data-form-field-value=""
                    className={sidebarRowInnerClass({
                        editing: true,
                        className: `group/sidebar-field relative min-w-0 flex-1 ${detailLayout ? '' : '!px-3'}`,
                    })}
                >
                    <div className="relative min-w-0 flex-1">
                        <div className="pointer-events-none relative z-[2] flex min-w-0 items-center overflow-hidden">
                            <ParticipantUserContent users={selectedUsers} compact={detailLayout} label={getRequirementParticipantRoleLabel(roleKey)} />
                            {!multiple && selectedUsers[0] && <span className={`${SIDEBAR_FIELD_VALUE_TEXT_CLASS} ml-1`}>{selectedUsers[0].label}</span>}
                        </div>
                        <div className="absolute inset-0 z-[1]">
                            {multiple ? (
                                <SidebarUserMultiSelect {...pickerProps} value={draft} onChange={next => { draftRef.current = next; setDraft(next); }} />
                            ) : (
                                <SidebarUserSelect {...pickerProps} value={selectedIds[0] ?? null} onChange={(id: string | null) => { if (id) onSelectedIdsChange?.([id]); cancel(); }} />
                            )}
                        </div>
                    </div>
                    {detailLayout ? null : roleChip}
                </div>
                {detailLayout ? roleChip : null}
            </div>
        );
    }

    return (
        <div className={SIDEBAR_ROW_OUTER_CLASS}>
            {roleLabel}
            <PropertyMembersPreview users={selectedUsers} disabled={!multiple}>
            <button
                ref={triggerRef}
                type="button"
                className="rounded-full cursor-pointer focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-secondary)] group/sidebar-field w-full min-w-0 flex-1 border-0 bg-transparent p-0 text-left"
                aria-label={`选择 ${getRequirementParticipantRoleLabel(roleKey)} 成员`}
                {...fieldFeedback}
                data-form-field-value=""
                onClick={() => {
                    notifyRequirementDetailEditStart();
                    draftRef.current = [...selectedIds];
                    setDraft([...selectedIds]);
                    editingRef.current = true;
                    setEditing(true);
                    setDropdownOpened(true);
                }}
            >
                <span className={sidebarRowInnerClass({ interactive: true, className: `min-w-0 flex-1 ${detailLayout ? '' : '!px-3'}` })}>
                    <span className="flex min-w-0 flex-1 items-center overflow-hidden">
                        <ParticipantUserContent users={selectedUsers} compact={detailLayout} label={getRequirementParticipantRoleLabel(roleKey)} />
                            {!multiple && selectedUsers[0] && <span className={`${SIDEBAR_FIELD_VALUE_TEXT_CLASS} ml-1`}>{selectedUsers[0].label}</span>}
                    </span>
                    {detailLayout ? null : roleChip}
                </span>
            </button>
            </PropertyMembersPreview>
            {detailLayout ? roleChip : null}
        </div>
    );
}

function AddParticipantRoleButton({
    options,
    disabled,
    onAdd,
}: {
    options: Array<{ value: string; label: string }>;
    disabled?: boolean;
    onAdd: (roleKey: string) => void;
}) {
    if (options.length === 0) return null;
    return (
        <div className="flex h-8 min-w-0 items-center px-2">
            <PopupMenu>
                <PopupMenu.Trigger>
                    <button
                        type="button"
                        className="flex size-6 items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[var(--color-text-text-primary,#070808)] transition-colors hover:bg-[var(--color-cmpt-button-soft-active,#DFE0E2)]"
                        aria-label="添加参与角色"
                        title="添加角色"
                        disabled={disabled}
                    >
                        <IconUserPlus size={14} stroke={1.5} aria-hidden />
                    </button>
                </PopupMenu.Trigger>
                <PopupMenu.Content
                    size="sm"
                    menu={options.map((role) => ({
                        key: role.value,
                        label: role.label,
                        onClick: () => onAdd(role.value),
                    }))}
                />
            </PopupMenu>
        </div>
    );
}


export function CreateRequirementSidebar({
    regional = false,
    onChooseTemplate,
    showSpaceSelector,
    spaceOptions,
    isSpacesLoading,
    businessLineOptions,
    businessLoading,
    businessDisabled,
    businessError,
    onRetryBusiness,
    selectedIterationMode,
    shouldSelectIteration,
    iterationOptions,
    isIterationsLoading,
    isIterationsError,
    onRetryIterations,
    projectOptions,
    isProjectsLoading,
    isProjectsError,
    onRetryProjects,
    isProjectSelectionBlocked,
    participantRoles,
    memberOptions,
    participantSelectLoading,
    participantSelectError,
    onRetryParticipants,
    addableRoleOptions,
    isRolesLoading,
    isRolesError,
    templateOptions,
    isTemplatesLoading,
    isTemplatesError,
    onRetryTemplates,
    onParticipantSearch,
    onAddParticipantRole,
    onRemoveParticipantRole,
    relatedRequirementField,
}: CreateRequirementSidebarProps) {
    const form = Form.useFormInstance();
    const selectedLeadBusinessId = Form.useWatch('leadBusinessId', form) as string | undefined;
    const selectedCollaborationBusinessIds = Form.useWatch('collaborationBusinessIds', form) as string[] | undefined;
    const selectedIterationId = Form.useWatch('iterationId', form) as string | undefined;
    const selectedProjectId = Form.useWatch('project', form) as string | undefined;
    const leadBusinessLabel = resolveBusinessLineOptionLabels(businessLineOptions, selectedLeadBusinessId ? [selectedLeadBusinessId] : [])[0];
    const collaborationLabels = resolveBusinessLineOptionLabels(businessLineOptions, selectedCollaborationBusinessIds ?? []);
    const selectedIterationLabel = iterationOptions.find((option) => option.value === selectedIterationId)?.label ?? '';
    const selectedProjectLabel = projectOptions.find((option) => option.value === selectedProjectId)?.label ?? '';
    const iterationPlaceholder = shouldSelectIteration
        ? `请选择${selectedIterationMode ? BUSINESS_ITERATION_MODE_LABELS[selectedIterationMode] : ''}`
        : selectedIterationMode
            ? BUSINESS_ITERATION_MODE_LABELS[selectedIterationMode]
            : '请先选择业务线';
    const iterationEmptyDisplay = !selectedLeadBusinessId ? '请先选择主导业务线' : selectedIterationMode === 'none' ? '当前业务线不启用迭代' : '当前业务线尚未配置迭代';

    const groupAttribution = (title: string, fields: ReactNode) => regional ? <SidebarGroup title={title}>{fields}</SidebarGroup> : fields;
    const attributionFields = <>
        {groupAttribution('业务线', <>
            {businessError && <PropertyMenuFeedback error onRetry={onRetryBusiness} />}
            <FeedbackFormItem sidebar name="leadBusinessId" rules={regional ? [] : [{ required: true, message: '请选择主导业务线' }]} className={FORM_ITEM_ERROR_CLASS}>
                <BusinessLineEditableRow
                    label="主导"
                    rowLabel={regional ? '主导业务线' : <RequiredPropertyLabel>主导业务线</RequiredPropertyLabel>}
                    displayValue={leadBusinessLabel || '选择业务线'}
                    muted={!leadBusinessLabel}
                    options={businessLineOptions}
                    loading={businessLoading}
                    disabled={businessDisabled}
                    allowClear={regional}
                    placeholder="选择业务线"
                />
            </FeedbackFormItem>
            <FeedbackFormItem sidebar
                name="collaborationBusinessIds"
                className={HIDDEN_FORM_ITEM_CLASS}
                getValueFromEvent={(nextValue) => Array.isArray(nextValue) ? nextValue : []}
            >
                <BusinessLineEditableRow
                    label="协作"
                    rowLabel="协作业务线"
                    displayValue={collaborationLabels.join('、') || '选择业务线'}
                    displayItems={collaborationLabels}
                    muted={collaborationLabels.length === 0}
                    options={businessLineOptions}
                    loading={businessLoading}
                    disabled={businessDisabled}
                    multiple
                    placeholder="选择业务线"
                />
            </FeedbackFormItem>
        </>)}
        {groupAttribution('迭代', <>
            <FeedbackFormItem sidebar name="iterationId" className={HIDDEN_FORM_ITEM_CLASS}>
                <IterationEditableField
                    value={selectedIterationId || ''}
                    displayValue={selectedIterationLabel}
                    emptyDisplay={iterationEmptyDisplay}
                    options={iterationOptions}
                    loading={isIterationsLoading}
                    disabled={!shouldSelectIteration}
                    error={isIterationsError}
                    onRetry={onRetryIterations}
                    iterationEnabled={shouldSelectIteration}
                    editable={Boolean(shouldSelectIteration)}
                    label="所属迭代"
                    placeholder={iterationPlaceholder}
                    onChange={(iterationId) => form.setFieldValue('iterationId', iterationId || undefined)}
                />
            </FeedbackFormItem>

            {isIterationsError && <PropertyMenuFeedback error onRetry={onRetryIterations} />}
        </>)}
        {groupAttribution('项目', <>
            <span className="text-xs text-[var(--app-text-muted)]">已结项、已取消、已终止或已删除的项目不可新增关联需求</span>
            <FeedbackFormItem sidebar name="project" rules={regional ? [] : [{ required: true, message: '请选择所属项目' }]} className={`${FORM_ITEM_ERROR_CLASS} requirement-create-project-field`}>
                <ProjectEditableField
                    value={selectedProjectId}
                    displayValue={selectedProjectLabel || '选择项目'}
                    muted={!selectedProjectLabel}
                    options={projectOptions}
                    loading={isProjectsLoading}
                    disabled={isProjectSelectionBlocked}
                    required={!regional}
                    onChange={(projectId) => form.setFieldValue('project', projectId)}
                />
            </FeedbackFormItem>
        </>)}
    </>;

    return (
        <aside
            className="requirement-create-sidebar box-border h-full min-h-0 w-[284px] shrink-0 overflow-x-hidden overflow-y-auto border-0 border-l [border-left-style:solid] [border-left-color:var(--color-line-border-subtle,var(--app-border))] p-4 [scrollbar-gutter:stable]"
            data-node-id="3928:308555"
        >
            <div className="flex flex-col items-start gap-6">
                <SidebarGroup title="属性">
                    {showSpaceSelector ? (
                        <FeedbackFormItem sidebar name="spaceId" rules={[{ required: true, message: '请选择所属空间' }]} className={FORM_ITEM_ERROR_CLASS}>
                            <SpaceSelectField options={spaceOptions} loading={isSpacesLoading} />
                        </FeedbackFormItem>
                    ) : null}
                    <FeedbackFormItem sidebar name="priority" rules={[{ required: true, message: '请选择优先级' }]} className={FORM_ITEM_ERROR_CLASS}>
                        <PrioritySidebarField rowLabel={<RequiredPropertyLabel>优先级</RequiredPropertyLabel>} />
                    </FeedbackFormItem>
                    <FeedbackFormItem sidebar name="templateId" rules={[{ required: true, message: '请选择需求类型' }]} className={FORM_ITEM_ERROR_CLASS}>
                        <TemplateSidebarField
                            options={templateOptions}
                            loading={isTemplatesLoading}
                            disabled={isTemplatesLoading}
                            error={isTemplatesError}
                            onRetry={onRetryTemplates}
                            onChoose={onChooseTemplate}
                        />
                    </FeedbackFormItem>
                    {isTemplatesError && <PropertyMenuFeedback error onRetry={onRetryTemplates} />}
                    {regional && <FeedbackFormItem sidebar name="infoReviewSites" trigger="onSave" className={HIDDEN_FORM_ITEM_CLASS}>
                        <RequirementSitesSidebarField regional onSave={() => {}} />
                    </FeedbackFormItem>}
                    <FeedbackFormItem sidebar name="requiresTranslation" className={HIDDEN_FORM_ITEM_CLASS}>
                        <TranslationInvolvementSidebarField />
                    </FeedbackFormItem>
                </SidebarGroup>
                {regional && <SidebarGroup title="分站信息">
                    <FeedbackFormItem sidebar name="regionalInfo" getValueFromEvent={(patch: RegionalRequirementInfo) => ({ ...form.getFieldValue('regionalInfo'), ...patch })} className={HIDDEN_FORM_ITEM_CLASS}>
                        <RegionalRequirementFields innerClassName={CREATE_SIDEBAR_INNER_PX} />
                    </FeedbackFormItem>
                </SidebarGroup>}
                {regional ? attributionFields : <SidebarGroup title="归属关联">{attributionFields}</SidebarGroup>}
                {isProjectsError && <PropertyMenuFeedback error onRetry={onRetryProjects} />}
                {relatedRequirementField ? <SidebarGroup title="关联需求">{relatedRequirementField}</SidebarGroup> : null}

                <section className="flex w-full max-w-full flex-col items-stretch gap-2">
                    <div className="flex h-[17px] items-center self-start px-0 text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                        参与人员
                    </div>
                    <div className="flex w-full flex-col items-stretch gap-1">
                        {participantRoles.map((participantRole) => (
                            <FeedbackFormItem sidebar
                                key={participantRole.role}
                                name={['participants', participantRole.role]}
                                valuePropName="selectedIds"
                                trigger="onSelectedIdsChange"
                                rules={!regional && participantRole.required ? [{
                                    required: true,
                                    type: 'array',
                                    min: 1,
                                    message: participantRole.role === 'PMO' ? '请选择PMO参与人' : `请选择 ${getRequirementParticipantRoleLabel(participantRole.role)} 参与人`,
                                }] : undefined}
                                className={participantRole.required ? FORM_ITEM_ERROR_CLASS : HIDDEN_FORM_ITEM_CLASS}
                            >
                                <ParticipantRoleRow
                                    detailLayout
                                    required={!regional && participantRole.required}
                                    roleKey={participantRole.role}
                                    options={memberOptions}
                                    loading={participantSelectLoading}
                                    error={participantSelectError}
                                    onRetry={onRetryParticipants}
                                    onSearch={onParticipantSearch}
                                    onDelete={isRequirementParticipantRoleRemovable(participantRole)
                                        ? () => onRemoveParticipantRole(participantRole.role)
                                        : undefined}
                                />
                            </FeedbackFormItem>
                        ))}
                        <AddParticipantRoleButton
                            options={addableRoleOptions}
                            disabled={isRolesLoading || isRolesError}
                            onAdd={onAddParticipantRole}
                        />
                    </div>
                </section>

                <SidebarGroup title="基础信息">
                    <FeedbackFormItem sidebar name="actualProposer" className={HIDDEN_FORM_ITEM_CLASS}>
                        <ActualProposerField label="实际提出人" innerClassName={CREATE_SIDEBAR_INNER_PX} />
                    </FeedbackFormItem>
                </SidebarGroup>
            </div>
        </aside>
    );
}
