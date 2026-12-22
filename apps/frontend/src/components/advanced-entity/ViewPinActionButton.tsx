import { Button, Tooltip } from '@gate/gate-ui';
import queryViewPinIconUrl from '@/assets/svg/query-view-pin.svg';
import queryViewUnpinIconUrl from '@/assets/svg/query-view-unpin.svg';

type ViewPinActionButtonProps = {
    name: string;
    pinned: boolean;
    loading?: boolean;
    disabled?: boolean;
    onToggle: () => void;
};

export function ViewPinActionButton({
    name,
    pinned,
    loading = false,
    disabled = false,
    onToggle,
}: ViewPinActionButtonProps) {
    const actionLabel = pinned ? '取消置顶' : '置顶';

    return (
        <Tooltip label={actionLabel}>
            <span className="inline-flex">
                <Button
                    type="secondary"
                    size="xs"
                    h={28}
                    w={28}
                    p={0}
                    radius={99}
                    loading={loading}
                    disabled={disabled}
                    aria-label={`${actionLabel}：${name}`}
                    aria-pressed={pinned}
                    onClick={(event) => {
                        event.stopPropagation();
                        onToggle();
                    }}
                >
                    <img
                        src={pinned ? queryViewUnpinIconUrl : queryViewPinIconUrl}
                        alt=""
                        aria-hidden
                        className="h-[14px] w-[13px] shrink-0"
                    />
                </Button>
            </span>
        </Tooltip>
    );
}
