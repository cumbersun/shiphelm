import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form } from 'antd';
import { Button, Input, Textarea } from '@gate/gate-ui';
import { EmptyState } from '@/ui/EmptyState';
import { FeedbackFormItem } from '@/ui/FormFieldFeedback';
import { findMdBodyHeadingLine } from './markdownEdit';

/** md 集合编辑抽屉的当前选中用例：标题 + 正文原文（标题行之下、不含收尾 ---）。 */
export interface MdEditSelection {
    key: string;
    isTemp: boolean;
    externalId?: string;
    title: string;
    raw: string;
}

interface CaseMarkdownEditPanelProps {
    selection: MdEditSelection | null;
    onApply: (selection: MdEditSelection, title: string, raw: string) => void;
}

/**
 * md 集合的用例编辑面板（§21.5）：原文逐字往返、不做字段翻译（aacw 的机器标记与自定义字段零漂移）。
 * 「应用」只记入本地待保存队列，脑图工具栏「保存」才落版本。
 */
export function CaseMarkdownEditPanel({ selection, onApply }: CaseMarkdownEditPanelProps) {
    const { t } = useTranslation();
    const [title, setTitle] = useState('');
    const [raw, setRaw] = useState('');
    // 正文校验错误显示在文本框下方并标红（与需求新建同口径），改正文或换用例即清掉
    const [rawError, setRawError] = useState('');

    useEffect(() => {
        setTitle(selection?.title ?? '');
        setRaw(selection?.raw ?? '');
        setRawError('');
    }, [selection?.key, selection?.title, selection?.raw]);

    if (!selection) {
        return (
            <div className="flex h-full items-center justify-center">
                <EmptyState label={t('caseManagement.editPanel.noSelection')} />
            </div>
        );
    }
    const dirty = title !== selection.title || raw !== selection.raw;
    const handleApply = () => {
        const headingLine = findMdBodyHeadingLine(raw);
        if (headingLine !== undefined) {
            // 解析器会把它当成新的分组 / 用例标题，整篇结构被打乱（服务端同样拒绝）
            setRawError(t('caseManagement.markdown.bodyHeadingBlocked', { line: headingLine }));
            return;
        }
        onApply(selection, title, raw);
    };

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-5 py-4">
            <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                {selection.isTemp ? t('caseManagement.markdown.tempCaseHint') : selection.externalId}
            </div>
            <div className="flex flex-col gap-1">
                <span className="text-[12px] font-medium text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {t('caseManagement.markdown.editTitle')}
                </span>
                <Input size="xs" value={title} maxLength={256} onChange={(event) => setTitle(event.currentTarget.value)} className="w-full" />
            </div>
            <div className="flex min-h-0 flex-1 flex-col gap-1">
                <span className="text-[12px] font-medium text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {t('caseManagement.markdown.editRaw')}
                </span>
                <Form component={false} layout="vertical">
                    <FeedbackFormItem validateStatus={rawError ? 'error' : undefined} help={rawError || undefined} className="!mb-0">
                        <Textarea
                            value={raw}
                            onChange={(event) => {
                                setRaw(event.currentTarget.value);
                                setRawError('');
                            }}
                            placeholder={t('caseManagement.markdown.editRawPlaceholder')}
                            rows={18}
                            className="w-full font-mono text-[12px]"
                        />
                    </FeedbackFormItem>
                </Form>
            </div>
            <div className="flex items-center justify-between gap-2">
                <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {t('caseManagement.markdown.applyHint')}
                </span>
                <Button type="primary" size="xs" h={28} px={12} radius={99} disabled={!dirty} onClick={handleApply}>
                    {t('caseManagement.markdown.apply')}
                </Button>
            </div>
        </div>
    );
}
