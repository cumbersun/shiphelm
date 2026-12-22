import * as Primitive from '@radix-ui/react-tooltip';
import { useEffect, useRef, useState, type ReactElement } from 'react';

/** Supplementary text only. Accessible names remain on the trigger itself. */
export function Tooltip({ label, children, disabled = false, tapToToggle = false }: {
    label: string;
    children: ReactElement;
    disabled?: boolean;
    tapToToggle?: boolean;
}) {
    const [open, setOpen] = useState(false);
    const touchOpen = useRef<boolean | null>(null);
    useEffect(() => { if (disabled) setOpen(false); }, [disabled]);
    return <Primitive.Provider delayDuration={400}>
        <Primitive.Root open={open && !disabled} onOpenChange={setOpen}>
            <Primitive.Trigger asChild onPointerDown={event => {
                touchOpen.current = tapToToggle && event.pointerType === 'touch' ? !open : null;
            }} onClick={event => {
                if (touchOpen.current !== null) {
                    event.preventDefault();
                    setOpen(touchOpen.current);
                    touchOpen.current = null;
                }
            }}>{children}</Primitive.Trigger>
            <Primitive.Portal>
                <Primitive.Content sideOffset={6} collisionPadding={8}
                    className="tooltip-content rounded-md surface-overlay px-2 py-1.5 text-caption shadow-md">
                    {label}
                </Primitive.Content>
            </Primitive.Portal>
        </Primitive.Root>
    </Primitive.Provider>;
}
