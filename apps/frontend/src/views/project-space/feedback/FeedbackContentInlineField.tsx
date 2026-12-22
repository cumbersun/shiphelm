import { useState, type ReactNode } from 'react';
import { DetailDescriptionSection } from '@/views/requirement-lifecycle/DetailDescriptionSection';
import { DetailHeaderTitle } from '@/ui/DetailHeaderTitle';
import styles from './FeedbackDetail.module.css';

type FieldProps = { value: string; disabled: boolean; onSave: (value: string) => Promise<boolean> };

export function FeedbackContentInlineField({ kind, ownerId = 'feedback', children, ...props }: FieldProps & { kind: 'title' | 'description'; children?: ReactNode; ownerId?: string }) {
    if (kind === 'title') return <FeedbackTitleInlineField {...props} />;
    // 描述与需求、任务、BUG 描述同一编辑器与保存交互；保存失败由 run 提示原因，这里保留草稿并可重试。
    return <DetailDescriptionSection ownerId={ownerId} value={props.value} readOnly={props.disabled} placeholder="请输入反馈描述" ariaLabel="编辑反馈描述"
        persist={async (description) => { if (!await props.onSave(description)) throw new Error('保存失败，请重试'); }}>{children}</DetailDescriptionSection>;
}

function FeedbackTitleInlineField(props: FieldProps) {
    const [editing, setEditing] = useState(false);
    return <h2 className={styles.title} aria-label={editing ? undefined : props.value}><DetailHeaderTitle
        title={props.value} label="反馈标题" maxLength={300} readOnly={props.disabled} editing={editing} onEditingChange={setEditing}
        onSave={async next => { if (!await props.onSave(next)) throw new Error('保存失败'); }} /></h2>;
}
