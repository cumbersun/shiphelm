import { IconPlus, IconCircleXFilled, IconSelector } from '@/ui/icons';
/** Workbench-aligned atomic styles shared by filter and sort overlays. */
export const ADVANCED_ENTITY_OVERLAY_FIELD_CSS_VARS = [
    '[--gui-input-h:28px]',
    '[--gui-input-fz:14px]',
    '[--gui-input-sm-h:28px]',
    '[--gui-select-h:28px]',
    '[--gui-select-fz:14px]',
    '[--gui-select-sm-h:28px]',
    '[--gui-multiSelect-h:28px]',
].join(' ');

export const ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES = {
    wrapper: ADVANCED_ENTITY_OVERLAY_FIELD_CSS_VARS,
    root: ADVANCED_ENTITY_OVERLAY_FIELD_CSS_VARS,
    input: [
        '!box-border !h-[28px] !min-h-[28px] !max-h-[28px]',
        '!rounded-[6px] !bg-[var(--color-cmpt-input,#f5f6f7)] !px-2',
        '!text-[14px] !font-medium !leading-[1.3]',
        '!text-[var(--color-text-text-primary,#070808)]',
    ].join(' '),
    inputField: '!box-border !h-[28px] !min-h-[28px] !max-h-[28px] !text-[14px] !font-medium !leading-[1.3]',
} as const;

const ADVANCED_ENTITY_OVERLAY_FIELD_STYLE_VARS = {
    ['--gui-input-h' as string]: '28px',
    ['--gui-input-fz' as string]: '14px',
    ['--gui-input-sm-h' as string]: '28px',
    ['--gui-select-h' as string]: '28px',
    ['--gui-select-fz' as string]: '14px',
    ['--gui-select-sm-h' as string]: '28px',
    ['--gui-multiSelect-h' as string]: '28px',
} as const;

export const ADVANCED_ENTITY_OVERLAY_FIELD_STYLES = {
    wrapper: { ...ADVANCED_ENTITY_OVERLAY_FIELD_STYLE_VARS },
    root: { ...ADVANCED_ENTITY_OVERLAY_FIELD_STYLE_VARS, minHeight: 28 },
} as const;

export function AdvancedEntityOverlayPlusIcon() {
    return <IconPlus size={12} className="block" aria-hidden focusable="false" />;
}

export function AdvancedEntityOverlayCloseIcon() {
    return <IconCircleXFilled size={14} className="size-[14px]" aria-hidden focusable="false" />;
}

export function AdvancedEntityOverlayLogicIcon() {
    return <IconSelector width={5} height={8} className="block" aria-hidden focusable="false" />;
}
