import { Tooltip } from '@gate/gate-ui';
import { Tag } from '@/ui/Tag';

export function QueryViewTypeTag({ type }: { type: string }) {
    const fixed = type === 'fixed';
    const label = fixed ? '固定视图' : '条件视图';
    const description = fixed
        ? '手动添加指定工作项，成员范围固定；工作项内容仍会更新。'
        : '按数据范围条件自动汇集工作项，结果随数据变化而更新。';
    return <Tooltip label={description} events={{ hover: true, focus: true, touch: true }}>
        <span tabIndex={0} aria-label={`${label}说明`} className="inline-flex shrink-0 cursor-help rounded focus-visible:outline focus-visible:outline-1">
            <Tag variant="status" tone="muted">{label}</Tag>
        </span>
    </Tooltip>;
}
