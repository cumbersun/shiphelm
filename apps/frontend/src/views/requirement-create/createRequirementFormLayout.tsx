import { Input as GateInput, type InputProps as GateInputProps } from '@gate/gate-ui';
export const REQUIREMENT_CREATE_HEADER_CLASS_NAME = 'requirement-create-header flex h-[58px] w-full shrink-0 items-center gap-4 border-0 border-b border-solid border-[var(--color-line-border-subtle,#f2f3f4)] bg-[var(--color-layer-1,var(--app-surface))] px-8';
export const REQUIREMENT_CREATE_TITLE_CLASS_NAME = 'm-0 min-w-0 flex-1 text-[16px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]';
export const REQUIREMENT_CREATE_FOOTER_CLASS_NAME = 'requirement-create-footer flex w-full shrink-0 items-center justify-end gap-3 bg-[var(--color-layer-1,var(--app-surface))] pt-4 pr-6 pb-8';
export const REQUIREMENT_CREATE_BODY_CLASS_NAME = 'requirement-create-body min-h-0 flex-1 overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))] px-6';
export const REQUIREMENT_CREATE_LEFT_CLASS_NAME = 'flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden pt-6';
export const REQUIREMENT_CREATE_LEFT_SCROLL_CLASS_NAME = 'min-h-0 flex-1 overflow-y-auto overflow-x-hidden';

type CountedInputProps = GateInputProps & {
    maxLength: number;
};

export function CountedInput({ value, maxLength, ...props }: CountedInputProps) {
    const text = value == null ? '' : String(value);
    return (
        <GateInput
            {...props}
            value={value}
            maxLength={maxLength}
            rightSection={(
                <span className="pointer-events-none whitespace-nowrap text-[12px] leading-none text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {text.length} / {maxLength}
                </span>
            )}
        />
    );
}
