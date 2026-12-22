/** Shared semantic table and scroll boundary; column widths also drive loading placeholders. */
import type { ReactNode } from 'react';
import { ScrollArea } from './scroll-area';
import { cn } from '@/lib/utils';
export function DataTable({ label, columns, widths, children, className, headerContent }: { headerContent?: ReactNode[]; label: string; columns: string[]; widths: readonly (string | number | null)[]; children: ReactNode; className?: string }) {
    return <ScrollArea label={label} horizontal className="table-wrap"><table className={cn('data-table', className)}>
        <colgroup>{widths.map((width, i) => <col key={i} style={width ? { width } : undefined} />)}</colgroup>
        <thead><tr>{columns.map((column, i) => <th key={column} scope="col">{headerContent?.[i] ?? column}</th>)}</tr></thead><tbody>{children}</tbody>
    </table></ScrollArea>;
}
