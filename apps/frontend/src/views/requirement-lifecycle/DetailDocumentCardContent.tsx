import { DocumentFormatIcon, RequirementDocumentCover, type DocumentCoverSource } from './RequirementDocumentCover';
import { Popover } from 'antd';
import { Avatar as GateAvatar, Tooltip } from '@gate/gate-ui';
import { InlineLoading } from '@/ui/InlineLoading';
import { RequirementDocumentIcon } from './RequirementDocumentIcon';
import './requirementDocumentCard.css';

function DocumentProducerAvatar({
    name,
    avatarUrl,
    userKey,
    avatarOnly = false,
}: {
    name: string;
    avatarUrl?: string;
    userKey?: string;
    avatarOnly?: boolean;
}) {
    const popoverContent = (
        <div className="flex min-w-[160px] items-center gap-2 rounded-[12px] bg-[var(--color-layer-1,var(--app-surface))] px-3 py-2">
            <GateAvatar size={20} src={avatarUrl || null} name={name} rounded autoContrast className="shrink-0">
                {!avatarUrl && name.charAt(0).toUpperCase()}
            </GateAvatar>
            <div className="min-w-0">
                <div className="truncate text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                    {name}
                </div>
                {userKey ? (
                    <div className="mt-0.5 truncate text-[12px] font-normal leading-[1.2] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                        {userKey}
                    </div>
                ) : null}
            </div>
        </div>
    );

    if (avatarOnly) {
        return <Tooltip multiline label={<div className="max-w-[280px] whitespace-normal break-words">
            <div>{name}</div>
            {userKey && <div>{userKey}</div>}
        </div>} events={{ hover: true, focus: true, touch: false }}>
            <span role="img" aria-label={name} tabIndex={0} className="requirement-document-avatar">
                <span aria-hidden="true"><GateAvatar size={16} src={avatarUrl || null} name={name} rounded autoContrast className="shrink-0">
                    {!avatarUrl && name.charAt(0).toUpperCase()}
                </GateAvatar></span>
            </span>
        </Tooltip>;
    }

    return (
        <Popover
            trigger="hover"
            arrow={false}
            content={popoverContent}
            overlayInnerStyle={{ padding: 0, borderRadius: 12, boxShadow: 'none' }}
            mouseEnterDelay={0.15}
        >
            <span className="inline-flex size-[16px] shrink-0 cursor-default items-center justify-center">
                <GateAvatar size={16} src={avatarUrl || null} name={name} rounded autoContrast className="shrink-0">
                    {!avatarUrl && name.charAt(0).toUpperCase()}
                </GateAvatar>
            </span>
        </Popover>
    );
}

function LinkIcon() {
    return (
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
            <path
                d="M6.24 9.76a2.67 2.67 0 0 0 3.78 0l2.12-2.12a2.67 2.67 0 1 0-3.78-3.78L7.7 4.52"
                stroke="currentColor"
                strokeWidth="1.3"
                strokeLinecap="round"
                strokeLinejoin="round"
            />
            <path
                d="M9.76 6.24a2.67 2.67 0 0 0-3.78 0L3.86 8.36a2.67 2.67 0 1 0 3.78 3.78l.66-.66"
                stroke="currentColor"
                strokeWidth="1.3"
                strokeLinecap="round"
                strokeLinejoin="round"
            />
        </svg>
    );
}

/** Shared presentation; each detail page owns its preview, permissions and actions. */
export function DetailDocumentCardContent({
    title, formatLabel, isLink, contextLabel, detailLabel,
    producerName, avatarUrl, userKey, displayTime, fullTime, dateTime, loading,
    compactMeta = false, listRow, cover,
}: {
    title: string;
    formatLabel: string;
    isLink?: boolean;
    contextLabel?: string;
    detailLabel?: string;
    producerName?: string;
    avatarUrl?: string;
    userKey?: string;
    displayTime?: string;
    fullTime?: string;
    dateTime?: string;
    loading?: boolean;
    /** Requirement documents place avatar, node and time on the second line. */
    compactMeta?: boolean;
    listRow?: boolean;
    cover?: DocumentCoverSource;
}) {
    if (listRow) return <>
        <span className="doc-row-format" title={formatLabel}><DocumentFormatIcon format={formatLabel} size={18} /></span>
        <span className="doc-row-title" title={title}>{title}</span>
        {producerName && <DocumentProducerAvatar name={producerName} avatarUrl={avatarUrl} userKey={userKey} avatarOnly />}
        {displayTime && <time className="doc-row-time" title={fullTime} dateTime={dateTime}>{displayTime}</time>}
    </>;
    const footer = <span className={`requirement-document-footer${compactMeta ? ' requirement-document-footer-compact' : ''}`}>
        {producerName && <span className="requirement-document-author">
            <DocumentProducerAvatar name={producerName} avatarUrl={avatarUrl} userKey={userKey} avatarOnly={compactMeta} />
            {!compactMeta && <span className="requirement-document-author-name" title={producerName}>{producerName}</span>}
        </span>}
        {compactMeta && contextLabel && <span className="requirement-document-node" title={contextLabel}>{contextLabel}</span>}
        {loading && <span className="requirement-document-progress"><InlineLoading /></span>}
        {displayTime && <time title={fullTime} aria-label={fullTime} dateTime={dateTime}>{displayTime}</time>}
    </span>;
    return <>
        <RequirementDocumentCover format={formatLabel} {...cover} />
        <span className="requirement-document-header">
            <span className="requirement-document-type" aria-hidden="true">
                {isLink ? <LinkIcon /> : <RequirementDocumentIcon />}
                <span>{formatLabel}</span>
            </span>
            <span className="requirement-document-info">
                <span className="requirement-document-title" title={title}>{title}</span>
                {!compactMeta && (contextLabel || detailLabel) && <span className="requirement-document-context">
                    {contextLabel && <span className="requirement-document-node" title={contextLabel}>{contextLabel}</span>}
                    {detailLabel && <span className="requirement-document-detail">{detailLabel}</span>}
                </span>}
                {compactMeta && footer}
            </span>
        </span>
        {!compactMeta && footer}
    </>;
}
