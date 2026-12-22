import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Modal, Radio } from '@gate/gate-ui';
import { Tag } from '@/ui';
import type {
    CaseCommitConflictItem,
    CaseDraftOp,
    CaseGraphCase,
    CaseMergeConflictEntry,
} from '@/api/testCase';
import type { CaseDraftMergeDialogState } from './useCaseDraft';
import { getCommitConflictKindLabel, getDraftOpLabel } from './enums';

/**
 * 冲突 UI：commit 三方冲突对话框（MERGE 三列对比 / 校验违规 / 未知标签清单，
 * 支持「以我的为准重试」与逐条「放弃本地该条」）+ 本人多会话草稿 merge 选边对话框。
 */

function conflictCaseTitle(key: string, casesById: Map<string, CaseGraphCase>, ops: Record<string, CaseDraftOp>): string {
    const caseItem = casesById.get(key);
    if (caseItem) return `#${caseItem.display_no} ${caseItem.data.title}`;
    const op = ops[key];
    if (op?.data?.title) return op.data.title;
    return key;
}

function MergeConflictTable({ conflicts }: { conflicts: CaseMergeConflictEntry[] }) {
    const { t } = useTranslation();
    return (
        <div className="overflow-x-auto rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))]">
            <table className="w-full border-collapse text-[12px]">
                <thead>
                    <tr className="text-left text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                        <th className="px-2 py-1.5 font-normal">{t('caseManagement.draft.conflictColElement')}</th>
                        <th className="px-2 py-1.5 font-normal">{t('caseManagement.draft.conflictColKey')}</th>
                        <th className="px-2 py-1.5 font-normal">{t('caseManagement.draft.conflictColBase')}</th>
                        <th className="px-2 py-1.5 font-normal">{t('caseManagement.draft.conflictColMine')}</th>
                        <th className="px-2 py-1.5 font-normal">{t('caseManagement.draft.conflictColTheirs')}</th>
                    </tr>
                </thead>
                <tbody>
                    {conflicts.map((entry, index) => (
                        <tr key={`${entry.element}-${entry.key}-${index}`} className="border-0 border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] align-top">
                            <td className="whitespace-nowrap px-2 py-1.5 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{entry.element}</td>
                            <td className="whitespace-nowrap px-2 py-1.5">{entry.key}</td>
                            <td className="whitespace-pre-wrap break-words px-2 py-1.5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{entry.base || '-'}</td>
                            <td className="whitespace-pre-wrap break-words px-2 py-1.5">{entry.mine || '-'}</td>
                            <td className="whitespace-pre-wrap break-words px-2 py-1.5">{entry.theirs || '-'}</td>
                        </tr>
                    ))}
                </tbody>
            </table>
        </div>
    );
}

interface CaseCommitConflictDialogProps {
    conflicts: CaseCommitConflictItem[] | null;
    casesById: Map<string, CaseGraphCase>;
    draftOps: Record<string, CaseDraftOp>;
    retrying: boolean;
    onRetryKeepMine: () => void;
    onDiscardOp: (caseId: string) => void;
    onClose: () => void;
}

/** 保存（commit）409/冲突结构的三方冲突对话框：按用例分组展示。 */
export function CaseCommitConflictDialog({ conflicts, casesById, draftOps, retrying, onRetryKeepMine, onDiscardOp, onClose }: CaseCommitConflictDialogProps) {
    const { t } = useTranslation();
    const hasMerge = (conflicts ?? []).some((item) => item.kind === 'MERGE');
    return (
        <Modal
            opened={Boolean(conflicts?.length)}
            title={t('caseManagement.draft.commitConflictTitle')}
            onClose={onClose}
            closeOnClickOutside={!retrying}
            closeOnEscape={!retrying}
            type="md"
        >
            <div className="flex max-h-[62vh] flex-col gap-4 overflow-y-auto px-1 py-2">
                <div className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {t('caseManagement.draft.commitConflictDescription')}
                </div>
                {(conflicts ?? []).map((item) => (
                    <div key={`${item.case_id}-${item.kind}`} className="flex flex-col gap-2 rounded-[10px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] p-3">
                        <div className="flex flex-wrap items-center gap-2">
                            <Tag variant="priority" tone="p0">{getCommitConflictKindLabel(item.kind)}</Tag>
                            <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                                {conflictCaseTitle(item.case_id, casesById, draftOps)}
                            </span>
                            <Button type="secondary" size="xs" h={24} px={10} radius={99} disabled={retrying} onClick={() => onDiscardOp(item.case_id)}>
                                {t('caseManagement.draft.discardOne')}
                            </Button>
                        </div>
                        {item.kind === 'MERGE' && item.merge?.conflicts?.length ? (
                            <MergeConflictTable conflicts={item.merge.conflicts} />
                        ) : null}
                        {item.kind === 'FIELD_VALIDATION' && item.violations?.length ? (
                            <ul className="m-0 flex list-none flex-col gap-1 p-0 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                {item.violations.map((violation, index) => (
                                    <li key={`${violation.key}-${index}`}>
                                        <span className="font-medium">{violation.key}</span>：{violation.message}
                                        {violation.valid_values?.length ? `（${violation.valid_values.join(' / ')}）` : ''}
                                    </li>
                                ))}
                            </ul>
                        ) : null}
                        {item.kind === 'TAG_UNKNOWN' ? (
                            <div className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                {t('caseManagement.draft.unknownTags')}
                                {item.tags?.length ? `：${item.tags.join('、')}` : ''}
                            </div>
                        ) : null}
                        {item.kind === 'NOT_FOUND' ? (
                            <div className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                {t('caseManagement.draft.conflictNotFound')}
                            </div>
                        ) : null}
                        {item.kind === 'EXTERNAL_ID' ? (
                            <div className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                {t('caseManagement.draft.conflictExternalId')}
                            </div>
                        ) : null}
                    </div>
                ))}
            </div>
            <Modal.Footer>
                <div className="flex w-full items-center justify-end gap-2">
                    <Button type="secondary" h={32} px={16} radius={99} disabled={retrying} onClick={onClose}>
                        {t('caseManagement.common.close')}
                    </Button>
                    {hasMerge ? (
                        <Button type="primary" h={32} px={16} radius={99} loading={retrying} onClick={onRetryKeepMine}>
                            {t('caseManagement.draft.retryKeepMine')}
                        </Button>
                    ) : null}
                </div>
            </Modal.Footer>
        </Modal>
    );
}

function isElementConflicts(value: unknown): value is CaseMergeConflictEntry[] {
    return Array.isArray(value);
}

function isOpDivergence(value: unknown): value is { stored_op: string; incoming_op: string } {
    return Boolean(value && typeof value === 'object' && 'stored_op' in value);
}

interface CaseDraftMergeDialogProps {
    dialog: CaseDraftMergeDialogState | null;
    casesById: Map<string, CaseGraphCase>;
    onResolve: (chooseMineKeys: string[]) => void;
    resolving: boolean;
    onCancel: () => void;
}

/** 本人多会话草稿合并冲突：逐条展示 stored（另一会话）/ mine（本会话），选一边。 */
export function CaseDraftMergeDialog({ dialog, casesById, onResolve, resolving, onCancel }: CaseDraftMergeDialogProps) {
    const { t } = useTranslation();
    const [choices, setChoices] = useState<Record<string, 'stored' | 'mine'>>({});

    useEffect(() => {
        if (!dialog) return;
        const defaults: Record<string, 'stored' | 'mine'> = {};
        for (const conflict of dialog.conflicts) defaults[conflict.key] = 'stored';
        setChoices(defaults);
    }, [dialog]);

    const summaries = useMemo(() => {
        if (!dialog) return new Map<string, { stored: string; mine: string }>();
        const map = new Map<string, { stored: string; mine: string }>();
        for (const conflict of dialog.conflicts) {
            const stored = dialog.serverPatch.ops[conflict.key];
            const mine = dialog.mineOps[conflict.key];
            map.set(conflict.key, {
                stored: stored ? `${getDraftOpLabel(stored.op)} · ${stored.data?.title || '-'}` : '-',
                mine: mine ? `${getDraftOpLabel(mine.op)} · ${mine.data?.title || '-'}` : '-',
            });
        }
        return map;
    }, [dialog]);

    if (!dialog) return null;
    return (
        <Modal
            opened
            title={t('caseManagement.draft.mergeTitle')}
            onClose={onCancel}
            closeOnClickOutside={false}
            closeOnEscape={!resolving}
            type="md"
        >
            <div className="flex max-h-[62vh] flex-col gap-4 overflow-y-auto px-1 py-2">
                <div className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {t('caseManagement.draft.mergeDescription')}
                </div>
                {dialog.conflicts.map((conflict) => {
                    const summary = summaries.get(conflict.key);
                    const title = conflictCaseTitle(conflict.key, casesById, dialog.mineOps);
                    return (
                        <div key={conflict.key} className="flex flex-col gap-2 rounded-[10px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] p-3">
                            <div className="truncate text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">{title}</div>
                            {isElementConflicts(conflict.conflicts) && conflict.conflicts.length ? (
                                <MergeConflictTable conflicts={conflict.conflicts} />
                            ) : isOpDivergence(conflict.conflicts) ? (
                                <div className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                    {t('caseManagement.draft.mergeOpDivergence', {
                                        stored: getDraftOpLabel(conflict.conflicts.stored_op),
                                        incoming: getDraftOpLabel(conflict.conflicts.incoming_op),
                                    })}
                                </div>
                            ) : null}
                            <Radio.Group
                                value={choices[conflict.key] ?? 'stored'}
                                onChange={(value: string) => setChoices((prev) => ({ ...prev, [conflict.key]: value === 'mine' ? 'mine' : 'stored' }))}
                            >
                                <div className="flex flex-col gap-1.5">
                                    <Radio value="stored" label={`${t('caseManagement.draft.mergeStored')}：${summary?.stored ?? '-'}`} />
                                    <Radio value="mine" label={`${t('caseManagement.draft.mergeMine')}：${summary?.mine ?? '-'}`} />
                                </div>
                            </Radio.Group>
                        </div>
                    );
                })}
            </div>
            <Modal.Footer>
                <div className="flex w-full justify-end gap-2">
                    <Button type="secondary" h={32} px={16} radius={99} disabled={resolving} onClick={onCancel}>
                        {t('caseManagement.common.cancel')}
                    </Button>
                    <Button
                        type="primary"
                        h={32}
                        px={16}
                        radius={99}
                        loading={resolving}
                        onClick={() => onResolve(Object.entries(choices).filter(([, side]) => side === 'mine').map(([key]) => key))}
                    >
                        {t('caseManagement.draft.mergeApply')}
                    </Button>
                </div>
            </Modal.Footer>
        </Modal>
    );
}
