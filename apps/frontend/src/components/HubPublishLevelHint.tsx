import { IconInfoCircleFilled } from '@/ui/icons';
import { Tooltip } from '@gate/gate-ui';

interface HubPublishLevelHintProps {
    label?: string;
}

export function HubPublishLevelHint({ label = '升级组织级联系管理员' }: HubPublishLevelHintProps) {
    return (
        <Tooltip label={label} position="top" withArrow events={{ hover: true, focus: true }}>
            <span tabIndex={0} aria-label={label} className="ml-[4px] inline-flex size-[14px] items-center justify-center align-middle text-[var(--color-text-text-tertiary,#A0A3A7)]">
                <IconInfoCircleFilled size={14} aria-hidden />
            </span>
        </Tooltip>
    );
}
