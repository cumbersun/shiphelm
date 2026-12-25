import { useRef } from 'react';
import { DatePickerDesktop } from '@/ui/DatePicker';
import dayjs from 'dayjs';
import { PropertyCalendarIcon } from '@/ui/PropertyIcons';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { SidebarFieldClearButton, useSidebarFieldPointerDismiss } from '@/ui/PropertyFieldDismiss';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { usePropertySelectionDraft } from '@/ui/usePropertySelectionDraft';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import { SidebarFieldEditor, SidebarFieldSelectSlot, SidebarFieldTrigger, sidebarFieldValueTextClass } from './requirementDetailSidebarRowLayout';

const SIDEBAR_DATE_EDITOR_CLASS = "h-full w-full min-w-0 [&_[class*='gui_date']]:[--gui-date-bg:transparent] [&_[class*='gui_date']]:[--gui-date-border-c:transparent] [&_[class*='gui_date']]:[--gui-date-border-w:0px] [&_[class*='gui_date']]:[--gui-date-fz:12px] [&_[class*='gui_date']]:[--gui-date-h:24px] [&_[class*='gui_date']]:[--gui-date-px:4px] [&_[class*='gui_date']]:[--gui-date-r:999px] [&_button>div>div]:!shadow-none [&_input]:!border-0 [&_input]:!outline-none [&_input]:!shadow-none [&_input]:!text-transparent [&_input]:!caret-transparent [&_input]:placeholder:!text-transparent focus-within:[&_button>div>div]:!shadow-none focus-within:[&_input]:!border-0 focus-within:[&_input]:!outline-none focus-within:[&_input]:!shadow-none";

export function SidebarDateField({ label, value, placeholder, innerClassName, readOnly, saving, onChange }: {
    label: string;
    value: Date | null;
    placeholder?: string;
    innerClassName?: string;
    readOnly?: boolean;
    saving?: boolean;
    onChange?: (date: Date | null) => unknown;
}) {
    const triggerRef = useRef<HTMLButtonElement>(null);
    const editorRef = useRef<HTMLDivElement>(null);
    const { opened, openedRef, draft, savingRef, localSaving, error, open, cancel, updateDraft, commit } = usePropertySelectionDraft({
        value, readOnly, saving, triggerRef, closeOnCommit: true,
        equal: (a, b) => a?.getTime() === b?.getTime(),
        onOpen: notifyRequirementDetailEditStart,
        onSave: (next) => onChange?.(next),
    });
    const selected = opened || localSaving || error ? draft : value;
    const displayValue = selected ? dayjs(selected).format('YYYY-MM-DD') : '';
    const disabled = readOnly || saving || localSaving;
    const selectDate = (next: Date | null) => {
        if (disabled || savingRef.current) return;
        updateDraft(next);
        void commit(next);
    };
    const dismiss = () => { if (openedRef.current) cancel(false); };
    useRequirementDetailEditReset(dismiss);
    useSidebarFieldPointerDismiss({ editing: opened, containerRef: editorRef, onClear: () => selectDate(null), onDismiss: dismiss });

    return <>
        {opened ? (
            <SidebarFieldEditor label={label} innerClassName={innerClassName} ref={editorRef} withClear={Boolean(selected)} onCancel={() => cancel()}>
                {/* Keep the calendar's click target within its slot, beside the clear button. */}
                <SidebarFieldSelectSlot leading={<PropertyCalendarIcon />} label={displayValue || placeholder || label}
                    labelClassName={sidebarFieldValueTextClass(!displayValue)}>
                    <div className={SIDEBAR_DATE_EDITOR_CLASS} onKeyDownCapture={(event) => {
                        if (event.key !== 'Delete' || event.nativeEvent.isComposing) return;
                        event.preventDefault();
                        event.stopPropagation();
                        selectDate(null);
                    }}>
                        <DatePickerDesktop
                            aria-label={label}
                            locale="zh"
                            inputFormat="YYYY-MM-DD"
                            value={selected || null}
                            initiallyOpened
                            onDropdownClose={() => queueMicrotask(dismiss)}
                            hideIcons
                            withinPortal
                            zIndex={1300}
                            dropdownPosition="bottom-end"
                            popoverOffset={4}
                            placeholder={placeholder ?? label}
                            h={30}
                            w="100%"
                            onChange={selectDate}
                        />
                    </div>
                </SidebarFieldSelectSlot>
                {selected ? <SidebarFieldClearButton ariaLabel={`清除${label}`} onClear={() => selectDate(null)} /> : null}
            </SidebarFieldEditor>
        ) : (
            <SidebarFieldTrigger label={label} innerClassName={innerClassName} buttonRef={triggerRef} readOnly={disabled} onClick={open}>
                <PropertyCalendarIcon />
                <span className={sidebarFieldValueTextClass(!displayValue)}>
                    {displayValue || <PropertyEmptyValue field={label} action="设置" readOnly={readOnly} />}
                </span>
            </SidebarFieldTrigger>
        )}
        <PropertySelectionFeedback saving={localSaving} error={error} onRetry={() => void commit(undefined, false)} />
    </>;
}
