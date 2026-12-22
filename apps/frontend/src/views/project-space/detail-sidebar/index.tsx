import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PROPERTY_VALUE_TEXT_CLASS } from '@/ui/propertyPresentation';
import { useState, type ReactNode } from 'react';
import { SIDEBAR_FIELD_LEADING_CLASS } from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';

/**
 * 详情页右侧属性栏原语（Figma ModalV5 双栏布局）。
 *
 * 属性行 28px、编辑控件 24px、标签列 72px、图标 16px。
 */

export function SidebarSection({ title, children }: { title: string; children: ReactNode }) {
    return (
        <section className="flex w-full flex-col gap-2">
            {title ? <h3 className="m-0 px-0 text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text-primary))]">{title}</h3> : null}
            <div className="flex w-full flex-col gap-1">{children}</div>
        </section>
    );
}

export function SidebarRoleTag({ children }: { children: ReactNode }) {
    return (
        <span className="inline-flex shrink-0 items-center rounded-sm bg-[var(--app-surface-alt)] px-1 py-0.5 text-[12px] font-normal leading-[1.3] text-[var(--app-text-secondary)]">
            {children}
        </span>
    );
}

export function SidebarStaticField({
    icon,
    value,
    empty = false,
    iconClassName = '',
}: {
    icon?: ReactNode;
    value: ReactNode;
    empty?: boolean;
    iconClassName?: string;
}) {
    return (
        <div className="flex min-h-6 min-w-0 items-center gap-1 rounded-full px-0 py-0.5">
            {icon ? <span className={`flex size-4 shrink-0 items-center justify-center text-[14px] text-[var(--color-icon-icon-secondary,var(--app-text-muted))] ${iconClassName}`}>{icon}</span> : null}
            <div className={`min-w-0 truncate text-[12px] font-medium leading-[1.3] ${empty ? 'text-[var(--color-text-text-tertiary,var(--app-text-muted))]' : 'text-[var(--color-icon-icon-secondary,var(--app-text-secondary))]'}`}>
                {value}
            </div>
        </div>
    );
}

export function SidebarFieldLabel({ label, required = false }: { label: string; required?: boolean }) {
    return (
        <span className="w-[72px] shrink-0 text-[11px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
            {label}
            {required ? <span aria-hidden="true" className="ml-0.5 text-[var(--color-text-text-error)]">*</span> : null}
        </span>
    );
}

export function SidebarEditableField({
    icon,
    leading,
    label,
    required = false,
    empty,
    display,
    renderEditor,
    ariaLabel,
    readOnly = false,
}: {
    readOnly?: boolean;
    ariaLabel?: string;
    icon?: ReactNode;
    leading?: ReactNode;
    label?: string;
    required?: boolean;
    placeholder: string;
    empty: boolean;
    display: ReactNode;
    renderEditor: (close: () => void) => ReactNode;
}) {
    const [editing, setEditing] = useState(false);

    if (editing) {
        return (
            <div
                className="flex h-[28px] w-full items-center"
                onKeyDown={(event) => {
                    if (event.key === 'Escape') {
                        event.preventDefault();
                        event.stopPropagation();
                        setEditing(false);
                    }
                }}
            >
                {label ? <SidebarFieldLabel label={label} required={required} /> : null}
                <div className="property-value-surface property-value-editing flex h-6 min-w-0 flex-1 items-center gap-1 rounded-full bg-[var(--color-cmpt-button-soft)] px-2">
                    {leading}
                    {icon ? <span className={SIDEBAR_FIELD_LEADING_CLASS}>{icon}</span> : null}
                    {renderEditor(() => setEditing(false))}
                </div>
            </div>
        );
    }

    return (
        <div className="flex h-[28px] min-w-0 items-center">
            {label ? <SidebarFieldLabel label={label} required={required} /> : null}
            <span
                role="button"
                aria-label={ariaLabel}
                tabIndex={readOnly ? -1 : 0}
                aria-disabled={readOnly}
                className={`property-value-surface ${readOnly ? '' : 'property-value-interactive'} flex h-6 min-w-0 flex-1 items-center gap-1 rounded-full bg-transparent px-2 transition-colors ${readOnly ? 'cursor-default' : 'cursor-pointer hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--app-accent)]'}`}
                onClick={() => { if (!readOnly) setEditing(true); }}
                onKeyDown={(event) => {
                    if (!readOnly && (event.key === 'Enter' || event.key === ' ')) {
                        event.preventDefault();
                        setEditing(true);
                    }
                }}
            >
                {leading}
                {icon ? <span className={SIDEBAR_FIELD_LEADING_CLASS}>{icon}</span> : null}
                <div className={`flex min-w-0 flex-1 items-center ${PROPERTY_VALUE_TEXT_CLASS}`}>
                    {empty ? <PropertyEmptyValue field={label} readOnly={readOnly} /> : display}
                </div>
            </span>
        </div>
    );
}

export function SidebarBusinessField({ role, value, empty = false }: { role: string; value: string; empty?: boolean }) {
    return (
        <SidebarStaticField
            value={(
                <span className="flex min-w-0 items-center gap-1">
                    <SidebarRoleTag>{role}</SidebarRoleTag>
                    <span className="truncate">{value}</span>
                </span>
            )}
            empty={empty}
        />
    );
}
