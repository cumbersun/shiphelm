/**
 * @file src/views/project-space/project-manage/create/projectCreateOptions.tsx
 * @module project-space/project-manage
 * @description 新建项目状态语义图标（枚举选项由 GET /api/enums?entityType=project 提供）。
 * @owner miquel-fe
 */
import { CheckCircle2, Clock3, XCircle } from 'lucide-react';
import { normalizeProjectEnumKey } from '../projectEnumModel';

const PROJECT_STATUS_ICON_CLASS = 'size-[14px] shrink-0';

function ProjectApprovedStatusIcon() {
    return (
        <svg
            viewBox="0 0 20 20"
            fill="none"
            className={PROJECT_STATUS_ICON_CLASS}
            aria-hidden
            xmlns="http://www.w3.org/2000/svg"
        >
            <path d="M12.0833 9.16667H7.91667V7.66683H12.0833V9.16667Z" fill="#0068FF" />
            <path d="M12.0833 6.66667H7.91667V5.16683H12.0833V6.66667Z" fill="#0068FF" />
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M15.8333 1.74968C16.2475 1.74968 16.5837 2.08579 16.5837 2.50001V10.083H17.5C17.9142 10.083 18.2503 10.4191 18.2503 10.8333V17.5C18.2503 17.9142 17.9142 18.2503 17.5 18.2503H2.5C2.08579 18.2503 1.74968 17.9142 1.74968 17.5V10.8333C1.74968 10.4191 2.08579 10.083 2.5 10.083H3.41634V2.50001C3.41634 2.08579 3.75245 1.74968 4.16667 1.74968H15.8333ZM3.25033 16.7497H16.7497V11.5837H15.0765L13.4147 13.0607C13.2775 13.1826 13.1003 13.2503 12.9167 13.2503H7.08333C6.89974 13.2503 6.72255 13.1826 6.58529 13.0607L4.9235 11.5837H3.25033V16.7497ZM4.91699 10.083H5.20833L5.34424 10.096C5.47798 10.1207 5.60343 10.1812 5.70638 10.2726L7.36817 11.7497H12.6318L14.2936 10.2726L14.4035 10.1921C14.5199 10.1216 14.6539 10.083 14.7917 10.083H15.083V3.25033H4.91699V10.083Z"
                fill="#0068FF"
            />
        </svg>
    );
}

function ProjectPendingApprovalStatusIcon() {
    return (
        <svg
            viewBox="0 0 20 20"
            fill="none"
            className={PROJECT_STATUS_ICON_CLASS}
            aria-hidden
            xmlns="http://www.w3.org/2000/svg"
        >
            <path
                d="M15.8333 1.74968C16.2475 1.74968 16.5837 2.08579 16.5837 2.50001V4.05193C16.5836 4.24822 16.5063 4.43667 16.3688 4.57683L11.0506 10L16.3688 15.4232C16.5063 15.5633 16.5836 15.7518 16.5837 15.9481V17.5C16.5837 17.9142 16.2475 18.2503 15.8333 18.2503H4.16667C3.75245 18.2503 3.41634 17.9142 3.41634 17.5V15.9481C3.41639 15.7518 3.49374 15.5633 3.63118 15.4232L8.94857 10L3.63118 4.57683C3.49374 4.43667 3.41639 4.24822 3.41634 4.05193V2.50001C3.41634 2.08579 3.75245 1.74968 4.16667 1.74968H15.8333ZM4.91699 16.2541V16.7497H15.083V16.2541L10 11.071L4.91699 16.2541ZM4.91699 3.74512L10 8.92823L15.083 3.74512V3.25033H4.91699V3.74512Z"
                fill="#FF9447"
            />
            <path d="M11.6667 5.83334H8.33333L10 7.5L11.6667 5.83334Z" fill="#FF9447" />
            <path d="M12.9167 15.8333H7.08333L10 12.9167L12.9167 15.8333Z" fill="#FF9447" />
        </svg>
    );
}

function ProjectPendingClosureStatusIcon() {
    return (
        <svg
            viewBox="0 0 20 20"
            fill="none"
            className={PROJECT_STATUS_ICON_CLASS}
            aria-hidden
            xmlns="http://www.w3.org/2000/svg"
        >
            <path
                d="M15.8333 1.74966C16.2475 1.74966 16.5837 2.08578 16.5837 2.49999V4.05191C16.5836 4.24821 16.5063 4.43665 16.3688 4.57681L11.0506 9.99999L16.3688 15.4232C16.5063 15.5633 16.5836 15.7518 16.5837 15.9481V17.5C16.5837 17.9142 16.2475 18.2503 15.8333 18.2503H4.16667C3.75245 18.2503 3.41634 17.9142 3.41634 17.5V15.9481C3.41639 15.7518 3.49374 15.5633 3.63118 15.4232L8.94857 9.99999L3.63118 4.57681C3.49374 4.43665 3.41639 4.24821 3.41634 4.05191V2.49999C3.41634 2.08578 3.75245 1.74966 4.16667 1.74966H15.8333ZM4.91699 16.2541V16.7497H15.083V16.2541L10 11.071L4.91699 16.2541ZM4.91699 3.74511L10 8.92821L15.083 3.74511V3.25032H4.91699V3.74511Z"
                fill="#FF9447"
            />
            <path d="M11.6667 5.83332H8.33333L10 7.49999L11.6667 5.83332Z" fill="#FF9447" />
            <path d="M12.9167 15.8333H7.08333L10 12.9167L12.9167 15.8333Z" fill="#FF9447" />
        </svg>
    );
}

export function ProjectStatusIcon({ status }: { status: string }) {
    const normalized = normalizeProjectEnumKey(status).toLowerCase();
    const sharedClassName = PROJECT_STATUS_ICON_CLASS;
    if (normalized === 'pending_approval' || normalized === 'pending') {
        return <ProjectPendingApprovalStatusIcon />;
    }
    if (normalized === 'approved') {
        return <ProjectApprovedStatusIcon />;
    }
    if (normalized === 'closed' || normalized === 'completed') {
        return <CheckCircle2 className={`${sharedClassName} text-[var(--color-icon-icon-brand,#1677ff)]`} />;
    }
    if (normalized === 'pending_closure' || normalized === 'pending_close') {
        return <ProjectPendingClosureStatusIcon />;
    }
    if (normalized === 'executing' || normalized === 'in_progress' || normalized === 'verifying') {
        return <Clock3 className={`${sharedClassName} text-[var(--tag-status-success-fg,#2bc235)]`} />;
    }
    if (normalized === 'cancelled' || normalized === 'terminated') {
        return <XCircle className={`${sharedClassName} text-[var(--color-icon-icon-tertiary,#a0a3a7)]`} />;
    }
    return <CheckCircle2 className={`${sharedClassName} text-[var(--color-icon-icon-tertiary,#a0a3a7)]`} />;
}
