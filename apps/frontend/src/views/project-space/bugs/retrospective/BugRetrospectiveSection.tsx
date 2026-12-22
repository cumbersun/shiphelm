/**
 * @file src/views/project-space/bugs/retrospective/BugRetrospectiveSection.tsx
 * @module bugs/retrospective
 * @description 线上 Bug 复盘草稿、统一提交、失败重试与未提交离开保护。
 * @owner wick-fe
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import { Button, showNotification } from '@gate/gate-ui';
import type { BugEnumItem, BugEnumsMap, PatchBugInput } from '@/api/bugApi';
import type { BugDetail, BugRetrospectivePatch } from '@/types/bug';
import { SectionHeaderTitle, Tag } from '@/ui';
import { DangerConfirmDialog } from '@/ui/DangerConfirmDialog';
import { CollapsibleSectionBody } from '@/ui/CollapsibleSectionBody';
import { useUnsavedChangesGuard } from '@/hooks/useUnsavedChangesGuard';
import { retrospectivePlainText, subscribeRetrospectiveRequiredFields, type RetrospectiveRequiredFieldKey } from '@/components/bug/bugStatusTransitionPanel';
import type { BugInlineRichTextFieldHandle } from '../BugInlineRichTextField';
import { buildMissedTestPatch, getVisibleRetrospectiveFields, normalizeRetrospective, type RetrospectiveFieldDef } from './retrospectiveModel';
import { RetrospectiveNoteRow, RetrospectiveRichTextRow, RetrospectiveSelectRow } from './RetrospectiveFieldRows';
import { RetrospectiveReviewersRow } from './RetrospectiveReviewersRow';
import { buildRetrospectiveSubmission, isRetrospectiveDraftOverLimit } from './retrospectiveDraft';

const REQUIRED_HINT_TEXT = '请填写';
const YES_NO_OPTIONS = [{ value: 'yes', label: '是' }, { value: 'no', label: '否' }];

function lookupEnumLabel(items: BugEnumItem[] | undefined, key: string): string {
    return items?.find((item) => item.key === key)?.cnValue || key;
}

function toEnumOptions(items: BugEnumItem[] | undefined) {
    return (items ?? []).map((item) => ({ value: item.key, label: item.cnValue || item.key }));
}

type BugRetrospectiveSectionProps = {
    bug: BugDetail;
    enums?: BugEnumsMap;
    patching: boolean;
    zIndex?: number;
    onPatch: (p: PatchBugInput) => Promise<unknown>;
};

export function BugRetrospectiveSection(props: BugRetrospectiveSectionProps) {
    return <RetrospectiveForm key={props.bug.id} {...props} />;
}

function RetrospectiveForm({
    bug,
    enums,
    patching,
    zIndex = 1300,
    onPatch,
}: BugRetrospectiveSectionProps) {
    // PRD：默认收起
    const [collapsed, setCollapsed] = useState(true);
    const [requiredHintKeys, setRequiredHintKeys] = useState<RetrospectiveRequiredFieldKey[]>([]);
    const [draft, setDraft] = useState<PatchBugInput>({});
    const draftRef = useRef(draft);
    const editorsRef = useRef(new Map<string, BugInlineRichTextFieldHandle>());
    const submittingRef = useRef(false);
    const [submitting, setSubmitting] = useState(false);
    const [submitError, setSubmitError] = useState('');
    const retrospective = useMemo(() => normalizeRetrospective({
        ...normalizeRetrospective(bug.retrospective),
        ...draft.retrospective,
    }), [bug.retrospective, draft.retrospective]);
    const dirty = Object.keys(buildRetrospectiveSubmission(bug, draft)).length > 0;
    const leaveGuard = useUnsavedChangesGuard(dirty || submitting);
    const disabled = patching || submitting;

    const stage = async (patch: PatchBugInput) => {
        const next = { ...draftRef.current, ...patch };
        if (patch.retrospective) {
            next.retrospective = { ...draftRef.current.retrospective, ...patch.retrospective };
        }
        draftRef.current = next;
        setDraft(next);
        setSubmitError('');
    };

    const collectEditors = async () => {
        const results = await Promise.all(Array.from(editorsRef.current.values(), (editor) => editor.save()));
        if (results.some((saved) => !saved)) {
            setSubmitError('请检查复盘内容的字数或图片上传状态后重试');
            return false;
        }
        if (isRetrospectiveDraftOverLimit(draftRef.current)) {
            setSubmitError('复盘文本不能超过 2000 字，请修改后重试');
            return false;
        }
        return true;
    };

    const toggleCollapse = async () => {
        if (submittingRef.current) return;
        if (collapsed) setCollapsed(false);
        // 折叠动画结束会卸载编辑器，必须先收齐上传结果，不能留下临时图片地址。
        else if (await collectEditors()) setCollapsed(true);
    };

    const submit = async () => {
        if (patching || submittingRef.current) return;
        submittingRef.current = true;
        setSubmitting(true);
        setSubmitError('');
        try {
            // 编辑器可能尚未失焦：先等图片上传并收齐最终 HTML，再发一次 PATCH。
            if (!await collectEditors()) return;
            const patch = buildRetrospectiveSubmission(bug, draftRef.current);
            if (!Object.keys(patch).length) return;
            await onPatch(patch);
            draftRef.current = {};
            setDraft({});
            showNotification({ type: 'success', message: '复盘已提交' });
        } catch {
            setSubmitError('提交失败，修改已保留，请重试');
        } finally {
            submittingRef.current = false;
            setSubmitting(false);
        }
    };

    useEffect(() => subscribeRetrospectiveRequiredFields((keys) => {
        setRequiredHintKeys(keys);
        setCollapsed(false);
        if (Object.keys(buildRetrospectiveSubmission(bug, draftRef.current)).length) {
            setSubmitError('复盘修改尚未提交，请先提交复盘');
        }
    }), [bug]);

    // 关闭校验留下的「请填写」：状态离开已解决（如重新打开）后清掉
    useEffect(() => {
        if (bug.status !== 'resolved') setRequiredHintKeys([]);
    }, [bug.status]);

    const requiredHintFor = (key: RetrospectiveFieldDef['key']) => {
        if (!requiredHintKeys.includes(key as RetrospectiveRequiredFieldKey)) return undefined;
        if (key === 'missedReport' && retrospective.missedReport !== true && retrospective.missedReport !== false) return REQUIRED_HINT_TEXT;
        if (key === 'missedTest' && retrospective.missedTest !== true && retrospective.missedTest !== false) return REQUIRED_HINT_TEXT;
        if (key === 'notMissedTestReason' && !String(retrospective.notMissedTestReason ?? '').trim()) return REQUIRED_HINT_TEXT;
        if ((key === 'improvement' || key === 'solution') && !retrospectivePlainText(retrospective[key])) return REQUIRED_HINT_TEXT;
        return undefined;
    };
    const fields = getVisibleRetrospectiveFields({
        discoveryPhase: bug.discoveryPhase,
        severity: bug.severity,
        retrospective,
    });
    const patchRetrospective = async (patch: BugRetrospectivePatch) => { await stage({ retrospective: patch }); };
    const yesNoValue = (value: boolean | null | undefined) => (value === true ? 'yes' : value === false ? 'no' : null);
    const yesNoDisplay = (value: boolean | null | undefined) => (value === true
        ? <Tag variant="status" tone="success">是</Tag>
        : <Tag variant="status" tone="warning">否</Tag>);

    return (
        <section className="requirement-collapsible-section flex min-w-0 flex-col" data-testid="bug-retrospective-section">
            <div className="requirement-section-header flex h-8 items-center justify-between gap-4">
                <SectionHeaderTitle
                    title="复盘"
                    label="复盘"
                    collapsed={collapsed}
                    onToggleCollapse={() => void toggleCollapse()}
                />
                {!collapsed ? (
                    <div className="flex items-center gap-3">
                        {dirty ? <span className="text-[12px] text-[var(--app-text-muted)]">未提交</span> : null}
                        <Button type="primary" size="sm" loading={submitting} disabled={disabled} onClick={() => void submit()}>
                            提交复盘
                        </Button>
                    </div>
                ) : null}
            </div>
            <CollapsibleSectionBody collapsed={collapsed}>
                {submitError ? <div role="alert" className="pl-4 text-[13px] text-[var(--app-danger)]">{submitError}</div> : null}
                <fieldset disabled={disabled} aria-busy={submitting} className="m-0 flex min-w-0 flex-col gap-2 border-0 p-0 pl-4"
                    ref={(element) => element?.toggleAttribute('inert', disabled)}>
                    {fields.map((field) => {
                        switch (field.kind) {
                            case 'yesno': {
                                const key = field.key as 'missedReport' | 'missedTest';
                                const current = retrospective[key] ?? null;
                                return (
                                    <RetrospectiveSelectRow
                                        key={field.key}
                                        field={field}
                                        value={yesNoValue(current)}
                                        options={YES_NO_OPTIONS}
                                        display={yesNoDisplay(current)}
                                        disabled={disabled}
                                        zIndex={zIndex}
                                        requiredHint={requiredHintFor(field.key)}
                                        onSave={async (next) => {
                                            const value = next === 'yes' ? true : next === 'no' ? false : null;
                                            await patchRetrospective(key === 'missedTest'
                                                ? buildMissedTestPatch(value)
                                                : { missedReport: value });
                                        }}
                                    />
                                );
                            }
                            case 'enum': {
                                const current = retrospective.notMissedTestReason || null;
                                return (
                                    <RetrospectiveSelectRow
                                        key={field.key}
                                        field={field}
                                        value={current}
                                        options={toEnumOptions(enums?.notMissedTestReason)}
                                        display={<Tag variant="mono" tone="brand">{lookupEnumLabel(enums?.notMissedTestReason, current ?? '')}</Tag>}
                                        disabled={disabled}
                                        zIndex={zIndex}
                                        requiredHint={requiredHintFor(field.key)}
                                        onSave={(next) => patchRetrospective({ notMissedTestReason: next })}
                                    />
                                );
                            }
                            case 'resolution': {
                                const current = (draft.resolutionReason ?? bug.resolution?.reason) || null;
                                return (
                                    <RetrospectiveSelectRow
                                        key={field.key}
                                        field={field}
                                        value={current}
                                        options={toEnumOptions(enums?.resolveResult)}
                                        display={<Tag variant="status" tone="muted">{lookupEnumLabel(enums?.resolveResult, current ?? '')}</Tag>}
                                        disabled={disabled}
                                        zIndex={zIndex}
                                        onSave={async (next) => { await stage({ resolutionReason: next ?? '' }); }}
                                    />
                                );
                            }
                            case 'note':
                                return (
                                    <RetrospectiveNoteRow
                                        key={field.key}
                                        field={field}
                                        value={draft.note ?? bug.note ?? ''}
                                        disabled={disabled}
                                        onSave={(next) => stage({ note: next })}
                                    />
                                );
                            case 'users':
                                return (
                                    <RetrospectiveReviewersRow
                                        key={field.key}
                                        field={field}
                                        bug={bug}
                                        value={retrospective.codeReviewerIds ?? []}
                                        disabled={disabled}
                                        onSave={async (next) => { await patchRetrospective({ codeReviewerIds: next }); }}
                                    />
                                );
                            case 'richtext': {
                                const key = field.key as 'impactScope' | 'codeImages' | 'occurrence' | 'solution' | 'improvement';
                                return (
                                    <RetrospectiveRichTextRow
                                        key={field.key}
                                        field={field}
                                        bugId={bug.id}
                                        html={retrospective[key] ?? ''}
                                        editorRef={(editor) => {
                                            if (editor) editorsRef.current.set(key, editor);
                                            else editorsRef.current.delete(key);
                                        }}
                                        onDraftChange={(next) => { void patchRetrospective({ [key]: next }); }}
                                        requiredHint={requiredHintFor(field.key)}
                                        onSave={async (next) => { await patchRetrospective({ [key]: next }); }}
                                    />
                                );
                            }
                            default:
                                return null;
                        }
                    })}
                </fieldset>
            </CollapsibleSectionBody>
            <DangerConfirmDialog compact zIndex={zIndex + 10} open={leaveGuard.open}
                onOpenChange={(open) => { if (!open) leaveGuard.cancel(); }}
                title="放弃未提交的复盘？" description="复盘内容尚未提交，离开后不会保留。"
                confirmText="放弃修改并离开" cancelText="继续编辑" onConfirm={leaveGuard.discard} />
        </section>
    );
}
