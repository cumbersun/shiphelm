import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
import { cloneElement, isValidElement, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { Input } from '@gate/gate-ui';
import { PropertySelect as Select, PropertyMultiSelect } from '@/ui/PropertySelect';
import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { usePropertySelectionDraft } from '@/ui/usePropertySelectionDraft';
import { PROPERTY_OPTION_CLASS, PROPERTY_SEARCH_CLASS, propertyMenuProps } from '@/ui/propertyPresentation';
import { EmptyState } from '@/ui/EmptyState';
import { resolveBusinessLineOptionLabels, type BusinessLineCascaderOption } from '@/api/parentBusinessApi';
import { SidebarBusinessLineSelect } from '@/components/SidebarBusinessLineSelect';
import { SidebarBusinessLineMultiCascader } from '@/components/SidebarBusinessLineMultiCascader';
import { SidebarUserMultiSelect, SidebarUserOptionCheck, SidebarUserOptionRow } from '@/ui/SidebarUserSelect';
import {
    SidebarFieldEditor, SidebarFieldSelectSlot, SidebarFieldTrigger, SidebarFieldRow, sidebarRowInnerClass,
    SIDEBAR_MIRROR_SELECT_ROOT_CLASS, SIDEBAR_MIRROR_SELECT_WRAPPER_CLASS,
    SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS, SIDEBAR_MIRROR_SELECT_RENDER_VALUE, SIDEBAR_SELECT_OPTION_HEIGHT,
} from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';
import styles from './FeedbackDetail.module.css';
import { FeedbackDateTimePicker } from './FeedbackDateTimePicker';

type Choice = { value: string; label: string; avatarUrl?: string | null };
function equalValue(left: string | string[], right: string | string[]) {
    return Array.isArray(left) && Array.isArray(right) ? left.length === right.length && left.every((id) => right.includes(id)) : left === right;
}
type Props = {
    label: string; ariaLabel?: string; hideLabel?: boolean; display?: ReactNode; disabled: boolean; required?: boolean;
    options?: Choice[]; businessOptions?: BusinessLineCascaderOption[]; users?: boolean; error?: string; searchPlaceholder?: string; selectParentChildren?: boolean; renderSelection?: (values: string[]) => ReactNode;
} & ({ multiple: true; value: string[]; displayedUserIds?: string[]; onSave: (value: string[]) => Promise<boolean> }
    | { multiple?: false; dateTime?: boolean; value: string; onSave: (value: string) => Promise<boolean> }) & {
        /** Draft-only mode: selections go to the parent form instead of saving on dismiss. */
        onDraftChange?: (value: string[]) => void;
        onSelectionPreview?: (value: string[] | null) => void;
    };

/** Same click-to-edit rows as requirement details; text commits on blur, multiple choices on dismiss. */
export function FeedbackDetailInlineField(props: Props) {
    const { label, ariaLabel = label, display, disabled, required, options, businessOptions, users } = props;
    const dateTime = !props.multiple && props.dateTime;
    const [validation, setValidation] = useState('');
    const [search, setSearch] = useState('');
    const [suppressPreview, setSuppressPreview] = useState(false);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const editStart = useRef<string | string[]>(props.value);
    const selection = usePropertySelectionDraft<string | string[]>({
        // Parent disabled also covers in-flight writes and version review; keep drafts while locked.
        value: props.value, equal: equalValue, saving: disabled,
        triggerRef,
        onClose: () => {
            setSuppressPreview(true);
            if (!selection.savingRef.current) props.onSelectionPreview?.(null);
        },
        closeOnCommit: Boolean(options || businessOptions || dateTime),
        onSave: async next => {
            try {
                const saved = props.multiple ? await props.onSave(next as string[]) : await props.onSave(next as string);
                if (!saved) throw new Error('保存失败');
            } finally {
                props.onSelectionPreview?.(null);
            }
        },
    });
    const editing = selection.opened;
    const value = selection.draft;
    const draft = selection.draftRef;
    const labelNode = props.hideLabel ? null : <span className={styles.fieldLabel}>{required ? <span className={styles.required} aria-hidden>* </span> : null}{label}</span>;
    const valueClassName = props.hideLabel ? `${styles.fieldValue} !pl-0` : styles.fieldValue;
    const errorClassName = props.hideLabel ? `${styles.inlineError} !pl-0` : styles.inlineError;
    const presented = isValidElement<{ editing?: boolean; readOnly?: boolean }>(display) && display.type === PropertyValueTags ? cloneElement(display, { editing: editing || suppressPreview, readOnly: disabled }) : display;
    const content = presented ?? <PropertyEmptyValue field={ariaLabel} readOnly={disabled} action={options || businessOptions || dateTime || users ? '选择' : '填写'} />;
    const preview = users && props.multiple ? <PropertyMembersPreview disabled={editing || suppressPreview} readOnly={disabled}
        users={(props.displayedUserIds ?? props.value).map(id => ({ userId: id, label: options?.find(item => item.value === id)?.label || id, avatarUrl: options?.find(item => item.value === id)?.avatarUrl || undefined }))}>{content}</PropertyMembersPreview> : content;
    const update = (next: string | string[]) => {
        if (!selection.openedRef.current || selection.savingRef.current) return;
        selection.updateDraft(next); setValidation('');
        if (Array.isArray(next)) {
            props.onDraftChange?.(next);
            props.onSelectionPreview?.(next);
        }
    };
    const commit = async () => {
        if (props.onDraftChange) { selection.cancel(); return; }
        if (required && !draft.current.length) { setValidation('请至少选择一项'); return; }
        await selection.commit();
    };
    const dismiss = () => { queueMicrotask(() => { void commit(); }); };
    const dismissSingle = () => selection.cancel();
    const keys = (event: KeyboardEvent) => {
        if (event.nativeEvent.isComposing) return;
        if (event.key === 'Escape') {
            event.preventDefault(); event.stopPropagation();
            if (props.onDraftChange) {
                if (Array.isArray(editStart.current)) props.onDraftChange(editStart.current);
                selection.cancel();
            } else if (props.multiple && !businessOptions && !(required && !draft.current.length)) void commit();
            else selection.cancel();
        } else if (event.key === 'Enter' && !options && !businessOptions && !dateTime) {
            event.preventDefault(); event.stopPropagation(); void commit();
        }
    };
    const feedback = <PropertySelectionFeedback saving={selection.localSaving} error={selection.error} onRetry={() => void commit()} />;
    if (!editing) {
        const trigger = <SidebarFieldTrigger buttonRef={triggerRef} className={styles.sidebarRow} label={labelNode} innerClassName={valueClassName} aria-label={`${options || businessOptions || dateTime ? '选择' : '编辑'}${ariaLabel}`} aria-invalid={Boolean(props.error) || undefined} readOnly={disabled || selection.localSaving} onClick={() => { setValidation(''); setSearch(''); editStart.current = props.value; selection.open(); }}>{disabled ? content : preview}</SidebarFieldTrigger>;
        return <div aria-busy={selection.localSaving} onBlur={() => setSuppressPreview(false)} onMouseLeave={() => setSuppressPreview(false)}>
            {props.multiple && disabled ? <SidebarFieldRow className={styles.sidebarRow}>{labelNode}<div className={sidebarRowInnerClass({ className: valueClassName })}>{preview}</div></SidebarFieldRow> : trigger}
            {feedback}
            {props.error ? <span role="alert" className={errorClassName}>{props.error}</span> : null}
        </div>;
    }

    const selectProps = {
        'aria-label': ariaLabel,
        data: options ?? [], disabled, size: 'xs' as const, h: 24,
        nothingFound: <EmptyState variant="compact" className="px-2 py-3" />,
        dropdownOpened: true, onDropdownClose: props.multiple ? dismiss : dismissSingle,
        dropdownPosition: 'bottom-start' as const, ...propertyMenuProps(users ? 'people' : 'standard'), zIndex: 1300, withinPortal: true,
        noDefaultIcon: true,
        className: `${SIDEBAR_MIRROR_SELECT_ROOT_CLASS} ${SIDEBAR_MIRROR_SELECT_WRAPPER_CLASS}`,
        classNames: { input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS, section: '!hidden', option: PROPERTY_OPTION_CLASS, dropdown: PROPERTY_SEARCH_CLASS },
        renderValue: SIDEBAR_MIRROR_SELECT_RENDER_VALUE,
    };
    const businessSelector = businessOptions ? props.multiple
        ? <SidebarBusinessLineMultiCascader selectParentChildren={props.selectParentChildren} selectionCheckboxes={props.selectParentChildren || undefined} searchPlaceholder={props.searchPlaceholder} options={businessOptions} value={value as string[]} disabled={disabled} zIndex={1300} className="h-full w-full min-w-0"
            onChange={(next) => update(next ?? [])} onDropdownClose={dismiss}
            targetComponent={({ onClick, dropdownOpened }) => <button type="button" disabled={disabled} aria-label={`收起${label}选择`} aria-expanded={Boolean(dropdownOpened)} onClick={onClick} className="flex h-full w-full min-w-0 items-center gap-1 rounded-full border-0 bg-transparent px-2 text-left">
                {props.renderSelection?.(value as string[]) ?? <PropertyValueTags label={label} editing values={resolveBusinessLineOptionLabels(businessOptions, value as string[])} />}
            </button>} />
        : <SidebarBusinessLineSelect appearance="mirror" options={businessOptions} value={(value as string) || undefined} disabled={disabled}
            optionHeight={SIDEBAR_SELECT_OPTION_HEIGHT} searchInputHeight={SIDEBAR_SELECT_OPTION_HEIGHT}
            selectProps={{ 'aria-label': ariaLabel }} defaultOpened
            onChange={(next) => { update(next ?? ''); void commit(); }}
            onDropdownClose={dismissSingle} />
        : null;
    return <div className={styles.inlineEditor} onKeyDownCapture={keys}>
        <SidebarFieldEditor className={styles.sidebarRow} label={labelNode} innerClassName={valueClassName}>
            {dateTime ? <FeedbackDateTimePicker label={ariaLabel} value={value as string} disabled={disabled}
                onChange={(next) => { update(next); void commit(); }}
                onDismiss={(cancel) => {
                    if (cancel || !selection.savingRef.current) selection.cancel();
                }} />
                : !options && !businessOptions ? <Input aria-label={ariaLabel} autoFocus size="xs" value={value as string} disabled={disabled} onChange={(event) => update(event.currentTarget.value)} onBlur={() => { void commit(); }}
                className="min-w-0 flex-1" classNames={{ wrapper: '!h-6', input: '!h-6 !min-h-0 !border-0 !bg-transparent !px-0 !py-0 !text-[12px] !font-medium !shadow-none' }} />
                : <SidebarFieldSelectSlot leading={null} mirror={content} hideMirror={Boolean(businessOptions && props.multiple)} overlayFullBleed>
                    {businessOptions ? businessSelector : props.multiple ? users ? <SidebarUserMultiSelect {...selectProps} appearance="mirror" targetComponent={({ onClick }) => <button type="button" disabled={disabled} aria-label={`收起${label}选择`} onClick={onClick} className="h-full w-full cursor-pointer rounded-full border-0 bg-transparent p-0" />} value={value as string[]} onChange={(next: string[]) => update(next)} searchPlaceholder={`搜索${ariaLabel}`} renderOption={({ option, checked }) => {
                        const id = typeof option === 'string' ? option : option.value;
                        return <SidebarUserOptionRow label={typeof option === 'string' ? option : option.label || id} avatarUrl={options?.find((item) => item.value === id)?.avatarUrl} trailing={<SidebarUserOptionCheck checked={checked} />} />;
                    }} />
                        : <PropertyMultiSelect {...selectProps} searchPlaceholder={`搜索${label}`} renderOption={({ option, checked }) => <PropertySelectOption checked={checked}><CascaderOptionLabel text={typeof option === 'string' ? option : option.label || option.value}>{typeof option === 'string' ? option : option.label || option.value}</CascaderOptionLabel></PropertySelectOption>} value={value as string[]} onChange={(next: string[]) => update(next)} targetComponent={({ onClick }) => <button type="button" disabled={disabled} aria-label={`收起${label}选择`} onClick={onClick} className="h-full w-full cursor-pointer rounded-full border-0 bg-transparent p-0" />} />
                        : <Select {...selectProps} data={options?.filter(option => option.label.toLowerCase().includes(search.trim().toLowerCase())) ?? []} search={options && options.length > 6 ? { value: search, onChange: setSearch, placeholder: `搜索${label}` } : undefined} allowDeselect={!required} value={(value as string) || null} onChange={(next: string | null) => { update(next ?? ''); void commit(); }} />}
                </SidebarFieldSelectSlot>}
        </SidebarFieldEditor>
        {feedback}
        {props.error || validation ? <span role="alert" className={errorClassName}>{props.error || validation}</span> : null}
    </div>;
}
