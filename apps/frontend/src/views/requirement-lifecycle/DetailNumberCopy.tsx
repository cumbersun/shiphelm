import { useDetailCopyFeedback } from './useDetailCopyFeedback';
import { showNotification, Tooltip } from '@gate/gate-ui';
import { Tag } from '@/ui/Tag';
import { copyText } from '@/utils/clipboard';
import { LocalToolsCopyIcon } from './work-item-execution-v5/LocalToolsMenuIcons';
import { QualityReviewSuccessIcon } from './work-item-execution-v5/QualityReviewFindingIcons';

/** 详情顶部编号：在原位置反馈复制结果，保留两种文案的宽度以避免标题跳动。 */
export function DetailNumberCopy({ value, label, className = '' }: {
    value: string;
    label: string;
    className?: string;
}) {
    const { copied, copyWithFeedback } = useDetailCopyFeedback(value);

    return (
        <Tooltip label={`点击复制${label}`} position="bottom">
            <button
                type="button"
                className={`detail-header-number-copy group inline-flex shrink-0 cursor-pointer border-0 bg-transparent p-0 ${className}`}
                aria-label={`复制${label}：${value}`}
                onClick={() => void copyWithFeedback(() => copyText(value))}
            >
                <Tag
                    variant="status"
                    tone={copied ? 'success' : 'muted'}
                    leadingIcon={copied ? <QualityReviewSuccessIcon /> : <LocalToolsCopyIcon />}
                    className={copied ? 'transition-colors' : 'transition-colors group-hover:text-[var(--color-text-text-primary,var(--app-text))]'}
                >
                    <span className="inline-grid" aria-live="polite" aria-atomic="true">
                        <span className={`col-start-1 row-start-1 ${copied ? 'invisible' : ''}`} aria-hidden={copied}>{value}</span>
                        <span className={`col-start-1 row-start-1 ${copied ? '' : 'invisible'}`} aria-hidden={!copied}>复制成功</span>
                    </span>
                </Tag>
            </button>
        </Tooltip>
    );
}

/** Menu alternative when the header number is hidden on narrow screens. */
export function copyDetailNumber(value: string) {
    void copyText(value).then(ok => showNotification({ type: ok ? 'success' : 'error', message: ok ? '编号已复制' : '复制失败' }));
}
