import type { ReactNode } from 'react';
import { PageHeader } from '@/ui/PageHeader';
import '../workbenchBoard.css';

function WorkbenchCalendarIcon() {
    return (
        <svg className="size-4 shrink-0 text-[var(--color-icon-icon-tertiary)]" viewBox="0 0 20 20" fill="none" aria-hidden="true">
            <path d="M7.41699 3.41667H12.583V2.10156H14.0837V3.41667H16.6667C17.0809 3.41667 17.417 3.75278 17.417 4.16699V16.667C17.417 17.0812 17.0809 17.4173 16.6667 17.4173H3.33333C2.91914 17.4173 2.58304 17.0812 2.58301 16.667V4.16699C2.58301 3.75278 2.91912 3.41667 3.33333 3.41667H5.91634V2.10156H7.41699V3.41667ZM4.08366 15.9167H15.9163V4.91732H14.0837V6.26823H12.583V4.91732H7.41699V6.26823H5.91634V4.91732H4.08366V15.9167ZM13.3333 14.084H6.66667V12.5833H13.3333V14.084Z" fill="currentColor" />
        </svg>
    );
}

/** The route fallback and loaded workbench share the same geometry and theme. */
export function WorkbenchPageFrame({ children, actions }: { children: ReactNode; actions?: ReactNode }) {
    const dateLabel = new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: 'long', day: 'numeric' }).format(new Date()).replace(/([年月日])/g, ' $1 ').trim();
    return (
        <div className="workbench-page flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
            <div className="workbench-page-surface">
                <PageHeader
                    title="我的工作"
                    icon={null}
                    showIcon={false}
                    variant="management"
                    className="workbench-page-header !h-[44px] !bg-transparent !pb-0 !pt-3"
                    actions={<div className="flex h-8 items-center gap-1.5 whitespace-nowrap px-4 text-[14px] font-normal text-[var(--color-text-text-primary)]"><WorkbenchCalendarIcon />{dateLabel}{actions}</div>}
                />
                <main className="workbench-page-body min-h-0 flex-1 overflow-hidden">
                    <section className="workbench-board-surface flex h-full min-h-0 min-w-0 flex-col">
                        {children}
                    </section>
                </main>
            </div>
        </div>
    );
}
