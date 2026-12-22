/**
 * 执行页顶部任务栏样式（Figma 6351:125581）。
 *
 * 三处消费：BoardPageV5 的嵌入式预览头、WorkItemExecutionPageV5 的独立页头、
 * CopyPromptButton 自身的图标按钮，集中在此避免几何与 hover 态各写一份。
 */

/** 胶囊容器：28px 图标块上下各留 4px，故高 36。 */
export const HEADER_TOOLBAR_CLASS =
    'flex h-[36px] shrink-0 items-center gap-[8px] rounded-[99px] border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] bg-[var(--color-bg-primary,#fff)] px-[12px] py-[4px]';

/** 图标块：20px 图标 + 4px 内边距，hover 时填底色。 */
export const HEADER_TOOLBAR_ICON_BUTTON_CLASS =
    'flex size-[28px] shrink-0 cursor-pointer items-center justify-center rounded-[4px] border-0 bg-transparent p-[4px] text-[var(--color-icon-icon-secondary,#85888e)] transition-colors hover:bg-[var(--color-cmpt-input,#f5f6f7)] hover:text-[var(--color-text-text-primary,#070808)]';

/** 图标块之间的竖分隔线。 */
export const HEADER_TOOLBAR_DIVIDER_CLASS =
    'h-[20px] w-px shrink-0 bg-[var(--color-line-border-strong,#dfe0e2)]';
