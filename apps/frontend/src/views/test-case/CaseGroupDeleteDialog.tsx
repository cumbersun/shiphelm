import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Modal, Radio, RadioGroup } from '@gate/gate-ui';
import type { CaseGroupDeleteCheck, CaseGroupDeleteMode } from '@/api/testCase';

/**
 * 普通集合删除既有分组的确认弹框（2026-11-25，§5.3 结构规则）：空分组直接确认；非空二选一——
 * 移到上一级（默认，只删这一层）/ 连同用例一起删除（用例进回收站）。删除立即生效，不进草稿。
 */

export interface CaseGroupDeleteTarget {
    groupId: string;
    name: string;
    /** 移到上一级时的去处：父分组名，顶层分组为集合名 */
    targetName: string;
    check: CaseGroupDeleteCheck;
}

interface CaseGroupDeleteDialogProps {
    target: CaseGroupDeleteTarget | null;
    submitting: boolean;
    onCancel: () => void;
    onConfirm: (mode: CaseGroupDeleteMode) => void;
}

export function CaseGroupDeleteDialog({ target, submitting, onCancel, onConfirm }: CaseGroupDeleteDialogProps) {
    const { t } = useTranslation();
    const [mode, setMode] = useState<CaseGroupDeleteMode>('LIFT');
    useEffect(() => {
        if (target) setMode('LIFT');
    }, [target]);
    const empty = !target || (target.check.subtree_group_count === 0 && target.check.subtree_case_count === 0);

    const option = (value: CaseGroupDeleteMode, title: string, description: string) => (
        <label
            className={`flex cursor-pointer items-start gap-3 rounded-[8px] border border-solid p-3 transition-colors ${mode === value
                ? 'border-[var(--color-text-text-primary,var(--app-text))] bg-[var(--color-cmpt-input,var(--app-surface-alt))]'
                : 'border-transparent bg-[var(--color-cmpt-input,var(--app-surface-alt))]'}`}
        >
            <Radio value={value} />
            <span className="flex flex-col gap-1">
                <span className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">{title}</span>
                <span className="text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{description}</span>
            </span>
        </label>
    );

    return (
        <Modal
            opened={Boolean(target)}
            title={target ? t('caseManagement.groupDelete.title', { name: target.name }) : ''}
            onClose={onCancel}
            closeOnClickOutside={!submitting}
            closeOnEscape={!submitting}
            type="sm"
        >
            {target ? (
                <div className="flex flex-col gap-3 px-1 py-2">
                    {empty ? (
                        <div className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            {t('caseManagement.groupDelete.emptyDescription')}
                        </div>
                    ) : (
                        <RadioGroup value={mode} onChange={(value) => setMode(value as CaseGroupDeleteMode)}>
                            <div className="flex flex-col gap-2">
                                {option('LIFT', t('caseManagement.groupDelete.liftTitle'), t('caseManagement.groupDelete.liftDescription', {
                                    groups: target.check.children_count,
                                    cases: target.check.case_count,
                                    target: target.targetName,
                                }))}
                                {option('RECYCLE', t('caseManagement.groupDelete.recycleTitle'), t('caseManagement.groupDelete.recycleDescription', {
                                    groups: target.check.subtree_group_count,
                                    cases: target.check.subtree_case_count,
                                }))}
                            </div>
                        </RadioGroup>
                    )}
                    <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.groupDelete.immediateHint')}</div>
                </div>
            ) : null}
            <Modal.Footer>
                <div className="flex w-full justify-end gap-2">
                    <Button type="secondary" h={32} px={16} radius={99} disabled={submitting} onClick={onCancel}>
                        {t('caseManagement.common.cancel')}
                    </Button>
                    <Button type="red" h={32} px={16} radius={99} loading={submitting} onClick={() => onConfirm(empty ? 'LIFT' : mode)}>
                        {t('caseManagement.groupDelete.confirm')}
                    </Button>
                </div>
            </Modal.Footer>
        </Modal>
    );
}
