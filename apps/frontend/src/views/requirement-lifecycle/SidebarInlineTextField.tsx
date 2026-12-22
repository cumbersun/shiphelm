import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { usePropertyEditFocus } from '@/ui/usePropertyEditFocus';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Input as GateInput } from '@gate/gate-ui';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import {
    SIDEBAR_FIELD_LEADING_CLASS,
    SIDEBAR_FIELD_MIRROR_INPUT_CLASS,
    SIDEBAR_FIELD_MIRROR_INPUT_CLASS_NO_LEADING,
    SIDEBAR_FIELD_MIRROR_INPUT_WRAPPER_CLASS,
    SidebarFieldEditor,
    SidebarFieldSelectSlot,
    SidebarFieldTrigger,
    sidebarFieldValueTextClass,
} from './requirementDetailSidebarRowLayout';

export function SidebarInlineTextField({
    value,
    readOnly,
    onChange,
    innerClassName,
    label,
    field,
    placeholder,
    leading,
    saving: busy,
}: {
    value?: string;
    readOnly?: boolean;
    onChange?: (value: string) => unknown;
    innerClassName?: string;
    label?: string;
    field: string;
    placeholder?: string;
    leading?: ReactNode;
    saving?: boolean;
}) {
    const currentValue = value ?? '';
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [draft, setDraft] = useState(currentValue);
    const activeRef = useRef(false);
    const savingRef = useRef(false);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState(false);
    useRequirementDetailEditReset(() => {
        if (activeRef.current) void commit();
    });

    useEffect(() => {
        if (readOnly) {
            activeRef.current = false;
            setEditing(false);
        }
    }, [readOnly]);

    const commit = async () => {
        if (!activeRef.current || savingRef.current || readOnly) return;
        const trimmed = draft.trim();
        if (trimmed === currentValue) {
            activeRef.current = false;
            setEditing(false);
            return;
        }
        savingRef.current = true;
        setSaving(true);
        setError(false);
        try {
            await onChange?.(trimmed);
            activeRef.current = false;
            setEditing(false);
        } catch {
            setError(true);
        } finally {
            savingRef.current = false;
            setSaving(false);
        }
    };

    if (editing) {
        const mirrorLabel = draft || placeholder || `填写${field}`;
        return (
            <div className="min-w-0" aria-busy={saving}>
            <SidebarFieldEditor innerClassName={innerClassName} label={label}>
                <SidebarFieldSelectSlot
                    leading={leading && <span className={SIDEBAR_FIELD_LEADING_CLASS}>{leading}</span>}
                    label={mirrorLabel}
                    labelClassName={sidebarFieldValueTextClass(!draft.trim() && !currentValue)}
                >
                    <GateInput
                        size="xs"
                        autoFocus
                        disabled={saving}
                        aria-label={label || placeholder || field}
                        aria-invalid={error || undefined}
                        value={draft}
                        placeholder={placeholder || `填写${field}`}
                        className="h-full w-full"
                        classNames={{
                            wrapper: SIDEBAR_FIELD_MIRROR_INPUT_WRAPPER_CLASS,
                            input: leading ? SIDEBAR_FIELD_MIRROR_INPUT_CLASS : SIDEBAR_FIELD_MIRROR_INPUT_CLASS_NO_LEADING,
                        }}
                        onChange={(event) => setDraft(event.currentTarget.value)}
                        onBlur={() => { if (!error) void commit(); }}
                        onKeyDown={(event) => {
                            if (event.nativeEvent.isComposing || event.keyCode === 229) return;
                            if (event.key === 'Enter') {
                                event.preventDefault();
                                event.stopPropagation();
                                void commit();
                            }
                            if (event.key === 'Escape') {
                                event.preventDefault();
                                event.stopPropagation();
                                activeRef.current = false;
                                setDraft(currentValue);
                                setEditing(false);
                            }
                        }}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
            {error ? <div role="alert" className="flex items-center gap-2 px-2 text-[12px] text-[var(--color-text-text-error,#d92d20)]">
                保存失败，内容已保留
                <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-inherit underline" onClick={() => void commit()}>重试保存</button>
            </div> : null}
            </div>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef}
            innerClassName={innerClassName}
            readOnly={readOnly || busy}
            label={label}
            onClick={() => {
                if (readOnly) return;
                notifyRequirementDetailEditStart();
                setDraft(currentValue);
                activeRef.current = true;
                setError(false);
                setEditing(true);
            }}
        >
            {currentValue && leading && <span className={SIDEBAR_FIELD_LEADING_CLASS}>{leading}</span>}
            <span className={sidebarFieldValueTextClass(!currentValue)}>
                {currentValue || <PropertyEmptyValue field={field} action="填写" readOnly={readOnly} />}
            </span>
        </SidebarFieldTrigger>
    );
}
