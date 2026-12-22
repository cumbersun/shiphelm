import type { FieldDoc } from './eventFieldDocs';

/**
 * 字段表：字段名 · 中文名 · 说明。
 *
 * 事件详情抽屉与开发者说明共用。用表格而不是散文——接收方是拿着这一页写解析代码的，
 * 需要逐行对照，一段话里混着十个字段名没法对照。
 */
export function FieldTable({ rows, emptyText = '这类对象没有这一块。' }: { rows: FieldDoc[]; emptyText?: string }) {
    if (rows.length === 0) {
        return <p className="m-0 text-[12px] leading-5 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{emptyText}</p>;
    }
    return (
        <div className="overflow-x-auto rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))]">
            <table className="w-full border-collapse text-[12px] leading-5">
                <tbody>
                    {rows.map((row) => (
                        <tr
                            key={row.name}
                            className="border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] align-top last:border-b-0"
                        >
                            <td className="w-[38%] min-w-[150px] p-2">
                                <code className="font-mono text-[11px] text-[var(--color-text-text-primary,var(--app-text))]">{row.name}</code>
                                <div className="mt-0.5 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{row.label}</div>
                            </td>
                            <td className="p-2 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{row.desc}</td>
                        </tr>
                    ))}
                </tbody>
            </table>
        </div>
    );
}
