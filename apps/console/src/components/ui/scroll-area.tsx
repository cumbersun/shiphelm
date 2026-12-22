import * as ScrollPrimitive from '@radix-ui/react-scroll-area';
import type { ReactNode } from 'react';
import { cn } from '@/lib/utils';

/** Overlay scrollbars retain the same content width in every scroll state. */
export function ScrollArea({ children, className, viewportClassName, label, horizontal = false }: {
    children: ReactNode;
    className?: string;
    viewportClassName?: string;
    label: string;
    horizontal?: boolean;
}) {
    return (
        <ScrollPrimitive.Root type="scroll" scrollHideDelay={700} className={cn('scroll-area', className)}>
            <ScrollPrimitive.Viewport tabIndex={0} role="region" aria-label={label} className={cn('scroll-viewport', viewportClassName)}>
                {children}
            </ScrollPrimitive.Viewport>
            <ScrollPrimitive.Scrollbar orientation="vertical" className="scrollbar">
                <ScrollPrimitive.Thumb className="scrollbar-thumb" />
            </ScrollPrimitive.Scrollbar>
            {horizontal && (
                <ScrollPrimitive.Scrollbar orientation="horizontal" className="scrollbar">
                    <ScrollPrimitive.Thumb className="scrollbar-thumb" />
                </ScrollPrimitive.Scrollbar>
            )}
            <ScrollPrimitive.Corner />
        </ScrollPrimitive.Root>
    );
}
