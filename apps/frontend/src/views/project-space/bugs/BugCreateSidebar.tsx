import { createContext, useContext } from 'react';
import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
import { useMemo, useRef, useState, type ReactNode } from 'react';
import { Form } from 'antd';
import {
    Avatar as GateAvatar,
    Tooltip as GateTooltip,
} from '@gate/gate-ui';
import { SelectClearButton, SelectChevronIcon, SidebarUserOptionRow, SidebarUserMultiSelect, SidebarUserOptionCheck } from '@/ui';
import { PropertySelect as GateSelect, PropertyMultiSelect as GateMultiSelect } from '@/ui/PropertySelect';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { PropertyTag } from '@/ui/PropertyTag';
import { PROPERTY_VALUE_TEXT_CLASS, PROPERTY_MUTED_TEXT_CLASS, propertyPersonName, propertyMenuProps } from '@/ui/propertyPresentation';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import type { BugEnumsMap } from '@/api/bugApi';
import type { BusinessLineCascaderOption } from '@/api/parentBusinessApi';
import { resolveBusinessLineOptionSelection } from '@/api/parentBusinessApi';
import { SidebarBusinessLineSelect } from '@/components/SidebarBusinessLineSelect';
import { SidebarEditableField, SidebarSection } from '@/views/project-space/detail-sidebar';
import { RelatedRequirementsSidebarField, type RelatedRequirementSelectionItem } from '@/views/requirement-lifecycle/RelatedRequirementsSidebarField';
import type { BugReproducible, BugSeverity } from '@/types/bug';
import {
    BUG_PROPERTY_SELECT_PROPS,
    BugAssigneeAvatarStack,
    BugAutoSourceIcon,
    BugClientTypeIcon,
    BugDiscoveryMethodIcon,
    BugDiscoveryPhaseIcon,
    BugReproducibleFieldIcon,
    BugReproducibleIcon,
    BugSeverityIcon,
    BugTypeIcon,
    toEnumOptions,
} from './bugSidebarShared';

/**
 * 新建 BUG 右侧属性侧栏（REQ-4156）。
 * 行样式复用详情页 `SidebarEditableField`（标签 + 图标 + 值），值由 antd Form.Item 托管。
 */

export const BUG_CREATE_SIDEBAR_Z_INDEX = 1300;

const SIDEBAR_DROPDOWN_POSITION = 'bottom-end' as const;
const BUG_REQUIREMENT_SELECT_CLASS_NAMES = {};
const FeedbackRequiredMarks = createContext(false);

const FORM_ITEM_CLASS = '!mb-0 w-full [&_.ant-form-item-row]:!w-full [&_.ant-form-item-control]:!w-full [&_.ant-form-item-control-input]:!w-full [&_.ant-form-item-control-input-content]:!w-full [&_.ant-form-item-label]:!hidden [&_.ant-form-item-explain]:pl-20 [&_.ant-form-item-explain]:text-[11px]';
const LABEL_CLASS = 'w-[72px] shrink-0 property-label';

export const BUG_REPRODUCIBLE_OPTIONS: Array<{ value: BugReproducible; label: string }> = [
    { value: 'consistent', label: '必现' },
    { value: 'occasional', label: '偶现' },
];

type SelectOption = { value: string; label: string };

export interface BugCreateAssigneeOption {
    value: string;
    label: string;
    avatarUrl?: string;
}

export interface BugCreateSidebarProps {
    requiredMarks?: boolean;
    enums?: BugEnumsMap;
    businessOptions: BusinessLineCascaderOption[];
    requirementFixed: boolean;
    requirementSpaceId?: string;
    requirementSelection: RelatedRequirementSelectionItem[];
    onRequirementChange: (ids: string[]) => void;
    onRequirementItemsChange?: (items: RelatedRequirementSelectionItem[]) => void;
    assigneeOptions: BugCreateAssigneeOption[];
    assigneeLoading: boolean;
    onAssigneeSearch: (value: string) => void;
    creator?: { name: string; avatarUrl?: string } | null;
}

/** 单选属性行：value/onChange 由 Form.Item 注入。 */
function SidebarSelectRow({
    label,
    placeholder,
    icon,
    renderIcon,
    options,
    value,
    onChange,
    renderOptionIcon,
    clearable = false,
    clearLabel,
}: {
    label: string;
    placeholder: string;
    icon?: ReactNode;
    /** 按当前值渲染图标（如无值时置灰）；传了则优先于 icon */
    renderIcon?: (value?: string | null) => ReactNode;
    options: SelectOption[];
    value?: string | null;
    onChange?: (value?: string) => void;
    renderOptionIcon?: (value: string) => ReactNode;
    clearable?: boolean;
    clearLabel?: string;
}) {
    const required = useContext(FeedbackRequiredMarks) && !clearable;
    const [opened, setOpened] = useState(true);
    const display = options.find((option) => option.value === value)?.label ?? value ?? '';
    return (
        <SidebarEditableField
            label={label}
            required={required}
            placeholder={placeholder}
            icon={renderIcon ? renderIcon(value) : icon}
            empty={!value}
            display={display}
            renderEditor={(close) => (
                <GateSelect
                    {...BUG_PROPERTY_SELECT_PROPS}
                    aria-required={required}
                    dropdownPosition={SIDEBAR_DROPDOWN_POSITION}
                    zIndex={BUG_CREATE_SIDEBAR_Z_INDEX}
                    value={value ?? null}
                    data={options}
                    allowDeselect={false}
                    placeholder={placeholder}
                    classNames={clearable ? BUG_REQUIREMENT_SELECT_CLASS_NAMES : BUG_PROPERTY_SELECT_PROPS.classNames}
                    styles={clearable ? { section: { width: 52 } } : undefined}
                    rightSection={clearable ? (
                        <span className="inline-flex items-center gap-1 pr-1 text-[var(--color-icon-icon-secondary,var(--color-text-text-tertiary,#a0a7b0))]">
                            <SelectClearButton
                                visible={Boolean(value)}
                                ariaLabel={clearLabel ?? `清除${label}`}
                                className="!w-6"
                                onClear={() => onChange?.(undefined)}
                            />
                            <SelectChevronIcon opened={opened} />
                        </span>
                    ) : undefined}
                    renderOption={renderOptionIcon ? ({ option, checked }) => {
                        const optionValue = typeof option === 'string' ? option : option.value;
                        const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                        return (
                            <PropertySelectOption checked={checked}>{renderOptionIcon(optionValue)}<CascaderOptionLabel text={optionLabel}>{optionLabel}</CascaderOptionLabel></PropertySelectOption>
                        );
                    } : undefined}
                    onChange={(next: string | null) => {
                        if (next) { onChange?.(next); close(); }
                    }}
                    onDropdownOpen={() => setOpened(true)}
                    // 关闭即卸载编辑器，不把 opened 置 false，否则下次进入编辑态箭头朝向不对
                    onDropdownClose={close}
                />
            )}
        />
    );
}

function SidebarMultiSelectRow({
    label,
    placeholder,
    icon,
    renderIcon,
    options,
    value,
    onChange,
}: {
    label: string;
    placeholder: string;
    icon?: ReactNode;
    /** 按当前值渲染图标（如无值时置灰）；传了则优先于 icon */
    renderIcon?: (value: string[]) => ReactNode;
    options: SelectOption[];
    value?: string[];
    onChange?: (value: string[]) => void;
}) {
    const required = useContext(FeedbackRequiredMarks);
    const selected = value ?? [];
    const display = <PropertyValueTags label={label} values={selected.map(item => options.find(option => option.value === item)?.label ?? item)} />;
    return (
        <SidebarEditableField
            label={label}
            required={required}
            placeholder={placeholder}
            icon={renderIcon ? renderIcon(selected) : icon}
            empty={selected.length === 0}
            display={display}
            renderEditor={(close) => (
                <GateMultiSelect
                    {...BUG_PROPERTY_SELECT_PROPS}
                    aria-required={required}
                    dropdownPosition={SIDEBAR_DROPDOWN_POSITION}
                    zIndex={BUG_CREATE_SIDEBAR_Z_INDEX}
                    className="w-full !bg-transparent !shadow-none [--gui-multiSelect-c:var(--color-icon-icon-secondary,#484b51)] [--gui-multiSelect-fz:12px] [--gui-multiSelect-fw:500] [--gui-multiSelect-h:24px] [--gui-multiSelect-px:0px] [--gui-multiSelect-r:999px] [&_input]:!border-0 [&_input]:!bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
                    searchPlaceholder={`搜索${label}`}
                    renderOption={({ option, checked }) => { const text = typeof option === 'string' ? option : option.label ?? option.value; return <PropertySelectOption checked={checked}><CascaderOptionLabel text={text}>{text}</CascaderOptionLabel></PropertySelectOption>; }}
                    targetComponent={({ onClick, dropdownOpened }) => <button type="button" aria-label={`选择${label}`} aria-expanded={dropdownOpened} onClick={onClick} className="flex min-h-6 w-full min-w-0 items-center rounded-full border-0 bg-transparent px-2 text-left"><PropertyValueTags label={label} values={selected.map(item => options.find(option => option.value === item)?.label ?? item)} editing /></button>}
                    value={selected}
                    data={options}
                    placeholder={placeholder}
                    onChange={(next: string[]) => onChange?.(next)}
                    onDropdownClose={close}
                />
            )}
        />
    );
}

function BusinessLineRow({
    options,
    value,
    onChange,
}: {
    options: BusinessLineCascaderOption[];
    value?: string;
    onChange?: (value?: string) => void;
}) {
    const required = useContext(FeedbackRequiredMarks);
    const selection = value ? resolveBusinessLineOptionSelection(options, value) : undefined;
    const label = selection?.label ?? '';
    return (
        <SidebarEditableField
            label="主导业务线"
            required={required}
            placeholder="请选择"
            empty={!label}
            display={label ? (
                <GateTooltip label={label} multiline position="top" zIndex={BUG_CREATE_SIDEBAR_Z_INDEX}>
                    <PropertyTag variant="mono" tone="brand" className="requirement-business-tag">{label.split('/').pop()?.trim() || label}</PropertyTag>
                </GateTooltip>
            ) : ''}
            renderEditor={(close) => (
                <SidebarBusinessLineSelect
                    defaultOpened
                    allowClear
                    value={value}
                    options={options}
                    zIndex={BUG_CREATE_SIDEBAR_Z_INDEX}
                    onChange={(next) => onChange?.(next || undefined)}
                    onDropdownClose={close}
                />
            )}
        />
    );
}

function AssigneeRow({
    options,
    loading,
    onSearch,
    selectedIds,
    onSelectedIdsChange,
}: {
    options: BugCreateAssigneeOption[];
    loading: boolean;
    onSearch: (value: string) => void;
    selectedIds?: string[];
    onSelectedIdsChange?: (value: string[]) => void;
}) {
    const required = useContext(FeedbackRequiredMarks);
    const selected = selectedIds ?? [];
    const optionCache = useRef(new Map<string, BugCreateAssigneeOption>());
    options.forEach(option => optionCache.current.set(option.value, option));
    const users = useMemo(() => selected.map((userId) => {
        const option = optionCache.current.get(userId);
        return { userId, label: option?.label ?? userId, avatarUrl: option?.avatarUrl };
    }), [options, selected]);
    const selectedSet = new Set<string>(selected);
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const data = orderOptions([...options, ...users.map((user) => ({ value: user.userId, label: user.label }))], { selectedIds: selected, searching: true }).map((option) => ({ value: option.value, label: option.label }));
    return (
        <SidebarEditableField required={required} label="经办人" ariaLabel="编辑经办人" placeholder="请选择" empty={selected.length === 0} display={users.length > 0 ? <PropertyMembersPreview users={users}><BugAssigneeAvatarStack users={users} /></PropertyMembersPreview> : ''} renderEditor={(close) => (
            <AssigneeEditor users={users} data={data} options={options} loading={loading} selectedSet={selectedSet} onSearch={onSearch} onSelectionChange={(next) => {
                rememberPicks(next.filter(id => !selectedSet.has(id)), options);
                onSelectedIdsChange?.([...new Set(next)]);
            }} onClose={close} />
        )} />
    );
}

/**
 * 经办人编辑器：下拉开合状态放在这里而不是行组件上——行退出编辑态后编辑器随之卸载，
 * 下次进入编辑态重新挂载即恢复「默认展开」，否则第二次打开要点两下。
 * 多选：选中一个后保持展开，与详情页行为一致。
 */
function AssigneeEditor({
    users,
    data,
    options,
    loading,
    selectedSet,
    onSearch,
    onSelectionChange,
    onClose,
}: {
    users: Array<{ userId: string; label: string; avatarUrl?: string }>;
    data: SelectOption[];
    options: BugCreateAssigneeOption[];
    loading: boolean;
    selectedSet: Set<string>;
    onSearch: (value: string) => void;
    onSelectionChange: (ids: string[]) => void;
    onClose: () => void;
}) {
    return <SidebarUserMultiSelect
        {...propertyMenuProps('people')}
        value={[...selectedSet]} data={data} defaultDropdownOpened
        searchPlaceholder="搜索经办人" searchBoxLoading={loading}
        dropdownPosition="bottom-start" zIndex={BUG_CREATE_SIDEBAR_Z_INDEX}
        onSearchChange={onSearch}
        renderOption={({ option, checked }) => {
            const id = typeof option === 'string' ? option : option.value;
            const item = options.find(item => item.value === id);
            const selectedUser = users.find(user => user.userId === id);
            const label = item?.label ?? selectedUser?.label ?? (typeof option === 'string' ? option : option.label ?? id);
            return <SidebarUserOptionRow avatarUrl={item?.avatarUrl ?? selectedUser?.avatarUrl} label={label} trailing={<SidebarUserOptionCheck checked={checked} />} />;
        }}
        onChange={onSelectionChange}
        onDropdownClose={() => { onSearch(''); onClose(); }}
        targetComponent={({ onClick, dropdownOpened }) => <button type="button" aria-label="选择经办人" aria-expanded={dropdownOpened} onClick={onClick} className="flex min-h-6 w-full min-w-0 items-center rounded-full border-0 bg-transparent px-2 text-left">
            {users.length ? <BugAssigneeAvatarStack users={users} /> : <span className={PROPERTY_MUTED_TEXT_CLASS}>选择经办人</span>}
        </button>}
    />;
}

function CreatorRow({ creator }: { creator?: { name: string; avatarUrl?: string } | null }) {
    return (
        <div className="flex h-[28px] min-w-0 items-center">
            <span className={LABEL_CLASS}>创建人</span>
            <div className="flex min-w-0 flex-1 items-center gap-1 px-2 py-1">
                {creator ? (
                    <>
                        <GateAvatar size={16} src={creator.avatarUrl || null} name={creator.name} rounded autoContrast className="shrink-0">
                            {!creator.avatarUrl && creator.name.slice(0, 1)}
                        </GateAvatar>
                        <span className={PROPERTY_VALUE_TEXT_CLASS} title={creator.name}>{propertyPersonName(creator.name)}</span>
                    </>
                ) : (
                    <span className="size-4 rounded-full bg-[var(--app-surface-alt)]" />
                )}
            </div>
        </div>
    );
}
export function BugCreateSidebar({
    enums,
    businessOptions,
    requirementFixed,
    requirementSpaceId,
    requirementSelection,
    onRequirementChange,
    onRequirementItemsChange,
    assigneeOptions,
    assigneeLoading,
    onAssigneeSearch,
    creator,
    requiredMarks = false,
}: BugCreateSidebarProps) {
    const severityOptions = useMemo(() => toEnumOptions(enums?.severity), [enums?.severity]);
    const bugTypeOptions = useMemo(() => toEnumOptions(enums?.bugType), [enums?.bugType]);
    const clientTypeOptions = useMemo(() => toEnumOptions(enums?.clientType), [enums?.clientType]);
    const discoveryMethodOptions = useMemo(() => toEnumOptions(enums?.discoveryMethod), [enums?.discoveryMethod]);
    const discoveryPhaseOptions = useMemo(() => toEnumOptions(enums?.discoveryPhase), [enums?.discoveryPhase]);
    const autoSourceOptions = useMemo(() => toEnumOptions(enums?.autoSource), [enums?.autoSource]);
    const severity = Form.useWatch('severity') as BugSeverity | undefined;
    const reproducible = Form.useWatch('reproducible') as BugReproducible | undefined;

    return (
        <FeedbackRequiredMarks.Provider value={requiredMarks}><aside data-property-sidebar
            aria-label="BUG 属性"
            className="box-border flex h-full min-h-0 w-[284px] shrink-0 flex-col gap-6 overflow-y-auto overflow-x-hidden border-0 border-l [border-left-style:solid] [border-left-color:var(--color-line-border-subtle,#f2f3f4)] p-4 [scrollbar-gutter:stable] [&_[role=button]:hover]:bg-[var(--color-bg-secondary,#fafafa)]"
            data-node-id="6533:138423"
        >
            <SidebarSection title="属性">
                <Form.Item name="severity" rules={[{ required: true, message: '请选择严重程度' }]} className={FORM_ITEM_CLASS}>
                    <SidebarSelectRow
                        label="严重程度"
                        placeholder="请选择"
                        icon={severity ? <BugSeverityIcon severity={severity} /> : undefined}
                        options={severityOptions}
                        renderOptionIcon={(value) => <BugSeverityIcon severity={value as BugSeverity} />}
                    />
                </Form.Item>
                <Form.Item name="bugType" rules={[{ required: true, message: '请选择缺陷类型' }]} className={FORM_ITEM_CLASS}>
                    <SidebarSelectRow label="类型" placeholder="请选择" renderIcon={(value) => <BugTypeIcon muted={!value} />} options={bugTypeOptions} />
                </Form.Item>
                <Form.Item name="clientType" rules={[{ required: true, type: 'array', min: 1, message: '请选择所属端' }]} className={FORM_ITEM_CLASS}>
                    <SidebarMultiSelectRow label="所属端" placeholder="请选择(可多选)" renderIcon={(value) => <BugClientTypeIcon muted={value.length === 0} />} options={clientTypeOptions} />
                </Form.Item>
                <Form.Item name="discoveryMethod" rules={[{ required: true, message: '请选择发现方式' }]} className={FORM_ITEM_CLASS}>
                    <SidebarSelectRow label="发现方式" placeholder="请选择" icon={<BugDiscoveryMethodIcon />} options={discoveryMethodOptions} />
                </Form.Item>
                <Form.Item name="discoveryPhase" rules={[{ required: true, message: '请选择发现阶段' }]} className={FORM_ITEM_CLASS}>
                    <SidebarSelectRow label="发现阶段" placeholder="请选择" icon={<BugDiscoveryPhaseIcon />} options={discoveryPhaseOptions} />
                </Form.Item>
                <Form.Item name="reproducible" rules={[{ required: true, message: '请选择是否必现' }]} className={FORM_ITEM_CLASS}>
                    <SidebarSelectRow
                        label="是否必现"
                        placeholder="请选择"
                        icon={<BugReproducibleFieldIcon reproducible={reproducible} />}
                        options={BUG_REPRODUCIBLE_OPTIONS}
                        renderOptionIcon={(value) => <BugReproducibleIcon reproducible={value as BugReproducible} />}
                    />
                </Form.Item>
                <Form.Item name="autoSource" className={FORM_ITEM_CLASS}>
                    <SidebarSelectRow label="创建来源" placeholder="请选择" renderIcon={(value) => <BugAutoSourceIcon muted={!value} />} options={autoSourceOptions} clearable clearLabel="清除自动化创建来源" />
                </Form.Item>
            </SidebarSection>

            <SidebarSection title="归属关联">
                <Form.Item name="primaryBusinessId" rules={[{ required: true, message: '请选择主导业务线' }]} className={FORM_ITEM_CLASS}>
                    <BusinessLineRow options={businessOptions} />
                </Form.Item>
                <RelatedRequirementsSidebarField spaceId={requirementSpaceId} selectedRequirements={requirementSelection} multiple={false} readOnly={requirementFixed} onChange={onRequirementChange} onChangeItems={onRequirementItemsChange} />
            </SidebarSection>

            <SidebarSection title="参与人员">
                <Form.Item
                    name="assigneeUserIds"
                    valuePropName="selectedIds"
                    trigger="onSelectedIdsChange"
                    rules={[{ required: true, type: 'array', min: 1, message: '请选择经办人' }]}
                    className={FORM_ITEM_CLASS}
                >
                    <AssigneeRow options={assigneeOptions} loading={assigneeLoading} onSearch={onAssigneeSearch} />
                </Form.Item>
                <CreatorRow creator={creator} />
            </SidebarSection>
        </aside></FeedbackRequiredMarks.Provider>
    );
}
