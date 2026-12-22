import { ScrollArea } from '@/components/ui/scroll-area';
import { tableColumns } from '@/lib/table-layout';
import { Skeleton } from '@/components/ui/skeleton';

/** Console page-level loading: structural placeholders, never a centered spinner. */
export function PageSkeleton({
    variant = 'page',
    tableKind = 'members',
}: {
    variant?: 'page' | 'table' | 'detail' | 'app' | 'publication';
    tableKind?: keyof typeof tableColumns;
}) {
    const content =
        variant === 'table' ? (
            <ScrollArea label="列表加载区域" horizontal className="table-wrap">
                <table aria-hidden="true" className={`data-table ${tableKind === 'members' ? 'member-table' : tableKind === 'announcements' ? 'announcement-table' : tableKind === 'announcementAudit' ? 'announcement-audit-table' : tableKind === 'storage' ? 'storage-table' : 'audit-table'}`}>
                    <colgroup>{tableColumns[tableKind].map((width, index) => <col key={index} style={width ? { width } : undefined} />)}</colgroup>
                    <thead><tr>{tableColumns[tableKind].map((_, index) => <th key={index}><Skeleton className="h-4 w-3/4" /></th>)}</tr></thead>
                    <tbody>{[0, 1, 2, 3, 4].map((row) => <tr key={row}>
                        {tableColumns[tableKind].map((_, index) => <td key={index}>
                            <Skeleton className="h-4 w-3/4" />
                        </td>)}
                    </tr>)}</tbody>
                </table>
            </ScrollArea>
        ) : variant === 'publication' ? (
            <div className="announcement-layout"><div className="announcement-article space-y-6"><Skeleton className="h-4 w-20" /><Skeleton className="h-7 w-2/3" /><Skeleton className="h-4 w-1/3" /><Skeleton className="h-16 w-full" /><Skeleton className="h-40 w-full" /></div><div className="space-y-8">{[0,1,2].map((i)=><div className="space-y-4" key={i}><Skeleton className="h-5 w-24" /><Skeleton className="h-20 w-full" /></div>)}</div></div>
        ) : variant === 'detail' ? (
            <div className="space-y-5">
                <div className="space-y-3">{[0, 1, 2, 3, 4].map((item) => <div key={item} className="grid grid-cols-[124px_minmax(0,1fr)] gap-3"><Skeleton className="h-4 w-20" /><Skeleton className="h-5 w-3/4" /></div>)}</div>
                <Skeleton className="h-5 w-20" />
                <div className="space-y-2">{[0, 1, 2].map((item) => <div key={item} className="rounded-md bg-muted/60 p-3">
                    <Skeleton className="mb-2 h-5 w-24" />
                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">{[0, 1].map((side) => <div key={side}><Skeleton className="mb-1 h-4 w-12" /><Skeleton className="h-5 w-3/4" /></div>)}</div>
                </div>)}</div>
            </div>
        ) : (
            <div className="space-y-8">
                <div className="space-y-3">
                    <Skeleton className="h-7 w-36" />
                    <Skeleton className="h-4 w-2/3 max-w-lg" />
                </div>
                <Skeleton className="h-28 w-full rounded-xl" />
                <div className="grid gap-4 lg:grid-cols-3">
                    {[0, 1, 2].map((item) => (
                        <div
                            key={item}
                            className="space-y-5 rounded-xl bg-sidebar p-5"
                        >
                            <Skeleton className="size-9" />
                            <Skeleton className="h-4 w-1/2" />
                            <Skeleton className="h-10 w-full" />
                        </div>
                    ))}
                </div>
            </div>
        );
    return (
        <div role="status" aria-label="正在加载" aria-busy="true">
            <span className="sr-only">正在加载，请稍候</span>
            {variant === 'app' ? (
                <div className="flex min-h-dvh">
                    <div
                        aria-hidden="true"
                        className="hidden w-[208px] shrink-0 space-y-8 bg-sidebar p-5 md:block"
                    >
                        <Skeleton className="h-9 w-full" />
                        {[0, 1, 2, 3].map((item) => (
                            <Skeleton key={item} className="h-8 w-full" />
                        ))}
                    </div>
                    <div className="console-workspace min-w-0 flex-1">
                        <div className="console-header console-page-header flex items-center">
                            <Skeleton className="h-5 w-32" />
                        </div>
                        <div className="console-page-content w-full">
                            {content}
                        </div>
                    </div>
                </div>
            ) : (
                content
            )}
        </div>
    );
}
