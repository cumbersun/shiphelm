import { useId, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@gate/gate-ui';
import { IconCaretDownFilled } from '@/ui/icons';
import {
    analyzeProjectStakeholders,
    applyProjectStakeholders,
    fetchStakeholderConclusion,
    type ProjectCollaborationRole,
    type ProjectStakeholderConclusion,
    type ProjectStakeholderIssue,
    type ProjectStakeholderSuggestion,
} from '@/api/projectCollaborationApi';
import { useAttachmentsQuery } from '@/api/attachmentApi';
import { resolveAttachmentFileName } from '@/views/requirement-lifecycle/requirementAttachmentModel';
import { PROJECT_DOCUMENT_ENTITY_TYPE } from '../components/ProjectDocumentsPanel';

function analysisSummary(result: ProjectStakeholderConclusion) {
    const documents = result.documents === 0 ? '暂无项目文档。' : `已读取 ${result.readable}/${result.documents} 份项目文档。`;
    const businesses = result.suggested > 0 ? `建议新增 ${result.suggested} 条协作业务线。` : '没有需要新增的协作业务线。';
    const additions = result.existingBusinessesWithAdditions ? `${result.existingBusinessesWithAdditions} 条已有业务线有角色或成员可补充。` : '';
    return `${documents}${result.skipped > 0 ? `跳过 ${result.skipped} 份。` : ''}${businesses}${additions}`;
}

const issueReasonLabels: Record<string, string> = {
    lark_unreadable: '应用无法读取 Lark 文档，请检查应用访问权限或链接',
    document_unreadable: '无法读取上传文件',
    empty_document: '未提取到正文',
    analysis_limit: '超过本次分析的文本容量',
    unsupported_format: '文件格式暂不支持分析',
    subject_conflict: '责任主体与推荐业务线无法核实，请核对原文',
    unknown_role: '角色编码无法识别，请手动选择角色和成员',
    unmatched_business: '未找到唯一匹配的业务线，可手动核对',
    ambiguous_business: '业务线名称存在歧义，可手动核对',
};

function AnalysisIssues({ label, issues }: { label: string; issues?: ProjectStakeholderIssue[] }) {
    const visibleIssues = issues?.filter(({ reason }) => reason !== 'insufficient_evidence' && reason !== 'missing_owner');
    if (!visibleIssues?.length) return null;
    return (
        <div className="mt-2">
            <p className="m-0 font-medium">{label}</p>
            <ul className="m-0 list-disc ps-5">
                {visibleIssues.map(({ name, reason }, index) => (
                    <li key={`${name}-${reason}-${index}`} className="break-words">
                        {name} · {issueReasonLabels[reason] ?? '请核对'}
                    </li>
                ))}
            </ul>
        </div>
    );
}

export type StakeholderDraftRow = {
    business: ProjectStakeholderSuggestion;
    disabled: boolean;
    onRemove: () => void;
    onRoleChange: (roleKey: string, users: string[], remove?: boolean) => void;
};

export function ProjectStakeholderActions({ projectId, renderDraftRow, reviewFooter, existingIds = [], existingAdditions = {}, onExistingAdditions }: {
    projectId: string;
    reviewFooter: HTMLElement | null;
    existingIds?: string[];
    existingAdditions?: Record<string, ProjectCollaborationRole[]>;
    onExistingAdditions?: (roles: Record<string, ProjectCollaborationRole[]>) => void;
    renderDraftRow: (row: StakeholderDraftRow) => ReactNode;
}) {
    const cache = useQueryClient();
    const conclusionKey = ['project-stakeholder-conclusion', projectId];
    const latest = useQuery({ queryKey: conclusionKey, queryFn: () => fetchStakeholderConclusion(projectId), retry: false });
    const documents = useAttachmentsQuery(PROJECT_DOCUMENT_ENTITY_TYPE, projectId);
    const [preview, setPreview] = useState<ProjectStakeholderConclusion | null>(null);
    const [draft, setDraft] = useState<ProjectStakeholderSuggestion[]>([]);
    const [error, setError] = useState('');
    const [historyOpen, setHistoryOpen] = useState(false);
    const historyId = useId();
    const analyze = useMutation({
        mutationFn: () => analyzeProjectStakeholders(projectId),
        onSuccess: (result) => {
            setDraft(result.businesses);
            onExistingAdditions?.(result.existingRoleAdditions ?? {});
            setPreview(result);
            void cache.invalidateQueries({ queryKey: conclusionKey });
        },
    });
    const newLines = draft.filter(({ businessId }) => !existingIds.includes(businessId));
    const existingUpdates = Object.entries(existingAdditions).map(([businessId, roles]) => ({
        businessId, name: '', existingOnly: true, roles,
    }));
    const finishReview = () => {
        setPreview(null);
        setDraft([]);
        onExistingAdditions?.({});
        setError('');
    };
    const save = useMutation({
        mutationFn: () => applyProjectStakeholders(projectId, [...newLines, ...existingUpdates]
            .map(({ businessId, name, existingOnly, roles }) => ({
                businessId, name, ...(existingOnly && { existingOnly }),
                roles: roles.map(({ roleKey, users }) => ({ roleKey, users })),
            }))),
        onSuccess: async () => {
            await Promise.all([
                cache.invalidateQueries({ queryKey: ['project-collaboration', projectId] }),
                cache.invalidateQueries({ queryKey: ['project-detail', projectId] }),
            ]);
            finishReview();
        },
    });
    const errorText = (cause: unknown, fallback: string) => setError(cause instanceof Error ? cause.message : fallback);

    const changeDraftRole = (businessId: string, roleKey: string, users: string[], remove = false) => {
        setDraft((current) => current.map((business) => business.businessId !== businessId ? business : {
            ...business,
            roles: remove ? business.roles.filter((role) => role.roleKey !== roleKey)
                : business.roles.some((role) => role.roleKey === roleKey)
                    ? business.roles.map((role) => role.roleKey === roleKey ? { ...role, users } : role)
                    : [...business.roles, { roleKey, users }],
        }));
    };

    const reviewing = preview && preview.suggested > 0 && (newLines.length > 0 || draft.length === 0);
    const busy = analyze.isPending || save.isPending;
    const documentNames = documents.data?.list.map(({ fileUrl, fileName }) => resolveAttachmentFileName(fileUrl, fileName));

    const reviewActions = reviewing || existingUpdates.length > 0 ? (
        <div className="mt-3 flex w-full flex-wrap justify-end gap-2 border-t border-[var(--app-border)] pt-3">
            <Button type="secondary" size="xs" disabled={busy} onClick={finishReview}>取消</Button>
            <Button type="primary" size="xs" loading={save.isPending} disabled={analyze.isPending || (newLines.length === 0 && existingUpdates.length === 0)}
                onClick={() => { setError(''); save.mutate(undefined, { onError: (cause) => errorText(cause, '保存协作成员失败') }); }}>
                保存协作成员
            </Button>
        </div>
    ) : null;

    const draftRows = reviewing && (
        <div role="group" aria-label="待确认协作业务线及成员" className="flex flex-col gap-4 pt-1">
            {newLines.map((business) => <div key={business.businessId}>
                {renderDraftRow({
                    business,
                    disabled: busy,
                    onRemove: () => setDraft((current) => current.filter(({ businessId }) => businessId !== business.businessId)),
                    onRoleChange: (roleKey, users, remove) => changeDraftRole(business.businessId, roleKey, users, remove),
                })}
            </div>)}
        </div>
    );

    return (
        <>
            <div className="order-1 ms-auto flex max-w-full items-center gap-2">
                <Button type="secondary" size="xxs" h={28} radius={8} px={10}
                    aria-label={analyze.isPending ? '分析中…' : undefined} aria-busy={analyze.isPending}
                    loading={analyze.isPending} disabled={busy}
                    onClick={() => {
                        setHistoryOpen(false);
                        setError('');
                        onExistingAdditions?.({});
                        analyze.mutate(undefined, { onError: (cause) => errorText(cause, '分析失败，请重试') });
                    }}>
                    AI 智能分析项目相关方
                </Button>
                {latest.data && (
                    <Button type="secondary" size="xxs" h={28} w={28} radius={8} px={0}
                        aria-label="最近一次分析结论"
                        aria-expanded={historyOpen} aria-controls={historyId} onClick={() => setHistoryOpen((open) => !open)}>
                        <IconCaretDownFilled size={12} aria-hidden className={historyOpen ? 'rotate-180' : ''} />
                    </Button>
                )}
            </div>
            {(preview || analyze.isPending || error || (historyOpen && latest.data)) && (
                <div className="order-3 box-border w-full min-w-0 space-y-2 ps-[var(--detail-section-indent,0px)] text-[13px]">
                    {analyze.isPending && (
                        <div role="status" className="project-stakeholder-summary rounded-lg border border-solid px-3 py-2 leading-6">
                            <p className="m-0 font-medium">{documentNames ? `正在检查 ${documentNames.length} 份文档` : '正在分析项目相关方…'}</p>
                            {Boolean(documentNames?.length) && <p className="m-0 [overflow-wrap:anywhere]">{documentNames?.join('、')}</p>}
                        </div>
                    )}
                    {historyOpen && latest.data && (
                        <div id={historyId} className="rounded-lg border border-solid border-[var(--app-border)] px-3 py-2 text-[var(--app-text-secondary)]">
                            <p className="m-0 font-medium text-[var(--app-text)]">最近一次分析结论</p>
                            <time dateTime={latest.data.completedAt}>{new Date(latest.data.completedAt).toLocaleString('zh-CN')}</time>
                            <p className="m-0 mt-1">{analysisSummary(latest.data)}</p>
                            {latest.data.suggestions?.map(({ name, roles, owners }) => (
                                <p key={name} className="m-0 mt-1">{name}{roles.length > 0 && ` · ${roles.join('、')}`} · 建议 {owners} 个 Owner 名额</p>
                            ))}
                            {latest.data.aiFailed && <p className="m-0 mt-1">文档 AI 分析失败</p>}
                            <AnalysisIssues label="跳过的文档" issues={latest.data.skippedDocuments} />
                            <AnalysisIssues label="待核对项" issues={latest.data.reviewItems} />
                        </div>
                    )}
                    {preview && (
                        <div role="status" className="project-stakeholder-summary rounded-lg border border-solid px-3 py-2 leading-6">
                            <p className="m-0 font-medium">{analysisSummary(preview)}</p>
                            {preview.documents === 0 && <p className="m-0">
                                {preview.suggested > 0 ? '建议来自关联需求的主导业务线。' : '可先上传文件或添加 Lark 链接。'}
                            </p>}
                            {preview.documents > 0 && preview.readable === 0 && !preview.larkReadFailures && <p className="m-0">未读取到可分析文档，请检查文档权限或文件格式。</p>}
                            {preview.aiFailed && <p className="m-0">文档 AI 分析未成功。关联需求的主导业务线仍可核对。</p>}
                            {Boolean(preview.larkReadFailures) && !preview.skippedDocuments?.length && <p className="m-0">应用未能读取 {preview.larkReadFailures} 份 Lark 文档，请检查应用的文档访问权限。</p>}
                            <AnalysisIssues label="跳过的文档" issues={preview.skippedDocuments} />
                            <AnalysisIssues label="待核对项" issues={preview.reviewItems} />
                        </div>
                    )}
                    {error && <p role="alert" className="m-0 text-[var(--app-danger)]">{error}</p>}
                </div>
            )}
            {reviewFooter ? createPortal(<>{draftRows}{reviewActions}</>, reviewFooter) : draftRows}
        </>
    );
}
