import type { ReactNode } from 'react';

/**
 * 任务状态图标（Figma 1218:124202 Select_V5）。
 *
 * 全部为 Figma 导出的原始 SVG path 与 viewBox，未做重绘；图标框固定 20px，
 * 内部 union 按设计稿 inset 定位 —— 与 `views/project-space/detail-sidebar/icons.tsx` 同一套做法。
 *
 * fill 保留设计稿原值而不是 currentColor：这三个颜色是状态语义的一部分
 * （绿=进行中 / 橙=待处理 / 灰=已完成），不跟随所在容器的文字色。
 */

function IconFrame({ inset, children }: { inset: string; children: ReactNode }) {
    return (
        <span className="relative block size-5 shrink-0 overflow-hidden">
            <span className="absolute block" style={{ inset }}>
                {children}
            </span>
        </span>
    );
}

/** icon_twap（1218:124206）— 进行中 */
export function WorkItemInProgressIcon() {
    return (
        <IconFrame inset="8.33%">
            <svg viewBox="0 0 16.6667 16.6667" fill="none" preserveAspectRatio="none" className="block size-full" aria-hidden>
                <path d="M15.1668 8.33333C15.1667 4.55954 12.1072 1.50065 8.33333 1.50065C4.55965 1.50083 1.50083 4.55965 1.50065 8.33333C1.50065 12.1072 4.55954 15.1667 8.33333 15.1668C12.1073 15.1668 15.1668 12.1073 15.1668 8.33333ZM16.6667 8.33333C16.6667 12.9357 12.9357 16.6667 8.33333 16.6667C3.73111 16.6665 0 12.9356 0 8.33333C0.000176084 3.73122 3.73122 0.00017608 8.33333 0C12.9356 0 16.6665 3.73111 16.6667 8.33333Z" fill="#2BC235" />
                <path d="M9.08366 4.79167V8.69792L11.6732 10.0041L10.9977 11.3436L7.99561 9.82992C7.74278 9.70242 7.58301 9.44331 7.58301 9.16016V4.79167H9.08366Z" fill="#2BC235" />
            </svg>
        </IconFrame>
    );
}

/** icon_crypto_calendar（1218:124217）— 待处理 */
export function WorkItemPendingIcon() {
    return (
        <IconFrame inset="8.33% 12.92% 12.92% 12.92%">
            <svg viewBox="0 0 14.834 15.7503" fill="none" preserveAspectRatio="none" className="block size-full" aria-hidden>
                <path d="M4.83398 1.74967H10V0H11.5007V1.74967H14.0007C14.4606 1.74985 14.8338 2.12302 14.834 2.58301V14.917C14.8338 15.377 14.4606 15.7501 14.0007 15.7503H0.833333C0.373358 15.7501 0.000175768 15.377 0 14.917V2.58301C0.000176125 2.12304 0.373346 1.74985 0.833333 1.74967H3.33333V0H4.83398V1.74967ZM1.50065 14.2497H13.3333V3.25033H1.50065V14.2497ZM8.16732 8.88672L10.481 9.50684L10.2865 10.2319L10.0928 10.9562L7.22249 10.1872L6.66667 10.0382V5.45817H8.16732V8.88672Z" fill="#FF9447" />
            </svg>
        </IconFrame>
    );
}

/** icon_circlefilled_success_line（1218:124227）— 已完成 */
export function WorkItemCompletedIcon() {
    return (
        <IconFrame inset="8.33%">
            <svg viewBox="0 0 16.6667 16.6667" fill="none" preserveAspectRatio="none" className="block size-full" aria-hidden>
                <path d="M13.1291 6.32731L8.12012 11.3354C7.82724 11.6283 7.35182 11.6283 7.05892 11.3354L3.99984 8.27637L5.06104 7.21517L7.58952 9.74365L12.0679 5.26611L13.1291 6.32731Z" fill="#84888C" />
                <path d="M8.33333 0C12.9357 0 16.6667 3.73096 16.6667 8.33333C16.6667 12.9357 12.9357 16.6667 8.33333 16.6667C3.73096 16.6667 0 12.9357 0 8.33333C0 3.73096 3.73096 0 8.33333 0ZM8.33333 1.49984C4.55939 1.49984 1.49984 4.55939 1.49984 8.33333C1.49984 12.1073 4.55939 15.1668 8.33333 15.1668C12.1073 15.1668 15.1668 12.1073 15.1668 8.33333C15.1668 4.55939 12.1073 1.49984 8.33333 1.49984Z" fill="#84888C" />
            </svg>
        </IconFrame>
    );
}
