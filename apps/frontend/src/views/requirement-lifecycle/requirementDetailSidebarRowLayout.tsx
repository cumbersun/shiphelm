import { useFormFieldFeedback } from '@/ui/FormFieldFeedback';
import { Tooltip } from '@gate/gate-ui';
import { PROPERTY_NEUTRAL_ICON_CLASS, PROPERTY_VALUE_TEXT_CLASS, PROPERTY_MUTED_TEXT_CLASS, PROPERTY_OPTION_CLASS, PROPERTY_SEARCH_CLASS } from '@/ui/propertyPresentation';
import '@/ui/propertyDisplay.css';
import { forwardRef, useEffect, useRef, useImperativeHandle, type Ref, type ReactNode } from 'react';

export const SIDEBAR_FIELD_LABEL_CLASS = 'flex h-6 w-[72px] shrink-0 items-center text-[11px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]';

export const SIDEBAR_ROW_OUTER_CLASS = 'flex h-[28px] w-full min-w-0 items-center px-0';

export const SIDEBAR_FIELD_LEADING_CLASS =
    `flex size-4 shrink-0 items-center justify-center [&>svg]:!size-4 [&>svg]:shrink-0 [&>span]:!size-4 ${PROPERTY_NEUTRAL_ICON_CLASS}`;

export const SIDEBAR_FIELD_VALUE_TEXT_CLASS = PROPERTY_VALUE_TEXT_CLASS;

export const SIDEBAR_FIELD_VALUE_TEXT_MUTED_CLASS = PROPERTY_MUTED_TEXT_CLASS;

export function sidebarFieldValueTextClass(muted?: boolean) {
    return muted ? SIDEBAR_FIELD_VALUE_TEXT_MUTED_CLASS : SIDEBAR_FIELD_VALUE_TEXT_CLASS;
}

/** leading icon (size-4) + gap-1，与 mirror 层文案起始对齐 */
export const SIDEBAR_FIELD_MIRROR_INPUT_OFFSET = '!pl-5';

/** 编辑态 Input 仅显示 caret，可见文案由 mirror 层展示 */
export const SIDEBAR_FIELD_MIRROR_INPUT_WRAPPER_CLASS = '!h-full !min-h-0 !flex !items-center !py-0';

const SIDEBAR_FIELD_MIRROR_INPUT_BASE_CLASS =
    '!h-auto !min-h-0 !rounded-none !border-0 !bg-transparent !pr-1 !py-0 !select-text !text-[12px] !font-normal !leading-[16px] !text-transparent !caret-[var(--color-text-text-primary,#070808)] !shadow-none placeholder:!text-transparent';

export const SIDEBAR_FIELD_MIRROR_INPUT_CLASS =
    `${SIDEBAR_FIELD_MIRROR_INPUT_OFFSET} ${SIDEBAR_FIELD_MIRROR_INPUT_BASE_CLASS}`;

/** 无 leading 图标的 mirror Input，保留 8px 左内边距与 mirror 文案左缘对齐 */
export const SIDEBAR_FIELD_MIRROR_INPUT_CLASS_NO_LEADING =
    `!pl-2 ${SIDEBAR_FIELD_MIRROR_INPUT_BASE_CLASS}`;

/** 编辑态 Select 仅负责交互，可见文案由 mirror 层展示，与非编辑态一致 */
export const SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS =
    '!h-6 !min-h-6 !rounded-full !border-0 !bg-transparent !p-0 !select-none !text-transparent !caret-transparent !shadow-none placeholder:!text-transparent [&::selection]:!bg-transparent';

/** mirror Select wrapper：与 GateSelect renderValue 分支一致，强制 input 字色透明且不可选中 */
export const SIDEBAR_MIRROR_SELECT_WRAPPER_CLASS =
    '[--gui-input-active-c:transparent] [--gui-input-c:transparent] [--gui-input-disabled-c:transparent] [--gui-input-hover-c:transparent] [--gui-input-invalid-c:transparent] [--gui-select-pressed-c:transparent] !select-none';

/** mirror Select 根节点：撑满行高，隐藏 GateSelect valueOverlay / 自绘 value，避免与 mirror 层重影 */
export const SIDEBAR_MIRROR_SELECT_ROOT_CLASS =
    'h-full w-full select-none [&_[class*="gui_select"]]:!h-full [&_[class*="targetWrapper"]]:!select-none [&_[class*="valueOverlay"]]:!hidden [&_input]:!select-none [&_input]:!text-transparent [&_input]:!caret-transparent [&_input::selection]:!bg-transparent';

/** mirror Select 统一 props：走 renderValue 分支以启用 wrapper 透明 token，但不渲染第二层文案 */
export const SIDEBAR_MIRROR_SELECT_RENDER_VALUE = () => null;

export const SIDEBAR_SELECT_OPTION_HEIGHT = 32;
export const SIDEBAR_SELECT_OPTION_HEIGHT_CLASS = '!min-h-8 !py-0';
export const SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS = PROPERTY_SEARCH_CLASS;
export const SIDEBAR_SELECT_OPTION_CLASS = PROPERTY_OPTION_CLASS;

/** 侧边栏灰色字段标签（类型 / 创建 / 上线 / 主导等） */
export const SIDEBAR_FIELD_TAG_CLASS =
    'shrink-0 rounded-[2px] px-1 py-0.5 text-[12px] leading-[1.3] text-left text-[var(--color-text-text-secondary,#84888c)] transition-colors';

export function sidebarRowInnerClass({
    interactive = false,
    editing = false,
    withClear = false,
    className,
}: {
    interactive?: boolean;
    editing?: boolean;
    withClear?: boolean;
    className?: string;
} = {}) {
    return [
        'property-value-surface flex h-6 min-w-0 flex-1 select-none items-center gap-1 rounded-full px-2',
        editing ? 'property-value-editing relative bg-[var(--color-cmpt-button-soft,#f5f6f7)]' : '',
        interactive ? 'property-value-interactive transition-colors hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]' : '',
        withClear ? 'pr-3' : '',
        className,
    ].filter(Boolean).join(' ');
}

export const SidebarFieldRow = forwardRef<HTMLDivElement, {
    children: ReactNode;
    className?: string;
}>(function SidebarFieldRow({ children, className }, ref) {
    return (
        <div ref={ref} className={[SIDEBAR_ROW_OUTER_CLASS, className].filter(Boolean).join(' ')}>
            {children}
        </div>
    );
});

export function SidebarFieldTrigger({
    readOnly,
    editable,
    onClick,
    onFocus,
    onBlur,
    children,
    className,
    innerClassName,
    label,
    'aria-label': ariaLabel,
    buttonRef,
    hint,
}: {
    readOnly?: boolean;
    editable?: boolean;
    onClick?: () => void;
    onFocus?: () => void;
    onBlur?: () => void;
    children: ReactNode;
    className?: string;
    innerClassName?: string;
    label?: ReactNode;
    'aria-label'?: string;
    buttonRef?: Ref<HTMLButtonElement>;
    hint?: string;
}) {
    const fieldFeedback = useFormFieldFeedback();
    const isInteractive = !readOnly && (editable ?? true);
    const trigger = (
        <button
            type="button"
            {...fieldFeedback}
            aria-label={ariaLabel ?? (typeof label === 'string' ? `编辑${label}` : undefined)}
            ref={buttonRef}
            data-sidebar-field-trigger=""
            disabled={!isInteractive}
            className={[
                SIDEBAR_ROW_OUTER_CLASS,
                'border-0 bg-transparent p-0 text-left select-none focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-secondary)]',
                isInteractive ? 'group/sidebar-field cursor-pointer' : 'cursor-default',
                className,
            ].filter(Boolean).join(' ')}
            onClick={isInteractive ? onClick : undefined}
            onFocus={isInteractive ? onFocus : undefined}
            onBlur={isInteractive ? onBlur : undefined}
        >
            {label ? <span data-sidebar-field-label="" className="flex h-6 w-[72px] shrink-0 items-center property-label">{label}</span> : null}
            <span data-form-field-value="" className={sidebarRowInnerClass({ interactive: isInteractive, className: innerClassName })}>
                {children}
            </span>
        </button>
    );
    return hint ? <Tooltip label={hint} events={{ hover: true, focus: true, touch: false }} withinPortal zIndex={1400}>{trigger}</Tooltip> : trigger;
}

/** mirror 层复刻 trigger 的 icon + 文案；Select 透明铺满仅接管点击 */
export function SidebarFieldSelectSlot({
    leading,
    label,
    labelClassName,
    mirror,
    hideMirror,
    overlayFullBleed,
    children,
}: {
    leading: ReactNode;
    label?: ReactNode;
    labelClassName?: string;
    mirror?: ReactNode;
    hideMirror?: boolean;
    overlayFullBleed?: boolean;
    children: ReactNode;
}) {
    const mirrorContent = mirror ?? (label != null ? (
        <span className={labelClassName ?? SIDEBAR_FIELD_VALUE_TEXT_CLASS}>{label}</span>
    ) : null);

    const mirrorRow = (
        <span className="pointer-events-none relative z-[2] flex min-w-0 flex-1 select-none items-center gap-1 overflow-hidden">
            {leading}
            {mirrorContent}
        </span>
    );

    // Gate custom targets introduce an otherwise empty wrapper; stretch it so the trigger remains clickable.
    const overlay = (
        <div className="absolute inset-0 z-[1] flex min-w-0 select-none items-center [&>div]:h-full [&>div]:w-full [&_*]:!select-none">
            {children}
        </div>
    );

    if (overlayFullBleed) {
        return (
            <>
                {hideMirror ? null : mirrorRow}
                {overlay}
            </>
        );
    }

    return (
        <div className="relative min-w-0 flex-1">
            {hideMirror ? null : mirrorRow}
            {overlay}
        </div>
    );
}

export const SidebarFieldEditor = forwardRef<HTMLDivElement, {
    children: ReactNode;
    className?: string;
    innerClassName?: string;
    withClear?: boolean;
    label?: ReactNode;
    onCancel?: () => void;
}>(function SidebarFieldEditor({ children, className, innerClassName, withClear, label, onCancel }, ref) {
    const localRef = useRef<HTMLDivElement>(null);
    useImperativeHandle(ref, () => localRef.current!, []);
    useEffect(() => {
        // Gate Select opened programmatically does not focus its trigger.
        const frame = requestAnimationFrame(() => {
            if (document.activeElement === document.body) localRef.current?.querySelector<HTMLInputElement>('input, button')?.focus();
        });
        return () => cancelAnimationFrame(frame);
    }, []);
    return (
        <SidebarFieldRow ref={localRef} className={className}>
            {label ? <span data-sidebar-field-label="" className="flex h-6 w-[72px] shrink-0 items-center property-label">{label}</span> : null}
            <div
                data-editing=""
                data-form-field-value=""
                onKeyDownCapture={(event) => {
                    if (event.key !== 'Escape' || event.nativeEvent.isComposing || !onCancel) return;
                    event.preventDefault();
                    event.stopPropagation();
                    onCancel();
                }}
                onKeyDown={(event) => {
                    // Existing consumers own their cancellation; keep Escape inside the editor.
                    if (!onCancel && event.key === 'Escape' && !event.nativeEvent.isComposing) {
                        event.preventDefault();
                        event.stopPropagation();
                    }
                }}
                className={sidebarRowInnerClass({ editing: true, withClear, className: `group/sidebar-field ${innerClassName ?? ''}` })}
            >
                {children}
            </div>
        </SidebarFieldRow>
    );
});
