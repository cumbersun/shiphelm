import { Button, Select } from '@gate/gate-ui';
import { useEffect, useRef, type ComponentProps, type ReactNode } from 'react';
import { Dialog } from '@/ui';
import { PROPERTY_OPTION_CLASS, PROPERTY_SEARCH_CLASS } from '@/ui/propertyPresentation';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { RequiredFieldLabel } from '@/ui/FormFieldFeedback';
import { DIALOG_CLOSE_BUTTON_CLASS_NAME } from '@/ui/compactDialogStyles';
import '@/ui/dialogCloseButton.css';

/** 管理弹窗输入控件共用的外观，与空间配置其他弹窗的输入框一致。 */
export const ADMIN_FORM_CONTROL_STYLES = {
    input: { borderRadius: 6, background: 'var(--color-cmpt-input)', fontSize: 13, fontWeight: 400 },
} as const;

export const ADMIN_FORM_CONTROL_CLASS_NAME = 'w-full !text-[13px] !font-normal [&_input]:!text-[13px] [&_input]:!font-normal';
export const ADMIN_FORM_SELECT_CLASS_NAMES = { option: PROPERTY_OPTION_CLASS } as const;

/** Fixed configuration forms keep their input and save rules; option presentation follows property menus. */
export function AdminFormSelect({ classNames, renderOption, ...props }: ComponentProps<typeof Select>) {
    const mergeClassNames = (names: Record<string, string | undefined> = {}) => ({
        ...names,
        dropdown: [PROPERTY_SEARCH_CLASS, names.dropdown].filter(Boolean).join(' '),
        option: [PROPERTY_OPTION_CLASS, names.option].filter(Boolean).join(' '),
    });
    return <Select {...props}
        classNames={typeof classNames === 'function'
            ? (...args) => mergeClassNames(classNames(...args))
            : mergeClassNames(classNames)}
        renderOption={renderOption ?? (({ option, checked }) => {
            const label = typeof option === 'string' ? option : option.label ?? option.value;
            return <PropertySelectOption checked={checked}><CascaderOptionLabel text={label}>{label}</CascaderOptionLabel></PropertySelectOption>;
        })} />;
}

/** 管理弹窗表单项：标签（必填标识）→ 控件 → 帮助或校验错误；错误显示在字段下方，不用全局通知。 */
export function AdminFormField({ label, required = false, help, error, children }: { label: ReactNode; required?: boolean; help?: ReactNode; error?: string; children: ReactNode }) {
    return (
        <div className="flex flex-col gap-1">
            <div className="text-[13px] font-normal leading-[1.3] text-[var(--color-text-text-primary)]">
                {required ? <RequiredFieldLabel>{label}</RequiredFieldLabel> : label}
            </div>
            {children}
            {error ? (
                <div role="alert" className="text-[12px] leading-[18px] text-[var(--color-text-text-error,var(--color-function-error))]">{error}</div>
            ) : help ? (
                <div className="text-[12px] leading-[18px] text-[var(--color-text-text-tertiary)]">{help}</div>
            ) : null}
        </div>
    );
}

/** 表单项纵向排列，统一间距与输入字号。 */
export const ADMIN_FORM_FIELDS_CLASS_NAME = 'flex flex-col gap-5 pb-2 [&_.mantine-Input-input]:!text-[13px] [&_.mantine-Input-input]:!font-normal';

interface AdminFormDialogProps {
    open: boolean;
    title: string;
    width: number;
    submitText: string;
    submitting?: boolean;
    submitDisabled?: boolean;
    onClose: () => void;
    onSubmit: () => void;
    children: ReactNode;
}

function hasOpenListbox(container: HTMLElement | null) {
    return Array.from(container?.querySelectorAll('[role="listbox"]') ?? [])
        .some((listbox) => listbox.getBoundingClientRect().height > 0);
}

/**
 * 空间配置（业务线、模块、群组、模板）新建/编辑弹窗外壳。
 * 字段校验由调用方负责（错误用 AdminFormField 显示在字段下方），这里只统一 Dialog 结构、尺寸和提交中的关闭限制。
 */
export function AdminFormDialog({
    open,
    title,
    width,
    submitText,
    submitting = false,
    submitDisabled = false,
    onClose,
    onSubmit,
    children,
}: AdminFormDialogProps) {
    const bodyRef = useRef<HTMLDivElement>(null);
    const closeRef = useRef(onClose);
    closeRef.current = onClose;

    // Gate 的 Select/MultiSelect 没有给 Modal 打「下拉展开中」标记，Modal 自带的 Esc 会连表单一起关掉。
    // 改为在捕获阶段先判断：下拉还开着就只让它自己收起，否则才关闭弹窗。
    useEffect(() => {
        if (!open || submitting) return undefined;
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.isComposing) return;
            if (hasOpenListbox(bodyRef.current)) return;
            closeRef.current();
        };
        window.addEventListener('keydown', handleKeyDown, true);
        return () => window.removeEventListener('keydown', handleKeyDown, true);
    }, [open, submitting]);

    return (
        <Dialog open={open} onOpenChange={(nextOpen) => { if (!nextOpen && !submitting) onClose(); }}>
            <Dialog.Content
                type="md"
                title={title}
                withCloseButton
                closeOnClickOutside={!submitting}
                closeOnEscape={false}
                classNames={{ close: DIALOG_CLOSE_BUTTON_CLASS_NAME }}
                styles={{
                    overlay: { background: 'var(--color-bg-mask)' },
                    content: {
                        width,
                        maxWidth: 'calc(100vw - 48px)',
                        maxHeight: 'calc(100vh - 48px)',
                        flex: `0 0 ${width}px`,
                        display: 'flex',
                        flexDirection: 'column',
                        overflow: 'hidden',
                        borderRadius: 12,
                        background: 'var(--color-layer-1)',
                    },
                    header: { padding: '24px 32px 16px', background: 'var(--color-layer-1)' },
                    title: { margin: 0, fontSize: 18, lineHeight: 1.3, fontWeight: 600, color: 'var(--color-text-text-primary)' },
                    body: { minHeight: 0, padding: 0, overflow: 'hidden', display: 'flex', flexDirection: 'column' },
                }}
            >
                <Dialog.Body className="min-h-0 flex-1 overflow-y-auto px-8 pb-2">
                    <div ref={bodyRef}>{children}</div>
                </Dialog.Body>
                <Dialog.Footer className="flex w-full shrink-0 justify-end gap-3 px-8 pb-6 pt-4">
                    <Button type="secondary" size="md" disabled={submitting} onClick={onClose}>
                        取消
                    </Button>
                    <Button type="primary" size="md" loading={submitting} disabled={submitDisabled} onClick={onSubmit}>
                        {submitText}
                    </Button>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    );
}
