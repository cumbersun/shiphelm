import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
/**
 * @file src/views/project-space/project-manage/detail/sidebar/ProjectDetailSidebarFieldRow.tsx
 * @module project-space/project-manage
 * @description 项目详情右侧属性栏表单字段行（点击编辑 + 保存）。
 * @owner miquel-fe
 */
import { useEffect, useRef, type ReactNode, type RefObject } from 'react';
import {
    SidebarFieldEditor,
    SidebarFieldTrigger,
    sidebarFieldValueTextClass,
} from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';
import {
    PROJECT_SIDEBAR_FIELD_LABEL_CLASS,
    PROJECT_SIDEBAR_FIELD_ROW_CLASS,
    projectSidebarMirrorLeading,
} from './projectSidebarLayout';

export function ProjectDetailSidebarFieldRow({
    label,
    value,
    renderInteractiveValue,
    leading,
    muted,
    editing,
    editorRef,
    editor,
    onStartEdit,
    onCancelEdit,
    editAriaLabel,
    multiline = false,
    readOnly = false,
    disabled = false,
}: {
    label: string;
    value: ReactNode;
    renderInteractiveValue?: (onEdit: () => void, disabled: boolean, buttonRef: RefObject<HTMLButtonElement>) => ReactNode;
    leading?: ReactNode;
    muted?: boolean;
    editing: boolean;
    editorRef: RefObject<HTMLDivElement | null>;
    editor: ReactNode;
    onStartEdit: () => void;
    onCancelEdit: () => void;
    editAriaLabel?: string;
    multiline?: boolean;
    readOnly?: boolean;
    disabled?: boolean;
}) {
    const trigger = useRef<HTMLButtonElement>(null);
    const wasEditing = useRef(false);
    const restoreKeyboardFocus = useRef(false);
    useEffect(() => {
        const closed = wasEditing.current && !editing;
        wasEditing.current = editing;
        if (editing || disabled || (!closed && !restoreKeyboardFocus.current)) return;
        const frame = requestAnimationFrame(() => {
            if (restoreKeyboardFocus.current || document.activeElement === document.body) trigger.current?.focus();
            restoreKeyboardFocus.current = false;
        });
        return () => cancelAnimationFrame(frame);
    }, [editing, disabled]);
    return (
        <div className={`${PROJECT_SIDEBAR_FIELD_ROW_CLASS} ${multiline ? '!h-auto min-h-[28px] !items-start' : ''}`}>
            <span className={`${PROJECT_SIDEBAR_FIELD_LABEL_CLASS} ${multiline ? 'flex min-h-[28px] items-center' : ''}`}>{label}</span>
            {readOnly ? (
                <div className={`flex w-full min-w-0 gap-1 px-2 ${multiline ? 'min-h-6 items-start py-0.5' : 'h-6 items-center'}`}>
                    {projectSidebarMirrorLeading(leading)}
                    <span className={`${sidebarFieldValueTextClass(muted)} ${multiline ? 'whitespace-pre-wrap break-words leading-6' : ''}`}>{muted ? <PropertyEmptyValue field={label} readOnly={readOnly} action={multiline ? '填写' : '选择'} /> : value}</span>
                </div>
            ) : editing ? (
                <SidebarFieldEditor
                    ref={editorRef as RefObject<HTMLDivElement>}
                    className={`${multiline ? '!h-auto min-h-[28px]' : '!h-[28px]'} !w-full min-w-0`}
                    innerClassName={multiline ? '!h-auto min-h-6 items-start !rounded-md !py-0 !px-2' : '!px-2'}
                >
                    <div
                        className={`w-full min-w-0 ${disabled ? 'pointer-events-none' : ''}`}
                        onKeyDownCapture={event => { if (event.key === 'Escape' && !event.nativeEvent.isComposing) restoreKeyboardFocus.current = true; }}
                        onKeyDown={(event) => {
                            if (event.key === 'Escape' && !event.nativeEvent.isComposing) {
                                event.preventDefault(); event.stopPropagation(); onCancelEdit();
                            }
                        }}
                    >
                        {editor}
                    </div>
                </SidebarFieldEditor>
            ) : renderInteractiveValue ? (
                <div className={`property-value-surface flex h-6 w-full min-w-0 items-center gap-1 rounded-full px-2 ${disabled ? '' : 'property-value-interactive hover:bg-[var(--color-cmpt-button-soft)]'}`}>
                    {projectSidebarMirrorLeading(leading)}
                    {renderInteractiveValue(onStartEdit, disabled, trigger)}
                </div>
            ) : (
                <SidebarFieldTrigger
                    buttonRef={trigger}
                    aria-label={editAriaLabel ?? `编辑${label}`}
                    className={`${multiline ? '!h-auto min-h-[28px]' : '!h-[28px]'} !w-full min-w-0`}
                    innerClassName={multiline ? '!h-auto min-h-6 items-start !rounded-md !py-1 !px-2' : '!px-2'}
                    readOnly={disabled}
                    onClick={onStartEdit}
                >
                    {projectSidebarMirrorLeading(leading)}
                    <span className={`${sidebarFieldValueTextClass(muted)} ${multiline ? 'whitespace-pre-wrap break-words leading-6' : ''}`}>{muted ? <PropertyEmptyValue field={label} readOnly={readOnly} action={multiline ? '填写' : '选择'} /> : value}</span>
                </SidebarFieldTrigger>
            )}
        </div>
    );
}
