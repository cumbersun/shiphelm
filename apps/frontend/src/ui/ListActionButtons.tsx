import { Button, Tooltip } from '@gate/gate-ui';
import type { ButtonProps, TooltipProps } from '@gate/gate-ui';
import type { ReactNode } from 'react';
import { IconTrash } from '@/ui/icons';

type GateButtonProps = Omit<ButtonProps, 'children' | 'type'>;
type GateTooltipProps = Omit<TooltipProps, 'children' | 'label'> & { label?: ReactNode };

interface ListActionButtonBaseProps extends GateButtonProps {
    tooltip?: ReactNode;
    tooltipProps?: GateTooltipProps;
}

export interface EditButtonProps extends ListActionButtonBaseProps {}

export interface DeleteButtonProps extends ListActionButtonBaseProps {
    /** 图标形态：与 EditButton 同为 28px 次级圆形按钮，不使用红色；默认仍为红色「删除」文字按钮。 */
    iconOnly?: boolean;
}

/** 列表行内文字操作按钮（如「进入空间」「添加模块」），与 EditButton / DeleteButton 同高同形。 */
export const ROW_TEXT_ACTION_BUTTON_PROPS = {
    type: 'secondary',
    size: 'xs',
    h: 28,
    px: 8,
    fz: 12,
    radius: 99,
    // 窄屏下操作列被压缩时按钮不换行、不收缩，避免文字折成两行
    className: 'shrink-0 whitespace-nowrap',
} as const;

function PencilIcon() {
    return (
        <svg viewBox="0 0 11.9538 11.7106" fill="none" className="h-[11.711px] w-[11.954px]" aria-hidden>
            <path d="M11.9538 11.71L6.62044 11.7106V10.5108L11.9538 10.5095V11.71ZM7.32292 0.175632C7.55721 -0.0585439 7.93628 -0.0585439 8.17057 0.175632L11.5052 3.50958C11.7395 3.74385 11.7401 4.1242 11.5059 4.35852L4.35872 11.5049C4.24623 11.6173 4.09326 11.6807 3.93424 11.6807H0.599609C0.440712 11.6806 0.288172 11.6173 0.175781 11.5049C0.0633497 11.3924 3.86989e-05 11.2395 0 11.0804L0.000651042 7.7465C0.000651295 7.58738 0.0639103 7.43455 0.176432 7.32203L7.32292 0.175632ZM1.19987 7.9952V10.4802H3.6862L10.2324 3.93405L7.74675 1.4484L1.19987 7.9952Z" fill="currentColor" />
        </svg>
    );
}
function withOptionalTooltip(button: ReactNode, tooltip: ReactNode | undefined, tooltipProps: GateTooltipProps | undefined) {
    if (tooltip === undefined && tooltipProps === undefined) return button;

    const { label: tooltipLabel, ...tooltipOptions } = tooltipProps ?? {};
    return (
        <Tooltip {...tooltipOptions} label={tooltipLabel ?? tooltip ?? ''}>
            <span className="inline-flex">{button}</span>
        </Tooltip>
    );
}

export function EditButton(props: EditButtonProps) {
    const { tooltip, tooltipProps, ...buttonProps } = props;
    const ariaLabel = buttonProps['aria-label'] ?? '编辑';

    return withOptionalTooltip(
        <Button
            type="secondary"
            size="xs"
            h={28}
            w={28}
            p={0}
            radius={99}
            {...buttonProps}
            aria-label={ariaLabel}
        >
            <PencilIcon />
        </Button>,
        tooltip,
        tooltipProps,
    );
}

export function DeleteButton(props: DeleteButtonProps) {
    const { tooltip, tooltipProps, iconOnly, ...buttonProps } = props;
    const ariaLabel = buttonProps['aria-label'] ?? '删除';

    if (iconOnly) {
        return withOptionalTooltip(
            <Button
                type="secondary"
                size="xs"
                h={28}
                w={28}
                p={0}
                radius={99}
                {...buttonProps}
                aria-label={ariaLabel}
            >
                <IconTrash size={14} stroke={1.5} aria-hidden="true" />
            </Button>,
            tooltip,
            tooltipProps,
        );
    }

    return withOptionalTooltip(
        <Button
            type="red"
            size="xs"
            h={28}
            w={48}
            p={0}
            radius={99}
            {...buttonProps}
            aria-label={ariaLabel}
        >
            删除
        </Button>,
        tooltip,
        tooltipProps,
    );
}
