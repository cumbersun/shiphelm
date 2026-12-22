import { Form, type FormItemProps } from 'antd';
import {
    cloneElement, createContext, forwardRef, useContext, useImperativeHandle, useRef,
    type AriaAttributes, type ReactElement, type ReactNode,
} from 'react';
import './formFieldFeedback.css';

/** Shared presentation only; values, rules and validation remain owned by antd Form. */
export function RequiredFieldLabel({ children }: { children: ReactNode }) {
    return <span className="form-required-label">{children}<span className="form-required-mark" aria-hidden="true">*</span><span className="sr-only">（必填）</span></span>;
}

const FeedbackContext = createContext<AriaAttributes>({});
export const useFormFieldFeedback = () => useContext(FeedbackContext);

type ControlProps = {
    children: ReactElement<Record<string, unknown>>;
    id?: string;
    'aria-describedby'?: string;
    'aria-required'?: boolean;
    value?: unknown;
    onChange?: (...args: unknown[]) => void;
    fieldName?: FormItemProps['name'];
    revalidateOnChange?: boolean;
    selectedIds?: string[];
    onSelectedIdsChange?: (ids: string[]) => void;
};

const FeedbackControl = forwardRef<{ nativeElement: HTMLDivElement | null; focus: () => void }, ControlProps>(
    function FeedbackControl({ children, id, fieldName, revalidateOnChange, 'aria-describedby': describedBy, 'aria-required': required, ...controlProps }, ref) {
        const { status } = Form.Item.useStatus();
        const form = Form.useFormInstance();
        const root = useRef<HTMLDivElement>(null);
        const invalid = status === 'error';
        const feedback: AriaAttributes = { 'aria-invalid': invalid || undefined, 'aria-describedby': describedBy, 'aria-required': required };
        useImperativeHandle(ref, () => ({
            nativeElement: root.current,
            focus: () => {
                const target = root.current?.querySelector<HTMLElement>('[contenteditable="true"], input:not([disabled]):not([type="hidden"]), textarea:not([disabled])')
                    ?? root.current?.querySelector<HTMLElement>('button:not([disabled]), [tabindex="0"]');
                (target ?? root.current)?.focus({ preventScroll: true });
            },
        }), []);
        return (
            <FeedbackContext.Provider value={feedback}>
                <div ref={root} id={id ? `${id}-field` : undefined} role="group" tabIndex={-1} aria-describedby={describedBy} aria-invalid={invalid || undefined} className="form-field-feedback" data-invalid={invalid || undefined}>
                    {cloneElement(children, { ...controlProps, id, ...feedback, ...(revalidateOnChange ? { onChange: (...args: unknown[]) => {
                        controlProps.onChange?.(...args);
                        if (invalid && fieldName != null) {
                            void form.validateFields([fieldName]).catch(() => {});
                        }
                    } } : {}) })}
                </div>
            </FeedbackContext.Provider>
        );
    },
);

/** Adapts composite controls without replacing their value/onChange or custom trigger contract. */
export function FeedbackFormItem({ children, sidebar = false, className, ...props }: Omit<FormItemProps, 'children'> & { children: ReactElement<Record<string, unknown>>; sidebar?: boolean }) {
    return (
        <Form.Item {...props} validateTrigger={props.validateTrigger ?? props.trigger ?? 'onChange'} className={['form-feedback-item', sidebar ? 'form-feedback-item--sidebar' : '', className].filter(Boolean).join(' ')}>
            <FeedbackControl fieldName={props.name} revalidateOnChange={props.validateTrigger === 'onSubmit'}>{children}</FeedbackControl>
        </Form.Item>
    );
}
