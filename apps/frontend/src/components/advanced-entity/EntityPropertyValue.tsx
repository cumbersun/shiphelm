import type { ReactNode } from 'react';

/** 列表单元格字号：与表格普通单元格一致（13px / 常规字重），见 docs/design/tables.md。 */
const LIST_VALUE_TEXT_CLASS = 'min-w-0 truncate select-none text-[13px] font-normal leading-[18px] text-[var(--color-text-text-primary)]';
const LIST_MUTED_TEXT_CLASS = 'min-w-0 truncate select-none text-[13px] font-normal leading-[18px] text-[var(--color-text-text-tertiary)]';

/** Read-only list value: icon + text, typography follows table body cells. */
export function EntityPropertyValue({ icon, children, empty = false }: { icon?: ReactNode; children?: ReactNode; empty?: boolean }) {
    return <span className={`inline-flex max-w-full min-w-0 items-center align-middle gap-2 ${empty ? LIST_MUTED_TEXT_CLASS : LIST_VALUE_TEXT_CLASS}`}>
        {!empty && icon}<span className="min-w-0 truncate">{empty ? '—' : children}</span>
    </span>;
}
