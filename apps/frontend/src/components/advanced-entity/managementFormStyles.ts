import type { CSSProperties } from 'react';

export const MANAGEMENT_FORM_CLASS_NAME = [
    'flex min-h-0 flex-1 flex-col',
    '[&_.ant-form-item]:mb-6',
    '[&_.ant-form-item-label]:!overflow-visible',
    '[&_.ant-form-item-label]:!pb-1',
    '[&_.ant-form-item-label>label]:!h-auto',
    '[&_.ant-form-item-label>label]:!text-[14px]',
    '[&_.ant-form-item-label>label]:!font-normal',
    '[&_.ant-form-item-label>label]:!leading-5',
    '[&_.ant-form-item-label>label]:!text-[var(--color-text-text-primary,var(--app-text))]',
    '[&_.ant-form-item-explain-error]:!mt-1',
    '[&_.ant-form-item-explain-error]:!text-[12px]',
    '[&_.ant-form-item-extra]:!mt-1',
    '[&_.ant-form-item-extra]:!text-[12px]',
].join(' ');

export const MANAGEMENT_FORM_HEADER_CLASS_NAME =
    'flex h-16 shrink-0 items-center px-8';

export const MANAGEMENT_FORM_TITLE_CLASS_NAME =
    'm-0 text-[20px] font-semibold leading-7 text-[var(--color-text-text-primary,var(--app-text))]';

export const MANAGEMENT_FORM_BODY_CLASS_NAME =
    'min-h-0 flex-1 overflow-y-auto overflow-x-hidden px-8 py-6';

export const MANAGEMENT_FORM_FOOTER_CLASS_NAME =
    'flex h-16 shrink-0 items-center justify-end gap-2 bg-[var(--color-bg-primary,var(--app-surface))] px-8';

export const MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES = {
    wrapper: '!w-full',
    input: '!h-10 !w-full !rounded-[6px] !border-0 !bg-[var(--color-cmpt-input,var(--app-surface-alt))] !px-2 !text-[14px] !font-medium !leading-5 !text-[var(--color-text-text-primary,var(--app-text))] placeholder:!font-normal placeholder:!text-[var(--color-text-text-secondary,var(--app-text-secondary))]',
} as const;

export const MANAGEMENT_FORM_COUNTED_INPUT_STYLES = {
    wrapper: { '--gui-input-suffix-px': '36px' } as CSSProperties,
    section: {
        width: 64,
        paddingInlineEnd: 8,
        justifyContent: 'flex-end',
    } as CSSProperties,
} as const;
