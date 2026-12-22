import { Skeleton } from '@gate/gate-ui';
import { BOARD_COLUMNS } from './boardModel';
import { WorkbenchPageFrame } from './WorkbenchPageFrame';

export function WorkbenchBoardSkeleton() {
    return (
        <div className="workbench-board-frame min-h-0 flex-1 overflow-hidden" aria-busy="true"><div className="h-full overflow-x-auto overflow-y-hidden"><div className="workbench-board-grid grid h-full min-w-[1080px] grid-cols-4 overflow-hidden box-border">
            {BOARD_COLUMNS.map(({ status, label }) => (
                <section key={status} aria-label={label} className="workbench-lane relative flex min-h-0 flex-col rounded-[12px] border-0 bg-[var(--workbench-lane-background)]">
                    <header data-status={status} className="workbench-lane-header flex h-[42px] min-h-[42px] shrink-0 items-center gap-2 border-0">
                        <span aria-hidden="true" className="workbench-lane-status-dot" />
                        <span className="text-[14px] font-semibold text-[var(--color-text-text-primary)]">{label}</span>
                        <Skeleton w={20} h={20} radius={99} />
                    </header>
                    <div className="workbench-lane-content min-h-0 space-y-4 overflow-hidden" aria-hidden="true">
                        {[0, 1, 2].map((item) => (
                            <div key={item}>
                                <div className="workbench-group-segment workbench-group-heading flex h-[32px] items-center px-2">
                                    <Skeleton w={96} h={16} />
                                </div>
                                <div className="workbench-group-segment workbench-group-card" data-group-end="true">
                                    <div className="flex h-[76px] flex-col justify-between rounded-[8px] outline outline-1 -outline-offset-1 outline-[var(--color-line-divider-strong)] bg-[var(--workbench-card-background)] px-2 pb-3 pt-2">
                                        <Skeleton w="65%" h={18} />
                                        <div className="flex items-center gap-2">
                                            <Skeleton w={36} h={20} radius={99} />
                                            <Skeleton w={28} h={20} radius={99} />
                                            <Skeleton w={80} h={20} radius={99} />
                                        </div>
                                    </div>
                                </div>
                            </div>
                        ))}
                    </div>
                </section>
            ))}
        </div></div></div>
    );
}

export function WorkbenchPageSkeleton() {
    return (
        <WorkbenchPageFrame>
            <div className="flex h-10 shrink-0 items-center gap-6" aria-hidden="true">
                {[0, 1, 2].map(item => <Skeleton key={item} w={28} h={18} />)}
            </div>
            <WorkbenchBoardSkeleton />
        </WorkbenchPageFrame>
    );
}
