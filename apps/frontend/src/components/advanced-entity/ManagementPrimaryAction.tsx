import { createContext, useContext, type ReactNode } from 'react';
import { createPortal } from 'react-dom';

/** Layout slot only: the source panel retains its form state and permission checks. */
export const ManagementPrimaryActionContext = createContext<{ target: HTMLElement | null; active: boolean } | undefined>(undefined);

export function ManagementPrimaryAction({ children }: { children: ReactNode }) {
    const slot = useContext(ManagementPrimaryActionContext);
    if (!slot) return <>{children}</>;
    return slot.active && slot.target ? createPortal(children, slot.target) : null;
}
