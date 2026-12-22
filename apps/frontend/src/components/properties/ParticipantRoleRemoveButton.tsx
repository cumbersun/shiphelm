import { Tooltip } from '@gate/gate-ui';
import { IconTrash } from '@/ui/icons';

/** Shared presentation only; each form retains its own role-removal rules. */
export function ParticipantRoleRemoveButton({ roleLabel, tooltip = '删除角色', onRemove }: {
    roleLabel: string;
    tooltip?: string;
    onRemove?: () => void;
}) {
    return (
        <Tooltip label={tooltip}>
            <button
                type="button"
                aria-label={`删除 ${roleLabel} 角色`}
                className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary)] transition-colors duration-150 hover:bg-[var(--color-cmpt-button-soft)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-secondary)] motion-reduce:transition-none"
                onClick={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                    onRemove?.();
                }}
            >
                <IconTrash size={14} stroke={1.5} aria-hidden />
            </button>
        </Tooltip>
    );
}
