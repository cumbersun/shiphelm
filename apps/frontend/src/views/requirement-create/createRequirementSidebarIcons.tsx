import { PropertyLanguageIcon, PropertyProjectIcon } from '@/ui/PropertyIcons';
import type { ReactNode } from 'react';
import type { Priority } from '@/types/requirementWorkflow';

/**
 * 创建需求右侧属性栏图标（Figma 3928:308555）。
 * 20px 图标框 + union inset，保留设计稿四周留白；path 来自 Figma 原始 SVG。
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

/** icon_warning — 优先级 P0（3928:308561，inset 12.92% 8.75%） */
function PriorityWarningIcon() {
    return (
        <IconFrame inset="12.92% 8.75%">
            <svg viewBox="0 0 16.4996 14.834" fill="none" preserveAspectRatio="none" className="block size-full" aria-hidden>
                <path d="M8.24999 10.5005C8.77899 10.5007 9.20766 10.9293 9.20783 11.4583C9.20783 11.9875 8.7791 12.4168 8.24999 12.417C7.72072 12.417 7.29133 11.9876 7.29133 11.4583C7.29151 10.9292 7.72083 10.5005 8.24999 10.5005Z" fill="#F7594B" />
                <path d="M9.00031 9.58415H7.49966V5.5835H9.00031V9.58415Z" fill="#F7594B" />
                <path d="M8.24999 0C8.52075 0.000129965 8.77067 0.146522 8.90347 0.382487L16.4035 13.7158C16.534 13.948 16.5314 14.2321 16.397 14.4621C16.2625 14.692 16.0163 14.8339 15.75 14.834H0.749989C0.483586 14.834 0.236733 14.692 0.102203 14.4621C-0.0321227 14.2321 -0.0340588 13.9479 0.0965064 13.7158L7.59651 0.382487L7.65103 0.298665C7.79155 0.112376 8.01283 9.98665e-07 8.24999 0ZM2.03254 13.3333H14.4674L8.24999 2.27946L2.03254 13.3333Z" fill="#F7594B" />
            </svg>
        </IconFrame>
    );
}

function PriorityBarsIcon({
    left,
    middle,
    right,
}: {
    left: string;
    middle: string;
    right: string;
}) {
    return (
        <svg width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden>
            <rect x="4" y="11" width="2" height="6" rx="1" fill={left} />
            <rect x="9" y="7" width="2" height="10" rx="1" fill={middle} />
            <rect x="14" y="3" width="2" height="14" rx="1" fill={right} />
        </svg>
    );
}

/** 与需求详情优先级下拉一致：P0 三角警示，P1–P3 柱状 */
export function CreateRequirementPriorityIcon({ priority }: { priority: Priority }) {
    if (priority === 'P0') return <PriorityWarningIcon />;
    if (priority === 'P1') {
        return <PriorityBarsIcon left="#F7594B" middle="#F7594B" right="#F7594B" />;
    }
    if (priority === 'P2') {
        return <PriorityBarsIcon left="#FF9447" middle="#FF9447" right="#C4C7CA" />;
    }
    return <PriorityBarsIcon left="#2BC235" middle="#C4C7CA" right="#C4C7CA" />;
}

/** 翻译 */
export function CreateRequirementLanguageIcon({ involved = true }: { involved?: boolean }) { return <PropertyLanguageIcon involved={involved} />; }

/** 所属项目 */
export function CreateRequirementProjectIcon() { return <PropertyProjectIcon />; }
