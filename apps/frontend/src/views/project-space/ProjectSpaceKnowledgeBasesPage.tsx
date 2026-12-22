import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { KnowledgeCardsSkeleton } from '@/ui/ContentSkeletons';
import { ConcentricRing as Loading } from '@/ui/ConcentricRing';
import { MANAGEMENT_FILTER_SELECT_CLASS_NAMES } from '@/components/advanced-entity/managementListStyles';
import { ManagementTabs } from '@/components/advanced-entity/ManagementTabs';
import { IconRefresh, IconSitemap, IconX } from '@/ui/icons';
import { Alert as GateAlert, Avatar as GateAvatar, Button as GateButton, Input as GateInput, MultiSelect as GateMultiSelect, Select as GateSelect, Tooltip as GateTooltip, showNotification } from '@gate/gate-ui';
import { useEffect, useMemo, useState } from 'react';
import { CreateButton, DangerConfirmDialog, Dialog, PageHeader as CodrivePageHeader, RightDrawer, SearchInput, Tag as CodriveTag } from '@/ui';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import { SectionHeaderTitle } from '@/ui';
import { useScrollbarOffset } from '@/ui/useScrollbarOffset';
import { SidebarSection } from '@/views/project-space/detail-sidebar';
import { useSpacesQuery } from '@/api/spaceApi';
import {
    useCreateNexusWikiMutation,
    useDeleteNexusWikiMutation,
    useGrantNexusWikiBusinessLinesMutation,
    useGrantNexusWikiUsersMutation,
    useNexusDocumentQuery,
    useNexusDocumentsQuery,
    useNexusWikiUsersQuery,
    useNexusUsersQuery,
    useNexusWikisQuery,
    type NexusBusinessLineRef,
    type NexusDocumentSummary,
    type NexusWiki,
} from '@/api/nexusKnowledgeApi';
import {
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
} from '@/components/advanced-entity/managementListStyles';
import { fetchUsersList } from '@/api/requirementApi';
import { matchLifecycleUserByIdentity, normalizeNexusUserEmail } from './ProjectSpaceKnowledgeBasesPage.validation';
import { useParentBusinessesQuery, countSelectableBusinessLines, getBusinessLineCascaderOptions, type BusinessLineCascaderOption } from '@/api/parentBusinessApi';
import { ArtifactPreviewBody } from '@/components/ArtifactPreviewBody';
import { EmptyState } from '@/ui/EmptyState';


type PermissionMode = 'single' | 'batch';

interface DocumentTreeNode {
    key: string;
    title: string;
    path: string;
    isLeaf?: boolean;
    item?: NexusDocumentSummary;
    children?: DocumentTreeNode[];
}

const CLASSIFICATION_OPTIONS = [
    { value: 'Business', label: 'Business 业务上下文引擎' },
];

const PERMISSION_OPTIONS = [
    { value: 'Write', label: 'Write' },
    { value: 'Read', label: 'Read' },
];

function documentFileName(path?: string) {
    const clean = (path ?? '').replace(/^\/+|\/+$/g, '');
    if (!clean) return '未命名文档';
    return clean.split('/').filter(Boolean).pop() || clean;
}

function compactDocumentTreeTitle(item: NexusDocumentSummary, fallback: string) {
    const rawTitle = item.title?.trim();
    if (rawTitle && rawTitle !== fallback && rawTitle !== item.path) {
        return rawTitle;
    }

    let title = (fallback || documentFileName(item.path)).trim();
    title = title
        .replace(/\.(md|mdx|markdown|txt)$/i, '')
        .replace(/[-_\s]?20\d{2}[-_]\d{2}[-_]\d{2}$/i, '')
        .replace(/[-_\s]?20\d{6}$/i, '');

    const prefixes = [
        'archive-agents-ai-power-',
        'archive-agents-',
        'archive-misc-',
    ];
    const matchedPrefix = prefixes.find((prefix) => title.toLowerCase().startsWith(prefix));
    if (matchedPrefix) {
        title = title.slice(matchedPrefix.length);
    }

    return title.trim() || fallback;
}

function formatNexusDateTime(value?: string | null) {
    if (!value) return '-';
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString();
}

function userInitial(name?: string | null, identity?: string | null) {
    const value = (name || identity || '?').trim();
    return value ? value.slice(0, 1).toUpperCase() : '?';
}


function buildNexusDocumentTree(items: NexusDocumentSummary[]): DocumentTreeNode[] {
    const roots: DocumentTreeNode[] = [];
    const directories = new Map<string, DocumentTreeNode>();

    items.forEach((item) => {
        const cleanPath = item.path.replace(/^\/+|\/+$/g, '');
        if (!cleanPath) return;
        const parts = cleanPath.split('/').filter(Boolean);
        let children = roots;
        let currentPath = '';

        parts.slice(0, -1).forEach((segment) => {
            currentPath = currentPath ? `${currentPath}/${segment}` : segment;
            let dir = directories.get(currentPath);
            if (!dir) {
                dir = {
                    key: `dir:${currentPath}`,
                    title: segment,
                    path: currentPath,
                    children: [],
                };
                directories.set(currentPath, dir);
                children.push(dir);
            }
            children = dir.children ?? [];
        });

        children.push({
            key: `doc:${cleanPath}`,
            title: compactDocumentTreeTitle(item, parts[parts.length - 1] || cleanPath),
            path: cleanPath,
            isLeaf: true,
            item,
        });
    });

    const sortNodes = (nodes: DocumentTreeNode[]) => {
        nodes.sort((left, right) => {
            if (Boolean(left.isLeaf) !== Boolean(right.isLeaf)) return left.isLeaf ? 1 : -1;
            return left.title.localeCompare(right.title, 'zh-Hans-CN');
        });
        nodes.forEach((node) => {
            if (node.children?.length) sortNodes(node.children);
        });
    };
    sortNodes(roots);
    return roots;
}

function collectDirectoryKeys(nodes: DocumentTreeNode[]) {
    const keys: string[] = [];
    const walk = (entries: DocumentTreeNode[]) => {
        entries.forEach((entry) => {
            if (!entry.isLeaf) {
                keys.push(entry.key);
            }
            if (entry.children?.length) walk(entry.children);
        });
    };
    walk(nodes);
    return keys;
}


function flattenBusinessLineOptions(options: BusinessLineCascaderOption[]) {
    return options.flatMap((option) => {
        if (option.children?.length) {
            return option.children.map((child) => ({
                value: child.value,
                label: child.title || `${option.label} / ${child.label}`,
            }));
        }
        return [{ value: option.value, label: option.label }];
    });
}

function FieldLabel({ children, required = false }: { children: string; required?: boolean }) {
    return (
        <label className="flex items-center gap-1 text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
            {required ? <span className="text-[var(--function-error,var(--app-danger))]">*</span> : null}
            {children}
        </label>
    );
}

// ─── Page header ────────────────────────────────────────────────────────────

function NexusTextIcon({ className = 'size-5' }: { className?: string }) {
    return (
        <svg
            className={className}
            viewBox="0 0 18.4263 15.7841"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            aria-hidden="true"
        >
            <path
                d="M15.6476 9.25926C16.4851 9.25926 17.127 9.48194 17.5727 9.92748C18.0184 10.3732 18.2418 10.9656 18.2418 11.7034V14.1005C18.2418 14.7612 18.3034 15.2647 18.4263 15.6105H16.8927C16.8237 15.4261 16.7815 15.1458 16.7661 14.7696C16.2897 15.4458 15.6211 15.784 14.7606 15.7841C14.1381 15.7841 13.6339 15.6304 13.2496 15.323C12.8732 15.0156 12.6854 14.5735 12.6854 13.9974C12.6854 13.1213 13.1579 12.5257 14.1032 12.2106C14.7718 11.9878 15.6554 11.8679 16.7544 11.8526V11.7034C16.7544 10.8888 16.3546 10.4809 15.5554 10.4809C15.2173 10.4809 14.9486 10.57 14.7488 10.7467C14.5491 10.9158 14.426 11.1537 14.3799 11.461H12.8924C12.9923 10.7695 13.2805 10.2313 13.7569 9.84701C14.241 9.4551 14.8715 9.25929 15.6476 9.25926ZM16.7544 12.764C15.7784 12.7794 15.1019 12.887 14.7253 13.0868C14.3568 13.2866 14.172 13.5628 14.1719 13.916C14.1719 14.1543 14.2569 14.3428 14.426 14.4812C14.6027 14.6194 14.8408 14.6891 15.1403 14.6891C15.5937 14.6891 15.9741 14.5272 16.2815 14.2045C16.5965 13.8817 16.7543 13.49 16.7544 13.029V12.764Z"
                fill="currentColor"
            />
            <path
                d="M12.037 15.7407H9.88679L8.82071 12.1989H3.1241L2.05802 15.7407H0L4.815 0H7.22204L12.037 15.7407ZM5.60529 4.02742L3.74892 10.1617H8.19589L6.34042 4.02742L5.9724 2.50018L5.60529 4.02742Z"
                fill="currentColor"
            />
        </svg>
    );
}

function DetailDocsIcon({ className = 'size-4' }: { className?: string }) {
    return (
        <svg className={className} viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path
                d="M6.88021 0.00325521C7.01385 0.016174 7.1399 0.0736297 7.23763 0.167318L8.79297 1.6582L10.349 3.14974C10.4669 3.26288 10.5338 3.41924 10.5339 3.58268V11.9336C10.5339 12.265 10.265 12.5339 9.93359 12.5339H0.60026C0.26889 12.5339 0 12.265 0 11.9336V0.60026C0 0.26889 0.26889 0 0.60026 0H6.82227L6.88021 0.00325521ZM1.20052 11.3333H9.33333V3.83789L7.96289 2.52474L6.58203 1.20052H1.20052V11.3333ZM6.31055 7.93034H2.60026V6.72982H6.31055V7.93034ZM7.79427 5.32161H2.60026V4.12109H7.79427V5.32161Z"
                transform="translate(2.73307 1.73307)"
                fill="currentColor"
            />
        </svg>
    );
}

function DetailMembersIcon({ className = 'size-4' }: { className?: string }) {
    return (
        <svg className={className} viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path
                d="M6.33333 7.33333C7.622 7.33333 8.66667 6.28866 8.66667 5C8.66667 3.71134 7.622 2.66667 6.33333 2.66667C5.04467 2.66667 4 3.71134 4 5C4 6.28866 5.04467 7.33333 6.33333 7.33333ZM6.33333 8.33333C4.49238 8.33333 3 6.84095 3 5C3 3.15905 4.49238 1.66667 6.33333 1.66667C8.17428 1.66667 9.66667 3.15905 9.66667 5C9.66667 6.84095 8.17428 8.33333 6.33333 8.33333ZM11.3333 13.3333V12.6667C11.3333 11.5621 10.4379 10.6667 9.33333 10.6667H3.33333C2.22876 10.6667 1.33333 11.5621 1.33333 12.6667V13.3333H0.333333V12.6667C0.333333 11.0098 1.67648 9.66667 3.33333 9.66667H9.33333C10.9902 9.66667 12.3333 11.0098 12.3333 12.6667V13.3333H11.3333ZM11.0675 8.59187C11.9118 7.8646 12.3333 6.73747 12.1117 5.61379C11.8902 4.4901 11.073 3.59249 9.98107 3.25307L10.278 2.29819C11.7338 2.75075 12.8235 3.94755 13.1189 5.44563C13.4142 6.94371 12.8521 8.44656 11.7261 9.41627L11.0675 8.59187ZM13.6667 13.3333V12.6667C13.6667 11.662 12.924 10.8312 11.9587 10.6915L12.1017 9.70177C13.5501 9.91131 14.6667 11.1579 14.6667 12.6667V13.3333H13.6667Z"
                fill="currentColor"
            />
        </svg>
    );
}

function DetailIdIcon({ className = 'size-4' }: { className?: string }) {
    return (
        <svg className={className} viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path
                d="M2.66667 3.16667C1.83824 3.16667 1.16667 3.83824 1.16667 4.66667V11.3333C1.16667 12.1618 1.83824 12.8333 2.66667 12.8333H13.3333C14.1618 12.8333 14.8333 12.1618 14.8333 11.3333V4.66667C14.8333 3.83824 14.1618 3.16667 13.3333 3.16667H2.66667ZM2.66667 4.16667H13.3333C13.6095 4.16667 13.8333 4.39052 13.8333 4.66667V11.3333C13.8333 11.6095 13.6095 11.8333 13.3333 11.8333H2.66667C2.39052 11.8333 2.16667 11.6095 2.16667 11.3333V4.66667C2.16667 4.39052 2.39052 4.16667 2.66667 4.16667ZM4.33333 6.33333C4.33333 5.78095 4.78095 5.33333 5.33333 5.33333H6C6.55238 5.33333 7 5.78095 7 6.33333V7C7 7.55238 6.55238 8 6 8H5.33333C4.78095 8 4.33333 7.55238 4.33333 7V6.33333ZM8.33333 6H12V7H8.33333V6ZM8.33333 8.33333H12V9.33333H8.33333V8.33333ZM4.33333 9.33333H7V10.3333H4.33333V9.33333Z"
                fill="currentColor"
            />
        </svg>
    );
}

function TreeChevronIcon({ expanded, className = 'size-4' }: { expanded: boolean; className?: string }) {
    return (
        <svg className={className} viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path
                d={expanded
                    ? 'M13.4823 9.99244L12.6334 10.8413L8.24115 6.44908L3.8489 10.8413L3 9.99244L7.8167 5.17574C8.05102 4.94142 8.43129 4.94142 8.6656 5.17574L13.4823 9.99244Z'
                    : 'M10.8326 2L11.6815 2.8489L6.44908 8.0813L11.6815 13.3137L10.8326 14.1626L5.17573 8.50575C4.94142 8.27144 4.94142 7.89117 5.17573 7.65685L10.8326 2Z'}
                fill="currentColor"
            />
        </svg>
    );
}

function TreeFolderIcon({ active = false, className = 'size-5' }: { active?: boolean; className?: string }) {
    return (
        <svg className={className} viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path
                d="M7.41699 3L7.52686 3.00814C7.63585 3.02427 7.7404 3.06455 7.83284 3.12614L10.144 4.66667H16.5837C16.9979 4.66667 17.334 5.00278 17.334 5.41699V14.5837C17.334 14.9979 16.9979 15.334 16.5837 15.334H3.25033C2.83611 15.334 2.5 14.9979 2.5 14.5837V3.75033C2.5 3.55141 2.57907 3.36038 2.71973 3.21973C2.86038 3.07907 3.05141 3 3.25033 3H7.41699ZM4.00065 13.8333H15.8333V6.16732H9.91699C9.769 6.16732 9.6243 6.12323 9.50114 6.04118L7.18994 4.50065H4.00065V13.8333Z"
                fill={active ? 'var(--color-text-text-brand,#0068ff)' : 'var(--color-text-text-secondary,#84888c)'}
            />
        </svg>
    );
}

function TreeFileIcon({ active = false, className = 'size-5' }: { active?: boolean; className?: string }) {
    return (
        <svg className={className} viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path
                d="M12.1003 2.50407C12.2673 2.52022 12.4249 2.59204 12.547 2.70915L14.4912 4.57275L16.4362 6.43717C16.5836 6.5786 16.6673 6.77405 16.6673 6.97835V17.417C16.6673 17.8312 16.3312 18.1673 15.917 18.1673H4.25033C3.83611 18.1673 3.5 17.8312 3.5 17.417V3.25033C3.5 2.83611 3.83611 2.5 4.25033 2.5H12.0278L12.1003 2.50407ZM5.00065 16.6667H15.1667V7.29736L13.4536 5.65592L11.7275 4.00065H5.00065V16.6667ZM11.3882 12.4129H6.75033V10.9123H11.3882V12.4129ZM13.2428 9.15202H6.75033V7.65137H13.2428V9.15202Z"
                fill={active ? 'var(--color-text-text-brand,#0068ff)' : 'var(--color-text-text-primary,#070808)'}
            />
        </svg>
    );
}

function TreeRefreshIcon({ className = 'size-[14px]' }: { className?: string }) {
    return (
        <svg className={className} viewBox="0 0 14 14" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path d="M1.25464 6.3759C1.41224 6.28471 1.60663 6.28401 1.76449 6.37476L3.29801 7.25659L2.78931 8.14128L2.11198 7.7522C2.54758 9.95626 4.49236 11.6196 6.82707 11.6196C8.86576 11.6196 10.6093 10.3509 11.308 8.55998L11.7831 8.74569L12.2582 8.93083C11.4117 11.1007 9.29964 12.6393 6.82707 12.6393C3.60943 12.6392 1.00023 10.0332 1 6.81738C1 6.63538 1.09716 6.46711 1.25464 6.3759Z" fill="currentColor" />
            <path d="M6.81909 1C10.032 1.00012 12.6369 3.60427 12.637 6.81681C12.637 6.99878 12.5399 7.1671 12.3824 7.2583C12.2248 7.34947 12.0304 7.34966 11.8726 7.25887L10.3413 6.37817L10.85 5.49406L11.5251 5.882C11.09 3.68058 9.14877 2.0198 6.81909 2.01969C4.78458 2.01969 3.04422 3.28639 2.34668 5.07536L1.39648 4.70508C2.24162 2.53736 4.35022 1 6.81909 1Z" fill="currentColor" />
        </svg>
    );
}

function DetailStat({ icon, children }: { icon: React.ReactNode; children: React.ReactNode }) {
    return (
        <div className="flex shrink-0 items-center gap-1 text-[14px] font-normal leading-none text-[var(--color-text-text-secondary,#84888c)]">
            <span className="flex size-4 shrink-0 items-center justify-center text-[var(--color-text-text-secondary,#84888c)]">{icon}</span>
            <span className="whitespace-nowrap">{children}</span>
        </div>
    );
}


// ─── Wiki list card (full-width page) ───────────────────────────────────────

function WikiListItem({ wiki, selected, onClick }: { wiki: NexusWiki; selected: boolean; onClick: () => void }) {
    const businessLines = wiki.businessLines ?? [];
    const visibleLines = businessLines.slice(0, 2);
    const hiddenCount = businessLines.length - visibleLines.length;
    return (
        <button
            type="button"
            onClick={onClick}
            data-node-id="412:42090"
            className={[
                'group flex w-full flex-col items-start justify-center rounded-[12px] border-[0.5px] border-solid bg-[var(--color-bg-secondary,#fafafa)] px-4 py-3 text-left transition focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-bg-inverse-primary,#070808)]',
                selected
                    ? 'border-[var(--color-text-text-primary,#070808)]'
                    : 'border-[var(--color-line-border-strong,#dfe0e2)] hover:border-[var(--color-text-text-primary,#070808)]',
            ].join(' ')}
        >
            <div className="flex w-full flex-col gap-2">
                <div className="flex w-full items-start gap-3">
                    <div className="flex min-h-7 min-w-0 flex-1 items-center">
                        <div className="flex min-w-0 flex-1 flex-col gap-0.5 [word-break:break-word]">
                            <h3 className="m-0 min-w-full truncate text-[14px] font-semibold leading-5 text-[var(--color-text-text-primary,#070808)]">
                                {wiki.name || wiki.id}
                            </h3>
                            <p className="m-0 whitespace-nowrap text-[12px] font-normal leading-4 text-[var(--color-text-text-secondary,#84888c)]">
                                Business
                            </p>
                        </div>
                    </div>
                    <div
                        className={[
                            'flex size-7 shrink-0 items-center justify-center rounded-[6px] border-[0.5px] border-solid border-[var(--color-line-border-strong,#dfe0e2)] p-1.5',
                            selected
                                ? 'bg-[var(--color-bg-inverse-primary,#070808)] text-[var(--color-text-inverse-primary,#fff)]'
                                : 'bg-[var(--color-bg-primary,#fff)] text-[var(--color-text-text-primary,#070808)] group-hover:bg-[var(--color-bg-inverse-primary,#070808)] group-hover:text-[var(--color-text-inverse-primary,#fff)]',
                        ].join(' ')}
                        aria-hidden="true"
                    >
                        <NexusTextIcon className="size-4" />
                    </div>
                </div>
                {businessLines.length > 0 ? (
                    <div className="flex flex-wrap items-start gap-1">
                        {visibleLines.map((line) => (
                            <CodriveTag key={line.id} variant="priority" tone="p2">
                                {line.name || line.id}
                            </CodriveTag>
                        ))}
                        {hiddenCount > 0 ? (
                            <GateTooltip label={businessLines.slice(2).map((line) => line.name || line.id).join('、')}>
                                <CodriveTag variant="priority" tone="p3">
                                    +{hiddenCount}
                                </CodriveTag>
                            </GateTooltip>
                        ) : null}
                    </div>
                ) : (
                    <div className="flex flex-wrap items-start gap-1">
                        <CodriveTag variant="priority" tone="p1">仅管理员可见</CodriveTag>
                        <CodriveTag variant="priority" tone="p3">未关联业务线</CodriveTag>
                    </div>
                )}
            </div>
        </button>
    );
}

// ─── Wiki header card (drawer body top) ─────────────────────────────────────

function WikiHeaderCard({
    wiki,
    docCount,
    userCount,
}: {
    wiki: NexusWiki;
    docCount: number;
    userCount: number;
}) {
    const visibleBusinessLines = (wiki.businessLines ?? []).slice(0, 2);
    const hiddenBusinessLineCount = Math.max((wiki.businessLines?.length ?? 0) - visibleBusinessLines.length, 0);

    return (
        <section className="flex w-full flex-col items-start gap-2" data-node-id="412:43046">
            <div className="flex min-w-0 items-center gap-2">
                <h2 className="m-0 min-w-0 truncate text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                    {wiki.name || wiki.id}
                </h2>
                <div className="flex shrink-0 flex-wrap items-start gap-1">
                    {visibleBusinessLines.map((line) => (
                        <CodriveTag key={line.id || line.name} variant="priority" tone="p2">
                            {line.name || line.id}
                        </CodriveTag>
                    ))}
                    {hiddenBusinessLineCount > 0 ? (
                        <CodriveTag variant="priority" tone="p3">
                            +{hiddenBusinessLineCount}
                        </CodriveTag>
                    ) : null}
                    {visibleBusinessLines.length === 0 ? (
                        <CodriveTag variant="priority" tone="p3">
                            未关联业务线
                        </CodriveTag>
                    ) : null}
                </div>
            </div>
            <div className="flex w-full flex-wrap items-start gap-4">
                <DetailStat icon={<DetailDocsIcon />}>
                    {docCount}篇文档
                </DetailStat>
                <DetailStat icon={<DetailMembersIcon />}>
                    {userCount}位成员
                </DetailStat>
                <DetailStat icon={<DetailIdIcon />}>
                    {wiki.id}
                </DetailStat>
            </div>
        </section>
    );
}
function DocumentTreeList({
    nodes,
    expandedKeys,
    selectedPath,
    depth = 0,
    onToggle,
    onSelect,
}: {
    nodes: DocumentTreeNode[];
    expandedKeys: string[];
    selectedPath?: string;
    depth?: number;
    onToggle: (key: string) => void;
    onSelect: (path: string) => void;
}) {
    return (
        <div className="flex w-full shrink-0 flex-col items-start">
            {nodes.map((node) => {
                const expanded = expandedKeys.includes(node.key);
                const active = node.path === selectedPath;
                const paddingLeft = node.isLeaf ? depth * 16 + 64 : depth * 16 + 8;

                if (node.isLeaf) {
                    return (
                        <button
                            key={node.key}
                            type="button"
                            className={[
                                'flex h-10 w-full shrink-0 items-center rounded-[6px] py-1 pr-2 text-left transition focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--color-text-text-brand,#0068ff)]',
                                active
                                    ? 'bg-[var(--color-bg-secondary,#fafafa)] text-[var(--color-text-text-brand,#0068ff)]'
                                    : 'text-[var(--color-text-text-primary,#070808)] hover:bg-[var(--color-bg-secondary,#fafafa)]',
                            ].join(' ')}
                            style={{ paddingLeft }}
                            title={node.path}
                            aria-current={active ? 'page' : undefined}
                            onClick={() => onSelect(node.path)}
                        >
                            <div className="flex min-w-0 shrink-0 items-center gap-1">
                                <TreeFileIcon active={active} />
                                <span className="min-w-0 truncate text-[14px] font-medium leading-[1.3]">
                                    {node.title}
                                </span>
                            </div>
                        </button>
                    );
                }

                return (
                    <div key={node.key} className="w-full shrink-0">
                        <button
                            type="button"
                            className="flex h-10 w-full shrink-0 items-center gap-1 rounded-[4px] py-1 pr-2 text-left text-[var(--color-text-text-secondary,#84888c)] transition hover:bg-[var(--color-bg-secondary,#fafafa)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--color-text-text-brand,#0068ff)]"
                            style={{ paddingLeft }}
                            title={node.path}
                            aria-expanded={expanded}
                            onClick={() => onToggle(node.key)}
                        >
                            <span className="flex size-4 shrink-0 items-center justify-center text-[var(--color-text-text-secondary,#84888c)]">
                                <TreeChevronIcon expanded={expanded} />
                            </span>
                            <div className="flex min-w-0 shrink-0 items-center gap-1">
                                <TreeFolderIcon active={expanded || active} />
                                <span className="min-w-0 truncate text-[14px] font-medium leading-[1.3]">
                                    {node.title}
                                </span>
                            </div>
                        </button>
                        {expanded && node.children?.length ? (
                            <DocumentTreeList
                                nodes={node.children}
                                expandedKeys={expandedKeys}
                                selectedPath={selectedPath}
                                depth={depth + 1}
                                onToggle={onToggle}
                                onSelect={onSelect}
                            />
                        ) : null}
                    </div>
                );
            })}
        </div>
    );
}

function DocumentTreeCard({
    tree,
    expandedKeys,
    selectedPath,
    isFetching,
    onToggle,
    onSelect,
    onExpandAll,
    onRefresh,
}: {
    tree: DocumentTreeNode[];
    expandedKeys: string[];
    selectedPath?: string;
    isFetching: boolean;
    onToggle: (key: string) => void;
    onSelect: (path: string) => void;
    onExpandAll: () => void;
    onRefresh: () => void;
}) {
    return (
        <section className="flex h-full min-h-0 w-full flex-col items-stretch gap-2" data-node-id="361:32028">
            <div className="flex h-8 shrink-0 items-center justify-between gap-4">
                <SectionHeaderTitle title="文档目录" />
                <div className="flex shrink-0 items-center justify-end gap-1.5">
                    <button
                        type="button"
                        className="flex h-7 shrink-0 items-center justify-center rounded-[99px] bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-3 text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] transition hover:bg-[var(--color-bg-secondary,#fafafa)] disabled:opacity-50"
                        disabled={tree.length === 0}
                        onClick={onExpandAll}
                    >
                        全部展开
                    </button>
                    <GateTooltip label="刷新目录">
                        <button
                            type="button"
                            className="flex size-7 shrink-0 items-center justify-center rounded-[99px] bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[var(--color-text-text-primary,#070808)] transition hover:bg-[var(--color-bg-secondary,#fafafa)] disabled:opacity-50"
                            disabled={isFetching}
                            onClick={onRefresh}
                            aria-label="刷新目录"
                        >
                            {isFetching ? <Loading /> : <TreeRefreshIcon />}
                        </button>
                    </GateTooltip>
                </div>
            </div>
            <div className="min-h-0 flex-1 w-full overflow-y-auto">
                <DocumentTreeList
                    nodes={tree}
                    expandedKeys={expandedKeys}
                    selectedPath={selectedPath}
                    onToggle={onToggle}
                    onSelect={onSelect}
                />
            </div>
        </section>
    );
}

// ─── Main page ──────────────────────────────────────────────────────────────

export function ProjectSpaceKnowledgeBasesPage() {
    // 全局上下文引擎：业务线归属空间，建 wiki / 批量授权时在弹窗内选择空间再选业务线
    const [pickerSpaceId, setPickerSpaceId] = useState<string | undefined>(undefined);

    const [drawerOpen, setDrawerOpen] = useState(false);
    const [selectedWikiId, setSelectedWikiId] = useState<string>();
    const [createOpen, setCreateOpen] = useState(false);
    const [documentParams, setDocumentParams] = useState<{ wikiId?: string; path?: string }>({});
    const [userQuery, setUserQuery] = useState('');
    const [wikiKeyword, setWikiKeyword] = useState('');
    const [businessFilter, setBusinessFilter] = useState<string | undefined>(undefined);
    const [expandedDocKeys, setExpandedDocKeys] = useState<string[]>([]);
    const [activeTab, setActiveTab] = useState('document');
    const [batchGrantOpen, setBatchGrantOpen] = useState(false);
    const [createDisplayName, setCreateDisplayName] = useState('');
    const [createBusinessIds, setCreateBusinessIds] = useState<string[]>([]);
    const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);
    const [permissionMode, setPermissionMode] = useState<PermissionMode>('single');
    const [permissionIdentity, setPermissionIdentity] = useState('');
    const [permissionBusinessIds, setPermissionBusinessIds] = useState<string[]>([]);
    const [permissionValue, setPermissionValue] = useState('Write');

    const wikisQuery = useNexusWikisQuery();
    const documentsQuery = useNexusDocumentsQuery(selectedWikiId);
    const documentQuery = useNexusDocumentQuery(documentParams.wikiId, documentParams.path);
    const wikiUsersQuery = useNexusWikiUsersQuery(selectedWikiId);
    const usersQuery = useNexusUsersQuery(userQuery);
    const createWikiMutation = useCreateNexusWikiMutation();
    const deleteWikiMutation = useDeleteNexusWikiMutation();
    const grantUsersMutation = useGrantNexusWikiUsersMutation();
    const grantBusinessLinesMutation = useGrantNexusWikiBusinessLinesMutation();
    const { data: spacesData } = useSpacesQuery({ page: 1, pageSize: 100 });
    const spaceOptions = useMemo(
        () => (spacesData?.list ?? []).map((s) => ({ value: s.id, label: s.name })),
        [spacesData?.list],
    );
    // 打开建 wiki / 批量授权弹窗时，默认选中第一个空间，便于直接加载业务线
    useEffect(() => {
        if ((createOpen || batchGrantOpen) && !pickerSpaceId && spaceOptions.length > 0) {
            setPickerSpaceId(spaceOptions[0].value);
        }
    }, [createOpen, batchGrantOpen, pickerSpaceId, spaceOptions]);
    const { data: businessesData, isLoading: isBusinessesLoading } = useParentBusinessesQuery(
        pickerSpaceId ? { spaceId: pickerSpaceId, status: 'ACTIVE' } : undefined,
        { enabled: Boolean(pickerSpaceId) && (createOpen || (drawerOpen && batchGrantOpen)) },
    );
    const businessLines = businessesData?.list ?? [];
    const businessLineOptions = useMemo(() => getBusinessLineCascaderOptions(businessLines), [businessLines]);
    const selectableBusinessLineCount = countSelectableBusinessLines(businessLines);
    const createBusinessLineOptions = useMemo(() => flattenBusinessLineOptions(businessLineOptions), [businessLineOptions]);

    const wikiItems = useMemo(() => wikisQuery.data ?? [], [wikisQuery.data]);

    // 仅展示「已挂载到至少一个 wiki 的业务线」，避免出现选了却过滤不到任何结果的死选项
    const businessLineFilterOptions = useMemo(() => {
        const seen = new Map<string, NexusBusinessLineRef>();
        wikiItems.forEach((wiki) => {
            (wiki.businessLines ?? []).forEach((line) => {
                if (line.id && !seen.has(line.id)) {
                    seen.set(line.id, line);
                }
            });
        });
        return Array.from(seen.values())
            .map((line) => ({ value: line.id, label: line.name || line.id }))
            .sort((a, b) => a.label.localeCompare(b.label, 'zh-Hans-CN'));
    }, [wikiItems]);

    const filteredWikis = useMemo(() => {
        const keyword = wikiKeyword.trim().toLowerCase();
        return wikiItems.filter((wiki) => {
            if (businessFilter) {
                const lineIds = new Set<string>();
                (wiki.businessLines ?? []).forEach((line) => line.id && lineIds.add(line.id));
                (wiki.businessIds ?? []).forEach((id) => lineIds.add(id));
                if (!lineIds.has(businessFilter)) return false;
            }
            if (keyword) {
                const combined = `${wiki.name} ${wiki.description} ${wiki.id}`.toLowerCase();
                if (!combined.includes(keyword)) return false;
            }
            return true;
        });
    }, [wikiItems, wikiKeyword, businessFilter]);

    // 业务线下拉里若当前选中的项已不存在（如刷新后该 wiki 被删），自动回退到「全部」
    useEffect(() => {
        if (businessFilter && !businessLineFilterOptions.some((opt) => opt.value === businessFilter)) {
            setBusinessFilter(undefined);
        }
    }, [businessFilter, businessLineFilterOptions]);

    const selectedWiki = useMemo(
        () => (wikisQuery.data ?? []).find((wiki) => wiki.id === selectedWikiId),
        [selectedWikiId, wikisQuery.data],
    );

    usePublishPageSnapshot({ filters: { keyword: wikiKeyword, businessId: businessFilter,
        wikiId: drawerOpen ? selectedWiki?.id : undefined, path: drawerOpen && selectedWiki?.id === documentParams.wikiId ? documentParams.path : undefined },
        read: { unavailable: 'Nexus 知识库和文档路径无法直接用作 context.read 的 evidence_handle' } });
    const documentItems = useMemo(() => documentsQuery.data?.items ?? [], [documentsQuery.data?.items]);
    const documentTree = useMemo(() => buildNexusDocumentTree(documentItems), [documentItems]);
    const selectedDocumentSummary = useMemo(
        () => documentItems.find((item) => item.path === documentParams.path),
        [documentItems, documentParams.path],
    );

    useEffect(() => {
        setExpandedDocKeys(collectDirectoryKeys(documentTree));
    }, [documentTree]);

    // 抽屉打开 / 切换 wiki 时,自动选中第一个文档
    useEffect(() => {
        if (!drawerOpen || !selectedWikiId || documentsQuery.isLoading || documentsQuery.isFetching) return;
        if (documentParams.wikiId === selectedWikiId && documentParams.path) return;
        const firstPath = documentItems[0]?.path;
        if (!firstPath) return;
        setDocumentParams({ wikiId: selectedWikiId, path: firstPath });
    }, [
        drawerOpen,
        selectedWikiId,
        documentItems,
        documentParams.wikiId,
        documentParams.path,
        documentsQuery.isFetching,
        documentsQuery.isLoading,
    ]);

    function handleCloseCreateDialog() {
        if (createWikiMutation.isPending) return;
        setCreateOpen(false);
        setCreateDisplayName('');
        setCreateBusinessIds([]);
    }

    async function handleCreateWiki() {
        const displayName = createDisplayName.trim();
        if (!displayName) {
            showNotification({ type: 'warning', message: '请输入上下文引擎名称' });
            return;
        }
        const businessIds = dedupeNonEmptyStrings(createBusinessIds);
        if (businessIds.length === 0) {
            showNotification({ type: 'warning', message: '请至少选择一条业务线' });
            return;
        }
        await createWikiMutation.mutateAsync({
            displayName,
            classification: 'Business',
            businessIds,
        });
        showNotification({ type: 'success', message: '上下文引擎创建成功' });
        setCreateOpen(false);
        setCreateDisplayName('');
        setCreateBusinessIds([]);
    }

    function dedupeNonEmptyStrings(values: string[]): string[] {
        const seen = new Set<string>();
        const out: string[] = [];
        for (const v of values) {
            const trimmed = v?.trim();
            if (!trimmed || seen.has(trimmed)) continue;
            seen.add(trimmed);
            out.push(trimmed);
        }
        return out;
    }

    function handleSelectWiki(wiki: NexusWiki) {
        const isSwitching = Boolean(selectedWikiId) && selectedWikiId !== wiki.id;
        setSelectedWikiId(wiki.id);
        setExpandedDocKeys([]);
        setDocumentParams({ wikiId: wiki.id });
        setUserQuery('');
        setBatchGrantOpen(false);
        setPermissionMode('single');
        setPermissionIdentity('');
        setPermissionBusinessIds([]);
        setPermissionValue('Write');
        setActiveTab('document');
        if (!isSwitching) {
            setDrawerOpen(true);
        }
    }

    function handleCloseDrawer() {
        setDrawerOpen(false);
    }

    function handleDeleteWiki() {
        if (!selectedWiki) return;
        setDeleteConfirmOpen(true);
    }

    async function handleConfirmDeleteWiki() {
        if (!selectedWiki) return;
        await deleteWikiMutation.mutateAsync(selectedWiki.id);
        showNotification({ type: 'success', message: '上下文引擎已删除' });
        setDeleteConfirmOpen(false);
        setDrawerOpen(false);
        setSelectedWikiId(undefined);
        setDocumentParams({});
        setExpandedDocKeys([]);
        setActiveTab('document');
    }

    function handleToggleDocNode(key: string) {
        setExpandedDocKeys((prev) => (prev.includes(key) ? prev.filter((item) => item !== key) : [...prev, key]));
    }

    function handleSelectDocPath(path: string) {
        if (!selectedWikiId) return;
        setDocumentParams({ wikiId: selectedWikiId, path });
        setActiveTab('document');
    }

    async function handleGrantUsers() {
        if (!selectedWikiId) {
            showNotification({ type: 'warning', message: '请先选择上下文引擎' });
            return;
        }
        if (permissionMode === 'batch') {
            const businessIds = dedupeNonEmptyStrings(permissionBusinessIds);
            if (businessIds.length === 0) {
                showNotification({ type: 'warning', message: '请至少选择一个业务线' });
                return;
            }
            const resp = await grantBusinessLinesMutation.mutateAsync({
                wikiId: selectedWikiId,
                input: { businessIds, permission: permissionValue },
            });
            showNotification({ type: 'success', message: resp.grantedCount > 0 ? `已提交 ${resp.grantedCount} 个成员授权` : '业务线下暂无可授权成员' });
        } else {
            const identity = permissionIdentity.trim();
            if (!identity) {
                showNotification({ type: 'warning', message: '请输入用户 identity' });
                return;
            }
            const lookupIdentity = normalizeNexusUserEmail(identity);
            const usersResp = await fetchUsersList({ status: 'ACTIVE', keyword: identity });
            const matchedUser = matchLifecycleUserByIdentity(usersResp.list, lookupIdentity);
            if (!matchedUser) {
                showNotification({ type: 'warning', message: '用户不存在' });
                return;
            }
            await grantUsersMutation.mutateAsync({
                wikiId: selectedWikiId,
                input: { identity: matchedUser.userKey || lookupIdentity, permission: permissionValue },
            });
            showNotification({ type: 'success', message: '用户授权已提交' });
        }
        setPermissionIdentity('');
        setPermissionBusinessIds([]);
        setUserQuery('');
    }


    function handleRefreshAll() {
        void wikisQuery.refetch();
        if (selectedWikiId) {
            void documentsQuery.refetch();
            void wikiUsersQuery.refetch();
        }
    }

    const currentUserCount = wikiUsersQuery.data?.users.length ?? 0;
    const scrollOffset = useScrollbarOffset<HTMLDivElement>();

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <CodrivePageHeader title="上下文引擎" showIcon={false} variant="management" className={styles.header} />
                <div className={styles.body}>
                    <section className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-none border-0 bg-transparent p-0">
                        <div className="flex h-full min-h-0 flex-col gap-3">
                    {/* 无 Tab 时与空间管理一致：搜索、筛选靠左，刷新与新建靠右，同一行 40px。 */}
                    <div className="flex min-h-10 shrink-0 items-center justify-between gap-3">
                        <div className="flex min-w-0 items-center gap-1">
                            <SearchInput
                                className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                                styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                                iconVariant="management-list"
                                value={wikiKeyword}
                                onChange={(event) => setWikiKeyword(event.target.value)}
                                onClear={() => setWikiKeyword('')}
                                placeholder="搜索名称或描述"
                                size="xs"
                                h={32}
                            />
                            <GateSelect
                                data={businessLineFilterOptions}
                                value={businessFilter ?? null}
                                onChange={(value: string | null) => setBusinessFilter(value || undefined)}
                                placeholder="全部业务线"
                                size="xs"
                                h={32}
                                classNames={MANAGEMENT_FILTER_SELECT_CLASS_NAMES}
                                leftSection={<IconSitemap size={14} stroke={2} aria-hidden />}
                                disabled={businessLineFilterOptions.length === 0}
                                className="w-[240px]"
                                allowDeselect
                            />
                        </div>
                        <div className="flex shrink-0 items-center gap-2">
                            <GateButton type="secondary" size="xs" h={32} px={12} radius={99} leftSection={<IconRefresh size={14} stroke={1.5} aria-hidden />} onClick={handleRefreshAll}>
                                刷新
                            </GateButton>
                            <CreateButton iconSize={14} size="xs" h={32} px={12} radius={99} onClick={() => setCreateOpen(true)}>
                                新建上下文引擎
                            </CreateButton>
                        </div>
                    </div>

                    {/* 滚动条挪到右侧留白，卡片右端与「新建上下文引擎」按钮对齐。 */}
                    <div ref={scrollOffset.ref} style={scrollOffset.style} className="min-h-0 flex-1 overflow-y-auto">
                        {wikisQuery.isLoading ? (
                            <KnowledgeCardsSkeleton />
                        ) : wikisQuery.error ? (
                            <GateAlert
                                type="error"
                                title="上下文引擎列表加载失败"
                                rightSection={<GateButton type="secondary" size="xs" onClick={() => void wikisQuery.refetch()}>重试</GateButton>}
                            >
                                {wikisQuery.error instanceof Error ? wikisQuery.error.message : '请稍后重试'}
                            </GateAlert>
                        ) : wikiItems.length === 0 ? (
                            <EmptyState className="py-24" label="暂无上下文引擎" action={(
                                <GateButton type="secondary" size="xs" radius={99} onClick={() => setCreateOpen(true)}>
                                    新建上下文引擎
                                </GateButton>
                            )} />
                        ) : filteredWikis.length === 0 ? (
                            <EmptyState className="py-24" label="没有匹配的上下文引擎" />
                        ) : (
                            <div className="grid grid-cols-[repeat(auto-fill,minmax(280px,1fr))] gap-3">
                                {filteredWikis.map((wiki) => (
                                    <WikiListItem
                                        key={wiki.id}
                                        wiki={wiki}
                                        selected={selectedWikiId === wiki.id && drawerOpen}
                                        onClick={() => handleSelectWiki(wiki)}
                                    />
                                ))}
                            </div>
                        )}
                    </div>
                        </div>
                    </section>
                </div>
            </div>
            {/* Drawer: wiki detail — chrome follows the BUG/需求 detail drawers
                (rounded 16px floating surface, 48px header, soft action pills). */}
            <style>{`
                [data-node-id="361:31786"] {
                    --detail-drawer-header-height: 48px;
                    background: var(--detail-drawer-bg, var(--color-bg-primary)) !important;
                    border: 0 !important;
                    outline: 0 !important;
                    top: calc(var(--right-drawer-top-offset, 0px) + 10px) !important;
                    right: 10px !important;
                    height: calc(100dvh - var(--right-drawer-top-offset, 0px) - 20px) !important;
                    max-height: calc(100dvh - var(--right-drawer-top-offset, 0px) - 20px) !important;
                    border-radius: 16px !important;
                    overflow: hidden;
                    box-shadow: -16px 0 40px var(--app-shadow-pop), -4px 0 12px var(--app-shadow-soft) !important;
                }
                .classic-dark [data-node-id="361:31786"] {
                    --detail-drawer-bg: color-mix(in srgb, var(--color-bg-primary) 94%, var(--color-text-text-primary));
                }
                [data-node-id="361:31786"] .kb-detail-action-group,
                [data-node-id="361:31786"] .kb-detail-icon-button {
                    border: 0;
                    background: var(--color-cmpt-button-soft, var(--app-surface-alt));
                }
                [data-node-id="361:31786"] .kb-detail-action-group {
                    border-radius: 99px;
                }
                [data-node-id="361:31786"] .kb-detail-icon-button {
                    border-radius: 0;
                }
                [data-node-id="361:31786"] .kb-detail-icon-button:hover,
                [data-node-id="361:31786"] .kb-detail-icon-button:focus-visible {
                    background: var(--color-cmpt-button-soft-active, var(--app-surface-alt));
                }
            `}</style>
            <RightDrawer
                open={drawerOpen}
                onOpenChange={(open) => { if (!open) handleCloseDrawer(); }}
                width="min(1184px, calc(100vw - 48px))"
                dataNodeId="361:31786"
            >
                {!selectedWiki ? (
                    <div className="flex h-full items-center justify-center bg-[var(--detail-drawer-bg,var(--color-bg-primary,#fff))]">
                        <EmptyState label="上下文引擎不存在或已被删除" />
                    </div>
                ) : (
                    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--detail-drawer-bg,var(--color-bg-primary,#fff))] [--section-header-font-size:14px] [--section-header-marker-height:12px] [--section-header-marker-width:2px]">
                        <div className="detail-header-compact flex shrink-0 items-center justify-between gap-6 border-t-0 border-x-0 border-b border-solid border-b-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--detail-drawer-bg,var(--color-bg-primary,#fff))] px-6" style={{ height: 'var(--detail-drawer-header-height, 48px)', flex: '0 0 var(--detail-drawer-header-height, 48px)' }}>
                            <div className="flex min-w-0 flex-1 items-center gap-2">
                                <div className="min-w-0 flex-1 truncate text-[14px] font-semibold leading-5 text-[var(--color-text-text-primary,#070808)]">
                                    上下文引擎详情
                                </div>
                                <CodriveTag variant="status" tone="muted" className="shrink-0">{selectedWiki.id}</CodriveTag>
                            </div>
                            <div className="kb-detail-toolbar flex shrink-0 items-center gap-3">
                                <div className="kb-detail-action-group flex h-[30px] shrink-0 items-center overflow-hidden rounded-full">
                                    <GateTooltip label="刷新">
                                        <button
                                            type="button"
                                            aria-label="刷新"
                                            className="kb-detail-icon-button flex h-[30px] w-[30px] cursor-pointer items-center justify-center text-[var(--color-icon-icon-secondary,#484b51)] transition-colors hover:text-[var(--color-text-text-primary,#070808)]"
                                            onClick={handleRefreshAll}
                                        >
                                            <IconRefresh size={16} stroke={1.5} aria-hidden />
                                        </button>
                                    </GateTooltip>
                                </div>
                                <GateTooltip label="关闭">
                                    <button
                                        type="button"
                                        aria-label="关闭"
                                        className="detail-header-close flex size-[30px] shrink-0 cursor-pointer items-center justify-center rounded-full text-[var(--color-icon-icon-secondary,#484b51)] transition-colors hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)] hover:text-[var(--color-text-text-primary,#070808)]"
                                        onClick={handleCloseDrawer}
                                    >
                                        <IconX size={16} stroke={1.5} aria-hidden />
                                    </button>
                                </GateTooltip>
                            </div>
                        </div>

                        <main className="min-h-0 w-full flex-1 overflow-x-hidden overflow-y-auto bg-[var(--detail-drawer-bg,var(--color-bg-primary,#fff))] py-6 pl-6 pr-10 [scrollbar-gutter:stable]">
                            <div className="flex min-w-full w-full flex-col gap-6">
                                <WikiHeaderCard
                                    wiki={selectedWiki}
                                    docCount={documentItems.length}
                                    userCount={currentUserCount}
                                />

                                <div className="flex min-h-[560px] w-full flex-col gap-6">
                                    <ManagementTabs
                                        items={[{ value: 'document', label: '文档预览' }, { value: 'permissions', label: '成员权限' }]}
                                        value={activeTab}
                                        onChange={(value) => setActiveTab(value as typeof activeTab)}
                                    />

                                    {activeTab === 'document' ? (
                                        <div className="grid min-w-0 grid-cols-[320px_minmax(0,1fr)] gap-4">
                                            <div className="min-h-[480px]">
                                                {documentTree.length > 0 ? (
                                                    <DocumentTreeCard
                                                        tree={documentTree}
                                                        expandedKeys={expandedDocKeys}
                                                        selectedPath={documentParams.path}
                                                        isFetching={documentsQuery.isFetching}
                                                        onToggle={handleToggleDocNode}
                                                        onSelect={handleSelectDocPath}
                                                        onExpandAll={() => setExpandedDocKeys(collectDirectoryKeys(documentTree))}
                                                        onRefresh={() => void documentsQuery.refetch()}
                                                    />
                                                ) : (
                                                    <section className="flex h-full min-h-[480px] items-center justify-center rounded-[12px] border border-dashed border-[var(--color-line-border-strong,#dfe0e2)] bg-[var(--color-bg-secondary,#fafafa)]">
                                                        <EmptyState label={documentsQuery.isFetching ? '加载中…' : '暂无文档'} />
                                                    </section>
                                                )}
                                            </div>
                                            <div className="flex min-h-[480px] flex-col">
                                                <div className="mb-4 flex flex-col gap-1">
                                                    <div className="flex h-8 items-center">
                                                        <SectionHeaderTitle title={documentQuery.data?.title ||
                                                            selectedDocumentSummary?.title ||
                                                            (documentParams.path
                                                                ? documentFileName(documentParams.path)
                                                                : '请选择文档')} />
                                                    </div>
                                                    {documentParams.path ? (
                                                        <div className="truncate font-mono text-[12px] text-[var(--color-text-text-secondary,#84888c)]">
                                                            {documentParams.path}
                                                        </div>
                                                    ) : null}
                                                    {selectedDocumentSummary?.summary ? (
                                                        <div className="line-clamp-2 text-[12px] leading-5 text-[var(--color-text-text-secondary,#84888c)]">
                                                            {selectedDocumentSummary.summary}
                                                        </div>
                                                    ) : null}
                                                </div>
                                                <div className="min-h-[440px] flex-1 overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-border-strong,#dfe0e2)] bg-[var(--color-bg-secondary,#fafafa)]">
                                                    {documentQuery.isFetching ? (
                                                        <div className="flex h-full min-h-[440px] items-center justify-center bg-[var(--color-bg-primary,#fff)]">
                                                            <Loading />
                                                        </div>
                                                    ) : documentQuery.data ? (
                                                        <div className="h-full min-h-[440px] overflow-auto bg-[var(--color-bg-primary,#fff)] px-6 py-5">
                                                            <ArtifactPreviewBody
                                                                fileName={documentQuery.data.path || 'document.md'}
                                                                body={documentQuery.data.contentRaw || documentQuery.data.contentRendered || ''}
                                                                scrollClassName="min-h-full"
                                                                plainPreClassName="m-0 whitespace-pre-wrap break-words font-mono text-[13px] leading-7 text-[var(--color-text-text-primary,#070808)]"
                                                                previewSource="task-result"
                                                            />
                                                        </div>
                                                    ) : (
                                                        <div className="flex h-full min-h-[440px] items-center justify-center bg-[var(--color-bg-primary,#fff)]">
                                                            <EmptyState label={documentItems.length > 0 ? '请从左侧目录选择文档' : '暂无文档'} />
                                                        </div>
                                                    )}
                                                </div>
                                            </div>
                                        </div>
                                    ) : (
                                        <div data-node-id="361:33044" className="flex items-start gap-4">
                                            <aside className="box-border flex h-full min-h-0 w-[284px] shrink-0 flex-col gap-10 overflow-x-hidden overflow-y-auto border-y-0 border-r-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-4 py-6 [scrollbar-gutter:stable] [&_[role=button]:hover]:bg-[var(--color-bg-secondary,#fafafa)]" aria-label="授权设置" data-node-id="361:33045">
                                                <SidebarSection title="授权">
                                                    <div className="flex w-full shrink-0 items-center justify-between px-3">
                                                        <span className="text-[12px] font-normal leading-[1.3] text-[var(--app-text-secondary)]">批量授权</span>
                                                        <button
                                                            type="button"
                                                            aria-pressed={batchGrantOpen}
                                                            className="flex shrink-0 items-center gap-2 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,#070808)]"
                                                            onClick={() => {
                                                                const nextOpen = !batchGrantOpen;
                                                                setBatchGrantOpen(nextOpen);
                                                                setPermissionMode(nextOpen ? 'batch' : 'single');
                                                                setPermissionBusinessIds([]);
                                                            }}
                                                        >
                                                            <span className={[
                                                                'flex size-4 items-center justify-center rounded-[3px] border border-solid',
                                                                batchGrantOpen
                                                                    ? 'border-[var(--color-cmpt-button-primary,#303236)] bg-[var(--color-cmpt-button-primary,#303236)] text-[var(--color-text-inverse-primary,#fff)]'
                                                                    : 'border-[var(--color-line-border-strong,#dfe0e2)] bg-[var(--color-bg-primary,#fff)] text-transparent',
                                                            ].join(' ')}>
                                                                <svg className="size-3" viewBox="0 0 12 12" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                                                                    <path d="M10 3L4.75 8.25L2 5.5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                                                                </svg>
                                                            </span>
                                                        </button>
                                                    </div>

                                                    <div className="flex w-full shrink-0 flex-col items-start gap-6">
                                                    {batchGrantOpen || permissionMode === 'batch' ? (
                                                        <div className="flex w-full flex-col items-start gap-6">
                                                            <div className="flex w-full flex-col gap-1">
                                                                <FieldLabel>所属空间</FieldLabel>
                                                                <GateSelect
                                                                    data={spaceOptions}
                                                                    value={pickerSpaceId ?? null}
                                                                    onChange={(value: string | null) => {
                                                                        setPickerSpaceId(value || undefined);
                                                                        setPermissionBusinessIds([]);
                                                                    }}
                                                                    placeholder="选择空间"
                                                                    clearable={false}
                                                                />
                                                            </div>
                                                            <div className="flex w-full flex-col gap-1">
                                                                <FieldLabel required>业务线</FieldLabel>
                                                                <GateMultiSelect
                                                                    data={createBusinessLineOptions}
                                                                    value={permissionBusinessIds}
                                                                    onChange={setPermissionBusinessIds}
                                                                    placeholder="选择后将授权该业务线下所有成员"
                                                                    disabled={!pickerSpaceId || isBusinessesLoading || selectableBusinessLineCount === 0}
                                                                    loading={isBusinessesLoading}
                                                                    clearable
                                                                />
                                                            </div>
                                                            <div className="flex w-full flex-col gap-1">
                                                                <FieldLabel required>权限</FieldLabel>
                                                                <GateSelect
                                                                    data={PERMISSION_OPTIONS}
                                                                    value={permissionValue}
                                                                    onChange={(value: string | null) => setPermissionValue(value || 'Write')}
                                                                    clearable={false}
                                                                />
                                                            </div>
                                                            {selectableBusinessLineCount === 0 ? (
                                                                <GateAlert type="warning">
                                                                    {pickerSpaceId ? '当前空间暂无可选业务线' : '请先选择空间'}
                                                                </GateAlert>
                                                            ) : null}
                                                        </div>
                                                    ) : (
                                                        <div className="flex w-full flex-col items-start gap-6">
                                                            <div className="flex w-full flex-col gap-1">
                                                                <FieldLabel required>用户</FieldLabel>
                                                                <SearchInput
                                                                    value={permissionIdentity}
                                                                    onChange={(event) => setPermissionIdentity(event.currentTarget.value)}
                                                                    onKeyDown={(event) => {
                                                                        if (event.key !== 'Enter' || event.nativeEvent.isComposing) return;
                                                                        const nextIdentity = event.currentTarget.value.trim();
                                                                        if (!nextIdentity) return;
                                                                        event.preventDefault();
                                                                        setUserQuery(nextIdentity);
                                                                        void handleGrantUsers();
                                                                    }}
                                                                    onClear={() => {
                                                                        setPermissionIdentity('');
                                                                        setUserQuery('');
                                                                    }}
                                                                    loading={usersQuery.isFetching}
                                                                    placeholder="搜索或输入identify"
                                                                />
                                                            </div>
                                                            <div className="flex w-full flex-col gap-1">
                                                                <FieldLabel required>权限</FieldLabel>
                                                                <GateSelect
                                                                    data={PERMISSION_OPTIONS}
                                                                    value={permissionValue}
                                                                    onChange={(value: string | null) => setPermissionValue(value || 'Write')}
                                                                    clearable={false}
                                                                />
                                                            </div>
                                                        </div>
                                                    )}

                                                    {selectableBusinessLineCount === 0 && (batchGrantOpen || permissionMode === 'batch') ? null : (
                                                        <button
                                                            type="button"
                                                            className="flex h-9 w-full shrink-0 items-center justify-center rounded-[99px] bg-[var(--color-cmpt-button-primary,#303236)] px-4 text-center text-[14px] font-medium leading-[1.3] text-[var(--color-text-inverse-primary,#fff)] transition disabled:cursor-not-allowed disabled:opacity-50"
                                                            disabled={
                                                                batchGrantOpen || permissionMode === 'batch'
                                                                    ? !selectedWikiId || !pickerSpaceId || selectableBusinessLineCount === 0 || grantBusinessLinesMutation.isPending
                                                                    : !selectedWikiId || grantUsersMutation.isPending
                                                            }
                                                            onClick={() => void handleGrantUsers()}
                                                        >
                                                            {grantUsersMutation.isPending || grantBusinessLinesMutation.isPending ? '授权中…' : '授权'}
                                                        </button>
                                                    )}
                                                    </div>
                                                </SidebarSection>

                                                {!batchGrantOpen && usersQuery.data?.items?.length ? (
                                                    <SidebarSection title="最近搜索">
                                                        <div className="flex w-full flex-col gap-2">
                                                            {usersQuery.data.items.slice(0, 6).map((user, index) => (
                                                                <button
                                                                    key={user.id || user.identity || index}
                                                                    type="button"
                                                                    className="flex min-w-0 items-center gap-2 rounded-lg border border-solid border-[var(--color-line-border-strong,#dfe0e2)] bg-[var(--color-bg-secondary,#fafafa)] px-3 py-2 text-left transition hover:border-[var(--color-text-text-primary,#070808)] hover:bg-[var(--color-bg-primary,#fff)]"
                                                                    onClick={() => setPermissionIdentity(user.identity || user.email || user.id || '')}
                                                                >
                                                                    <GateAvatar
                                                                        size={28}
                                                                        src={user.avatarUrl || undefined}
                                                                        className="shrink-0 !bg-[var(--app-accent)] !text-[11px] !text-white"
                                                                    >
                                                                        {!user.avatarUrl && userInitial(user.name, user.identity || user.email)}
                                                                    </GateAvatar>
                                                                    <div className="min-w-0 flex-1">
                                                                        <div className="truncate text-[12.5px] font-medium text-[var(--color-text-text-primary,#070808)]">
                                                                            {user.name || user.identity || user.email || '未命名用户'}
                                                                        </div>
                                                                        <div className="truncate font-mono text-[11px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                                                                            {user.identity || user.email || user.id}
                                                                        </div>
                                                                    </div>
                                                                </button>
                                                            ))}
                                                        </div>
                                                    </SidebarSection>
                                                ) : null}
                                            </aside>


                                            <section className="flex min-h-0 min-w-0 flex-1 flex-col items-stretch gap-2" data-node-id="361:33051">
                                                <div className="flex h-8 w-full shrink-0 items-center justify-between gap-4">
                                                    <SectionHeaderTitle title="已授权成员" />
                                                    <div className="flex shrink-0 flex-col items-end gap-1 whitespace-nowrap">
                                                        <p className="m-0 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                                                            已授权 {currentUserCount}人
                                                        </p>
                                                    </div>
                                                </div>
                                                    <div className="flex shrink-0 items-center gap-2">
                                                        <button
                                                            type="button"
                                                            className="flex h-7 shrink-0 items-center justify-center gap-1 rounded-[99px] bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-3 text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] transition hover:bg-[var(--color-bg-secondary,#fafafa)] disabled:opacity-50"
                                                            disabled={wikiUsersQuery.isFetching}
                                                            onClick={() => void wikiUsersQuery.refetch()}
                                                            aria-label="刷新授权用户"
                                                        >
                                                            {wikiUsersQuery.isFetching ? <Loading /> : <TreeRefreshIcon className="size-[14px]" />}
                                                            刷新
                                                        </button>
                                                    </div>
                                                    <div className="relative flex w-full min-w-0 flex-col items-start">
                                                        {wikiUsersQuery.isFetching ? (
                                                            <div className="absolute inset-0 z-10 flex items-center justify-center bg-[rgba(255,255,255,0.6)]">
                                                                <Loading />
                                                            </div>
                                                        ) : null}
                                                        {wikiUsersQuery.error ? (
                                                            <div className="w-full p-4">
                                                                <GateAlert type="error">
                                                                    {wikiUsersQuery.error instanceof Error ? wikiUsersQuery.error.message : '授权用户加载失败'}
                                                                </GateAlert>
                                                            </div>
                                                        ) : currentUserCount === 0 ? (
                                                            <div className="flex w-full items-center justify-center py-10">
                                                                <EmptyState label="暂无授权成员" />
                                                            </div>
                                                        ) : (
                                                            <div className="w-full overflow-auto">
                                                                <div className="flex h-9 w-full shrink-0 items-center gap-4 rounded-[8px] bg-[var(--color-bg-secondary,#fafafa)]">
                                                                    <div className="flex w-[280px] shrink-0 items-center p-2 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">用户</div>
                                                                    <div className="flex min-w-0 flex-1 items-center p-2 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">权限</div>
                                                                    <div className="flex min-w-0 flex-1 items-center p-2 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">状态</div>
                                                                    <div className="flex w-[140px] shrink-0 items-end p-2 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">时间</div>
                                                                </div>
                                                                <div className="flex w-full flex-col items-start">
                                                                    {(wikiUsersQuery.data?.users ?? []).map((user) => (
                                                                        <div key={user.identity} className="flex w-full shrink-0 items-center gap-4 py-4">
                                                                            <div className="flex w-[280px] shrink-0 items-center gap-1 px-2">
                                                                                <div className="flex items-center justify-center gap-2">
                                                                                    <GateAvatar
                                                                                        size={36}
                                                                                        src={user.avatarUrl || undefined}
                                                                                        className="shrink-0 !bg-[#fbc1bf] !text-[12px] !font-medium !text-[var(--color-bg-inverse-primary,#070808)]"
                                                                                    >
                                                                                        {!user.avatarUrl && userInitial(user.displayName, user.identity)}
                                                                                    </GateAvatar>
                                                                                    <div className="flex min-w-0 flex-col items-start justify-center gap-1 whitespace-nowrap">
                                                                                        <div className="truncate text-[14px] font-medium leading-[1.5] text-[var(--color-text-text-primary,#070808)]">
                                                                                            {user.displayName || user.identity}
                                                                                        </div>
                                                                                        <div className="truncate text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                                                                                            {user.email || user.identity}
                                                                                        </div>
                                                                                    </div>
                                                                                </div>
                                                                            </div>
                                                                            <div className="flex min-w-0 flex-1 flex-col items-start px-2">
                                                                                <CodriveTag variant="priority" tone={user.permission === 'Write' ? 'p0' : 'p2'}>
                                                                                    {user.permission}
                                                                                </CodriveTag>
                                                                            </div>
                                                                            <div className="flex min-w-0 flex-1 items-center px-2 text-[14px] font-medium leading-[1.5] text-[var(--color-text-text-primary,#070808)]">
                                                                                {user.status || '-'}
                                                                            </div>
                                                                            <div className="flex w-[140px] shrink-0 items-center justify-center px-2 text-[14px] font-medium leading-[1.5] text-[var(--color-text-text-primary,#070808)]">
                                                                                {formatNexusDateTime(user.grantedAt)}
                                                                            </div>
                                                                        </div>
                                                                    ))}
                                                                </div>
                                                            </div>
                                                        )}
                                                    </div>
                                            </section>
                                        </div>
                                    )}
                                </div>
                            </div>
                        </main>

                        <div className="flex shrink-0 items-center justify-end gap-3 border-b-0 border-x-0 border-t border-solid border-t-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--detail-drawer-bg,var(--color-bg-primary,#fff))] px-6 pb-5 pt-4" data-node-id="361:31823">
                            <GateButton type="red" size="md" loading={deleteWikiMutation.isPending} onClick={handleDeleteWiki}>
                                删除
                            </GateButton>
                            <GateButton type="primary" size="md" onClick={handleRefreshAll}>
                                刷新
                            </GateButton>
                        </div>
                    </div>
                )}
            </RightDrawer>

            <Dialog open={createOpen} onOpenChange={(nextOpen) => { if (!nextOpen) handleCloseCreateDialog(); }}>
                <Dialog.Content
                    type="md"
                    styles={{ content: { width: 588, maxWidth: 'calc(100vw - 48px)', flex: '0 0 588px', borderRadius: 12 } }}
                    withCloseButton
                    closeOnClickOutside={!createWikiMutation.isPending}
                    closeOnEscape={!createWikiMutation.isPending}
                    data-node-id="197:33923"
                >
                    <Dialog.Header className="flex w-full items-start gap-4 px-8 pb-4 pt-8">
                        <div className="min-w-0 flex-1">
                            <h2 className="m-0 text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">创建上下文引擎</h2>
                            <p className="m-0 mt-0.5 text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                选择业务线后，成员可在列表中看到并访问该上下文引擎。
                            </p>
                        </div>
                    </Dialog.Header>

                    <Dialog.Body className="flex flex-col gap-6">
                        <GateAlert type="info">
                            上下文引擎的可访问范围由所选业务线决定：非管理员用户只能看到其所属业务线命中的上下文引擎。
                        </GateAlert>

                        <div className="flex flex-col gap-4">
                            <div className="flex flex-col gap-1">
                                <FieldLabel required>上下文引擎名称</FieldLabel>
                                <GateInput
                                    type="primary"
                                    size="md"
                                    value={createDisplayName}
                                    onChange={(event) => setCreateDisplayName(event.currentTarget.value)}
                                    placeholder="例如：CRM 业务上下文引擎"
                                    leftSection={<NexusTextIcon className="size-4" />}
                                    className="w-full"
                                    styles={{ input: { borderRadius: 6, background: 'var(--color-cmpt-input,var(--app-surface-alt))' } }}
                                />
                            </div>

                            <div className="flex flex-col gap-1">
                                <FieldLabel required>所属空间</FieldLabel>
                                <GateSelect
                                    data={spaceOptions}
                                    value={pickerSpaceId ?? null}
                                    onChange={(value: string | null) => {
                                        setPickerSpaceId(value || undefined);
                                        setCreateBusinessIds([]);
                                    }}
                                    placeholder="选择空间"
                                    inlineSearchable
                                    className="w-full"
                                    styles={{ input: { borderRadius: 6, background: 'var(--color-cmpt-input,var(--app-surface-alt))' } }}
                                />
                                <p className="m-0 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">业务线归属空间，先选空间再选业务线。</p>
                            </div>

                            <div className="flex flex-col gap-1">
                                <FieldLabel required>可见业务线</FieldLabel>
                                {pickerSpaceId ? (
                                    <GateMultiSelect
                                        data={createBusinessLineOptions}
                                        value={createBusinessIds}
                                        onChange={setCreateBusinessIds}
                                        placeholder={isBusinessesLoading ? '业务线加载中...' : '选择至少一条业务线'}
                                        disabled={isBusinessesLoading}
                                        inlineSearchable
                                        enablePill
                                        className="w-full"
                                        styles={{ input: { borderRadius: 6, background: 'var(--color-cmpt-input,var(--app-surface-alt))' } }}
                                    />
                                ) : (
                                    <GateAlert type="warning">请先在上方选择空间，以加载该空间下的业务线。</GateAlert>
                                )}
                                <p className="m-0 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">选择后，所属业务线成员可在列表中看到该上下文引擎。</p>
                            </div>

                            <div className="flex flex-col gap-1">
                                <FieldLabel>分类</FieldLabel>
                                <GateSelect
                                    data={CLASSIFICATION_OPTIONS}
                                    value="Business"
                                    disabled
                                    className="w-full"
                                    styles={{ input: { borderRadius: 6, background: 'var(--color-cmpt-input,var(--app-surface-alt))' } }}
                                />
                                <p className="m-0 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">业务上下文引擎，用于沉淀业务文档、规范与最佳实践。</p>
                            </div>
                        </div>
                    </Dialog.Body>

                    <Dialog.Footer className="flex w-full justify-end gap-3 px-8 pb-8 pt-4">
                        <GateButton type="secondary" size="md" disabled={createWikiMutation.isPending} onClick={handleCloseCreateDialog}>取消</GateButton>
                        <GateButton
                            type="primary"
                            size="md"
                            loading={createWikiMutation.isPending}
                            disabled={isBusinessesLoading || selectableBusinessLineCount === 0}
                            onClick={() => void handleCreateWiki()}
                        >
                            创建
                        </GateButton>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>

            <DangerConfirmDialog
                open={deleteConfirmOpen}
                onOpenChange={(open) => {
                    if (!open) setDeleteConfirmOpen(false);
                }}
                title="删除上下文引擎"
                description={`确认删除「${selectedWiki?.name || selectedWiki?.id || '当前上下文引擎'}」吗？删除后 Nexus 中的上下文引擎会同步移除。`}
                confirmText="删除"
                cancelText="取消"
                loading={deleteWikiMutation.isPending}
                onConfirm={() => void handleConfirmDeleteWiki()}
            />
        </div>
    );
}
