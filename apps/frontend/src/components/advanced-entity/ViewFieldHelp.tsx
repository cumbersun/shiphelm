import { Tooltip } from '@gate/gate-ui';
import { IconInfoCircle } from '@/ui/icons';

/** 字段说明支持鼠标悬停和键盘聚焦。 */
export function ViewFieldHelp({ label, children }: { label: string; children: string }) {
    return <Tooltip label={children} withinPortal zIndex={1600} multiline w="min(320px, calc(100vw - 32px))" withArrow events={{ hover: true, focus: true, touch: true }}>
        <button type="button" aria-label={`${label}说明`} className="inline-flex size-5 shrink-0 cursor-help items-center justify-center self-center rounded-full border-0 bg-transparent p-0 leading-none text-[var(--color-text-text-secondary)] transition-colors duration-150 hover:bg-[var(--color-bg-secondary)] hover:text-[var(--color-text-text-primary)] focus-visible:bg-[var(--color-bg-secondary)] focus-visible:text-[var(--color-text-text-primary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-current motion-reduce:transition-none">
            <IconInfoCircle size={14} stroke={1.5} aria-hidden="true" />
        </button>
    </Tooltip>;
}
