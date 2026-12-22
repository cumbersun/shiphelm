/**
 * Abee 交互卡（澄清 / 写前确认）底部的操作按钮。
 *
 * 动态区（moments）走 gate-ui Button，hover / active / focus 态由设计系统提供；
 * 浮层（overlay）保持原来的原生 button + agentCardStyles 里的 class，外观不变。
 */
import { Button } from '@gate/gate-ui';
import type { ReactNode } from 'react';
import type { AgentCardClassNames, AgentCardVariant } from './agentCardStyles';

/** 稿子里的尺寸：28px 高的胶囊、12px/500 文字。底色交给 gate-ui，避免覆盖掉交互态 */
const MOMENTS_GATE_BUTTON = '!h-[28px] !min-h-[28px] !rounded-[99px] !px-3 !text-[12px] !font-medium';

export function AgentCardButton({
    children,
    disabled,
    style,
    tone,
    variant,
    onClick,
}: {
    children: ReactNode;
    disabled?: boolean;
    style: AgentCardClassNames;
    tone: 'primary' | 'secondary';
    variant: AgentCardVariant;
    onClick: () => void;
}) {
    if (variant !== 'moments') {
        return (
            <button
                type="button"
                disabled={disabled}
                onClick={onClick}
                className={tone === 'primary' ? style.primaryButton : style.secondaryButton}
            >
                {children}
            </button>
        );
    }

    return (
        <Button
            className={MOMENTS_GATE_BUTTON}
            disabled={disabled}
            size="xs"
            type={tone}
            onClick={onClick}
        >
            {children}
        </Button>
    );
}
