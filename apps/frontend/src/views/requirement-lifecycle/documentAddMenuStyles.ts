// Shared appearance for requirement and Workflow document-add menus.
export const documentAddMenuStyles = {
    content: 'z-[1600] w-[220px] rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-2 shadow-[0_4px_14px_rgba(0,0,0,0.08)]',
    item: 'flex h-10 w-full items-center gap-3 rounded-[6px] px-2 text-left text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] hover:bg-[var(--color-cmpt-input,#f5f6f7)] disabled:cursor-not-allowed disabled:opacity-40',
    icon: 'inline-flex size-5 shrink-0 items-center justify-center text-[var(--color-text-text-primary,#070808)] [&>svg]:size-5',
};
