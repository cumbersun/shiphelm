import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { Input } from '@gate/gate-ui';
import { PropertySelect as Select, PropertyMultiSelect as MultiSelect } from '@/ui/PropertySelect';
import { EmptyState } from '@/ui/EmptyState';
import { propertyMenuProps } from '@/ui/propertyPresentation';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
export { SidebarGroup as FeedbackSidebarGroup } from '@/views/requirement-lifecycle/RequirementDetailSidebarV5';
import { resolveBusinessLineOptionLabels, type BusinessLineCascaderOption } from '@/api/parentBusinessApi';
import { SidebarBusinessLineSelect } from '@/components/SidebarBusinessLineSelect';
import { SidebarBusinessLineMultiCascader } from '@/components/SidebarBusinessLineMultiCascader';
import { FeedbackDateTimePicker, feedbackDateTimeDisplay } from './FeedbackDateTimePicker';
import {
    SIDEBAR_MIRROR_SELECT_RENDER_VALUE,
    SIDEBAR_MIRROR_SELECT_ROOT_CLASS,
    SIDEBAR_MIRROR_SELECT_WRAPPER_CLASS,
    SIDEBAR_SELECT_OPTION_CLASS,
    SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
    SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
    SidebarFieldEditor,
    SidebarFieldSelectSlot,
    SidebarFieldTrigger,
    sidebarFieldValueTextClass,
} from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';

function FieldLabel({ label, required }: { label: string; required?: boolean }) {
    return <span className="property-label w-[72px] shrink-0 text-left">{label}{required ? <span className="ml-0.5 text-[var(--color-text-text-error)]">*</span> : null}</span>;
}

export function FeedbackSidebarTextField({ label, ariaLabel = label, value, disabled, dateTime, onChange }: {
    label: string; ariaLabel?: string; value: string; disabled: boolean; dateTime?: boolean; onChange: (value: string) => void;
}) {
    const [editing, setEditing] = useState(false);
    if (dateTime && editing && !disabled) return <div onKeyDownCapture={(event) => {
        if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); setEditing(false); }
    }}><SidebarFieldEditor innerClassName="!px-0">
        <FieldLabel label={label} />
        <FeedbackDateTimePicker label={ariaLabel} value={value} disabled={disabled}
            onChange={(next) => { onChange(next); setEditing(false); }} onDismiss={() => setEditing(false)} />
    </SidebarFieldEditor></div>;
    if (editing && !disabled) return <SidebarFieldEditor innerClassName="!px-0">
        <FieldLabel label={label} />
        <Input
            aria-label={ariaLabel}
            value={value}
            size="xs"
            autoFocus
            className="min-w-0 flex-1"
            classNames={{ wrapper: '!h-6', input: '!h-6 !min-h-0 !border-0 !bg-transparent !px-0 !py-0 !text-[12px] !font-medium !shadow-none' }}
            placeholder={`填写${label}`}
            onChange={(event) => onChange(event.currentTarget.value)}
            onBlur={() => setEditing(false)}
            onKeyDown={(event) => {
                if (event.nativeEvent.isComposing || event.keyCode === 229 || (event.key !== 'Enter' && event.key !== 'Escape')) return;
                event.preventDefault(); event.stopPropagation(); setEditing(false);
            }}
        />
    </SidebarFieldEditor>;
    return <SidebarFieldTrigger aria-label={`${dateTime ? '选择' : '编辑'}${ariaLabel}`} readOnly={disabled} innerClassName="!px-0" onClick={() => setEditing(true)}>
        <FieldLabel label={label} />
        <span className={sidebarFieldValueTextClass(!value)} title={value || undefined}>{(dateTime ? feedbackDateTimeDisplay(value) : value) || <PropertyEmptyValue field={label} action={dateTime ? '选择' : '填写'} />}</span>
    </SidebarFieldTrigger>;
}

type SelectFieldProps = {
    label: string; ariaLabel?: string; required?: boolean; disabled: boolean; emptyHint?: string;
    options?: Array<{ value: string; label: string }>; businessOptions?: BusinessLineCascaderOption[]; searchable?: boolean; searchPlaceholder?: string; selectParentChildren?: boolean; renderSelection?: (values: string[]) => ReactNode;
} & ({ multiple: true; value: string[]; onChange: (value: string[]) => void }
    | { multiple?: false; value: string; onChange: (value: string | null) => void });

export function FeedbackSidebarSelectField(props: SelectFieldProps) {
    const { label, ariaLabel = label, required, disabled, options = [], businessOptions, searchable } = props;
    const [editing, setEditing] = useState(false);
    const [search, setSearch] = useState('');
    const triggerRef = useRef<HTMLButtonElement>(null);
    const restoreFocus = useRef(false);
    useLayoutEffect(() => {
        if (!editing && restoreFocus.current) {
            restoreFocus.current = false;
            triggerRef.current?.focus({ preventScroll: true });
        }
    }, [editing]);
    useEffect(() => {
        if (!editing || disabled || !props.multiple || businessOptions) return;
        // Gate's pointer-selected options can leave focus on body. Capture at
        // document level while this ordinary multi-select owns the open menu;
        // input/target key handlers alone cannot protect the enclosing drawer.
        const closeMenu = (event: globalThis.KeyboardEvent) => {
            if (event.key !== 'Escape' || event.isComposing || event.keyCode === 229) return;
            event.preventDefault();
            event.stopPropagation();
            restoreFocus.current = true;
            setEditing(false);
        };
        document.addEventListener('keydown', closeMenu, true);
        return () => document.removeEventListener('keydown', closeMenu, true);
    }, [editing, disabled, props.multiple, businessOptions]);
    const values = props.multiple ? props.value : props.value ? [props.value] : [];
    const displayValue = (businessOptions ? resolveBusinessLineOptionLabels(businessOptions, values) : values.map((value) => options.find((option) => option.value === value)?.label ?? value)).join('、');
    const content = props.renderSelection?.(values) ?? (props.multiple || businessOptions
        ? <PropertyValueTags label={ariaLabel} values={businessOptions ? resolveBusinessLineOptionLabels(businessOptions, values) : values.map(value => options.find(option => option.value === value)?.label ?? value)} editing={editing} />
        : <span className={sidebarFieldValueTextClass(!values.length)}><CascaderOptionLabel text={displayValue}>{displayValue || <PropertyEmptyValue field={ariaLabel} label={props.emptyHint} />}</CascaderOptionLabel></span>);
    if (editing && !disabled) {
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.nativeEvent.isComposing || event.keyCode === 229 || event.key !== 'Escape') return;
            event.preventDefault(); event.stopPropagation(); setEditing(false);
        };
        const selectProps = {
            'aria-label': ariaLabel,
            data: options,
            nothingFound: <EmptyState variant="compact" className="px-2 py-3" />,
            size: 'xs' as const,
            h: 24,
            dropdownOpened: true,
            onDropdownClose: () => setEditing(false),
            onKeyDown: closeOnEscape,
            dropdownPosition: 'bottom-start' as const,
            ...propertyMenuProps('enum'),
            zIndex: 1300,
            withinPortal: true,
            noDefaultIcon: true,
            className: `${SIDEBAR_MIRROR_SELECT_ROOT_CLASS} ${SIDEBAR_MIRROR_SELECT_WRAPPER_CLASS}`,
            classNames: {
                input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                section: '!hidden',
                option: SIDEBAR_SELECT_OPTION_CLASS,
                dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
            },
            renderValue: SIDEBAR_MIRROR_SELECT_RENDER_VALUE,
        };
        return <SidebarFieldEditor innerClassName="!px-0">
            <SidebarFieldSelectSlot leading={<FieldLabel label={label} required={required} />} mirror={props.renderSelection ? <span /> : content} overlayFullBleed>
                {businessOptions ? props.multiple
                    ? <SidebarBusinessLineMultiCascader captureEscape selectParentChildren={props.selectParentChildren} selectionCheckboxes={props.selectParentChildren || undefined} searchPlaceholder={props.searchPlaceholder} options={businessOptions} value={props.value} disabled={disabled} zIndex={1300} onChange={(value) => props.onChange(value ?? [])} onDropdownClose={() => { restoreFocus.current = true; setEditing(false); }} targetComponent={({ onClick, dropdownOpened }) => <button type="button" aria-label={`收起${ariaLabel}选择`} aria-expanded={dropdownOpened} onClick={onClick} onKeyDown={closeOnEscape} className={props.renderSelection ? "flex h-full w-full min-w-0 cursor-pointer items-center rounded-full border-0 bg-transparent pl-[88px] pr-2 text-left text-[12px]" : "h-full w-full cursor-pointer rounded-full border-0 bg-transparent p-0"}>{props.renderSelection ? content : null}</button>} />
                    : <SidebarBusinessLineSelect appearance="mirror" options={businessOptions} value={props.value || undefined} disabled={disabled} defaultOpened zIndex={1300} selectProps={{ 'aria-label': ariaLabel }} onChange={(value) => { props.onChange(value ?? null); setEditing(false); }} onDropdownClose={() => setEditing(false)} />
                    : props.multiple ? <MultiSelect {...selectProps} searchPlaceholder={`搜索${ariaLabel}`} renderOption={({ option, checked }) => { const text = typeof option === 'string' ? option : option.label ?? option.value; return <PropertySelectOption checked={checked}><CascaderOptionLabel text={text}>{text}</CascaderOptionLabel></PropertySelectOption>; }} value={props.value} onChange={props.onChange} targetComponent={({ onClick }) => <button type="button" aria-label={`选择${ariaLabel}`} onClick={onClick} onKeyDown={closeOnEscape} className="h-full w-full cursor-pointer rounded-full border-0 bg-transparent p-0" />} />
                    : <Select {...selectProps} data={options.filter(option => option.label.toLowerCase().includes(search.trim().toLowerCase()))} search={searchable || options.length > 6 ? { value: search, onChange: setSearch, placeholder: `搜索${ariaLabel}` } : undefined} value={props.value || null} allowDeselect={!required} renderOption={({ option, checked }) => {
                        const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                        return <PropertySelectOption checked={checked}><CascaderOptionLabel text={optionLabel}>{optionLabel}</CascaderOptionLabel></PropertySelectOption>;
                    }} onChange={(value: string | null) => { props.onChange(value); setEditing(false); }} />}
            </SidebarFieldSelectSlot>
        </SidebarFieldEditor>;
    }
    return <SidebarFieldTrigger buttonRef={triggerRef} aria-label={`选择${ariaLabel}`} readOnly={disabled} innerClassName="!px-0" onClick={() => { setSearch(''); setEditing(true); }}>
        <FieldLabel label={label} required={required} />{content}
    </SidebarFieldTrigger>;
}
