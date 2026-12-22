import { useRef } from 'react';
import dayjs from 'dayjs';
import type { RegionalRequirementInfo } from '@/types/requirementWorkflow';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PropertySelect } from '@/ui/PropertySelect';
import { SidebarFieldClearButton } from '@/ui/PropertyFieldDismiss';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { usePropertySelectionDraft } from '@/ui/usePropertySelectionDraft';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import { SidebarFieldEditor, SidebarFieldSelectSlot, SidebarFieldTrigger, SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS, sidebarFieldValueTextClass } from './requirementDetailSidebarRowLayout';
import { SidebarDateField } from './SidebarDateField';
import { REGIONAL_FIELDS } from './regionalRequirementModel';

type EditProps = { label: string; value: string; readOnly?: boolean; saving?: boolean; innerClassName?: string; onChange: (value: string) => unknown };

function RegionalEnumField({ label, value, options, readOnly, saving, innerClassName, onChange }: EditProps & { options: readonly string[] }) {
    const triggerRef = useRef<HTMLButtonElement>(null);
    const { opened, openedRef, draft, localSaving, savingRef, error, open, cancel, commit, updateDraft } = usePropertySelectionDraft({
        value, readOnly, saving, triggerRef, closeOnCommit: true, onSave: onChange, onOpen: notifyRequirementDetailEditStart,
    });
    const displayValue = opened || localSaving || error ? draft : value;
    const disabled = readOnly || saving || localSaving;
    const select = (next: string) => {
        if (disabled || savingRef.current) return;
        updateDraft(next);
        void commit(next);
    };
    const dismiss = () => { if (openedRef.current) cancel(false); };
    useRequirementDetailEditReset(dismiss);
    const display = displayValue || <PropertyEmptyValue field={label} readOnly={readOnly} />;

    return <>
        {opened ? (
            <SidebarFieldEditor label={label} innerClassName={innerClassName} withClear={Boolean(displayValue)} onCancel={() => cancel()}>
                <SidebarFieldSelectSlot leading={null} label={display} labelClassName={sidebarFieldValueTextClass(!displayValue)}>
                    <PropertySelect aria-label={label} h={24} value={displayValue || null} menuKind="enum"
                        data={options.map(option => ({ value: option, label: option }))} defaultDropdownOpened
                        className="h-full w-full" classNames={{ input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS, section: '!hidden' }}
                        onDropdownClose={() => queueMicrotask(dismiss)}
                        onChange={(next: string | null) => { if (next != null) select(next); }} />
                </SidebarFieldSelectSlot>
                {displayValue ? <SidebarFieldClearButton ariaLabel={`清除${label}`} onClear={() => select('')} /> : null}
            </SidebarFieldEditor>
        ) : (
            <SidebarFieldTrigger label={label} innerClassName={innerClassName} buttonRef={triggerRef} readOnly={disabled} onClick={open}>
                <span className={sidebarFieldValueTextClass(!displayValue)}>{display}</span>
            </SidebarFieldTrigger>
        )}
        <PropertySelectionFeedback saving={localSaving} error={error} onRetry={() => void commit(undefined, false)} />
    </>;
}

export function RegionalRequirementFields({ value = {}, onChange, readOnly, saving, innerClassName }: {
    value?: RegionalRequirementInfo;
    onChange?: (patch: RegionalRequirementInfo) => unknown;
    readOnly?: boolean;
    saving?: boolean;
    innerClassName?: string;
}) {
    return <div className="flex w-full min-w-0 flex-col gap-1">
        {REGIONAL_FIELDS.map(field => {
            const { key, label } = field;
            const current = value[key] ?? '';
            const save = (next: string) => onChange?.({ [key]: next });
            const row = { label, innerClassName, readOnly };
            if ('options' in field) return <RegionalEnumField key={key} {...row}
                value={current} saving={saving} options={field.options} onChange={save} />;
            const parsed = current ? dayjs(current) : null;
            return <SidebarDateField key={key} {...row} value={parsed?.isValid() ? parsed.toDate() : null}
                saving={saving} onChange={date => save(date ? dayjs(date).format('YYYY-MM-DD') : '')} />;
        })}
    </div>;
}
