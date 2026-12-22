/** Shared spacing for compact management dialogs; the Modal body owns scrolling. */
export const COMPACT_DIALOG_CLASS_NAMES = {
    content: '!flex-none !max-w-[calc(100vw-32px)] !rounded-[12px] !p-0 !bg-[var(--color-bg-primary)]',
    header: '!min-h-0 !px-6 !py-4 !border-x-0 !border-t-0 !border-b !border-solid !border-[var(--color-line-divider-strong)] !bg-[var(--color-bg-primary)]',
    title: '!text-[14px] !font-semibold !leading-5 !text-[var(--color-text-text-primary)]',
    close: '!top-[10px] !right-4 !size-8 !p-0 !cursor-pointer',
    body: '!px-6 !pt-5 !pb-0 !text-[13px]',
};

export const COMPACT_DIALOG_FOOTER_CLASS_NAME = '!m-0 !flex !shrink-0 !items-center !justify-end !gap-2 !px-6 !pt-5 !pb-5 !bg-[var(--color-bg-primary)]';

/** 编辑弹窗关闭按钮：与详情抽屉右上角关闭同规格，见 dialogCloseButton.css。 */
export const DIALOG_CLOSE_BUTTON_CLASS_NAME = 'dialog-close-button';
