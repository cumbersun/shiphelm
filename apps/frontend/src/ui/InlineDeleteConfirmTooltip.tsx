import { Button, Tooltip } from '@gate/gate-ui';
import type { ReactNode } from 'react';

// 附件删除确认可能位于抽屉、弹窗等浮层内部，必须始终位于所有业务浮层之上。
const INLINE_DELETE_CONFIRM_Z_INDEX = 10000;

export interface InlineDeleteConfirmTooltipProps {
    opened: boolean;
    onOpenChange: (opened: boolean) => void;
    onConfirm: () => void;
    loading?: boolean;
    children: ReactNode;
}

/** 贴近删除入口的轻量确认，适用于抽屉内附件等不需要模态遮罩的删除操作。 */
export function InlineDeleteConfirmTooltip({
    opened,
    onOpenChange,
    onConfirm,
    loading = false,
    children,
}: InlineDeleteConfirmTooltipProps) {
    return (
        <Tooltip
            opened={opened}
            label={(
                <div className="flex min-w-[148px] flex-col gap-1.5" onMouseDown={(event) => event.stopPropagation()} onClick={(event) => event.stopPropagation()}>
                    <span className="whitespace-nowrap text-[12px]">确认删除？</span>
                    <div className="flex justify-end gap-1">
                        <Button size="xs" type="secondary" h={20} px={7} fz={11} radius={99} disabled={loading} onClick={() => onOpenChange(false)}>取消</Button>
                        <Button size="xs" type="red" h={20} px={7} fz={11} radius={99} loading={loading} onClick={onConfirm}>删除</Button>
                    </div>
                </div>
            )}
            events={{ hover: false, focus: false }}
            position="top"
            withinPortal
            zIndex={INLINE_DELETE_CONFIRM_Z_INDEX}
            styles={{
                // 箭头默认继承 tooltip 背景；不要单独覆盖，否则半透明背景会透出箭头的另一半。
                tooltip: { padding: '8px 10px', backgroundColor: '#3e4146' },
            }}
        >
            {children}
        </Tooltip>
    );
}
