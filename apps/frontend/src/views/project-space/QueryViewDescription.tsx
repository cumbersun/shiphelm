import { DetailHeaderTitle } from '@/ui/DetailHeaderTitle';
import styles from './QueryViewDescription.module.css';

/** Description shares the title editor, but allows clearing and saves only this field. */
export function QueryViewDescription({ value, editable, saving, onSave, onDirtyChange }: {
    value: string;
    editable: boolean;
    saving: boolean;
    onSave: (value: string) => Promise<unknown>;
    onDirtyChange?: (editing: boolean) => void;
}) {
    return <DetailHeaderTitle title={value} label="视图描述" allowEmpty maxLength={80}
        placeholder={editable ? '添加描述' : '暂无描述'} readOnly={!editable || saving}
        className={`${styles.description} !max-w-[360px] !text-[13px] !font-normal !text-[var(--color-text-text-secondary)]`}
        onSave={onSave} onDirtyChange={onDirtyChange} />;
}
