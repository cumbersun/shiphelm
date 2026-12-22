// shadcn/ui Radix dialog pattern (MIT), adapted to a shared console sheet/dialog.
import * as DialogPrimitive from '@radix-ui/react-dialog';
import { useId, useRef, type ReactNode, type RefObject } from 'react';
import { IconX } from '@/components/ui/icons';
import { cn } from '@/lib/utils';
import { ScrollArea } from './scroll-area';
import { IconButton } from './icon-button';
import { useSheetResize } from './useSheetResize';
export function Dialog({
    open,
    onOpenChange,
    title,
    description,
    children,
    sheet = false,
    dismissOnOutside = true,
    busy = false,
    nested = false,
    initialFocusRef,
    navigation = false,
    size = 'default',
    returnFocusRef,
    onAfterClose,
    resizable = false,
    widthStorageKey,
}: {
    onAfterClose?: () => void;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    title: string;
    description?: string;
    children: ReactNode;
    sheet?: boolean;
    resizable?: boolean;
    widthStorageKey?: string;
    dismissOnOutside?: boolean;
    busy?: boolean;
    nested?: boolean;
    initialFocusRef?: RefObject<HTMLElement>;
    navigation?: boolean;
    size?: 'default' | 'wide';
    returnFocusRef?: RefObject<HTMLElement>;
}) {
    const descriptionId = useId();
    const contentId = useId();
    const resize = useSheetResize(widthStorageKey, sheet && resizable && !navigation, open, contentId);
    const previousFocus = useRef<HTMLElement | null>(null);
    const contentRef = useRef<HTMLDivElement>(null);
    return (
        <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
            <DialogPrimitive.Portal>
                <DialogPrimitive.Overlay
                    className={cn(
                        'motion-overlay fixed inset-0 bg-[hsl(var(--overlay)/0.45)]',
                        nested ? 'z-[60]' : 'z-40',
                    )}
                />
                <DialogPrimitive.Content
                    ref={contentRef}
                    id={contentId}
                    style={resize.style}
                    aria-describedby={description ? descriptionId : undefined}
                    onInteractOutside={(event) => {
                        if (!dismissOnOutside || busy) event.preventDefault();
                    }}
                    onEscapeKeyDown={(event) => {
                        if (busy) event.preventDefault();
                    }}
                    onCloseAutoFocus={(event) => {
                        const target =
                            returnFocusRef?.current ?? previousFocus.current;
                        if (target?.isConnected) {
                            event.preventDefault();
                            target.focus();
                        }
                        if (!open) onAfterClose?.();
                    }}
                    onOpenAutoFocus={(event) => {
                        previousFocus.current =
                            document.activeElement as HTMLElement;
                        event.preventDefault();
                        const firstField = initialFocusRef?.current ?? contentRef.current?.querySelector<HTMLElement>(
                            'input:not(:disabled):not([type="hidden"]), textarea:not(:disabled), [data-autofocus]',
                        );
                        (firstField ?? contentRef.current)?.focus();
                    }}
                    className={cn(
                        'fixed flex min-h-0 flex-col border-0 surface-overlay shadow-xl',
                        navigation ? 'motion-navigation' : sheet ? 'motion-sheet' : 'motion-dialog',
                        nested ? 'z-[70]' : 'z-50',
                        navigation
                            ? 'inset-y-0 left-0 w-[min(288px,100vw)]'
                            : sheet
                              ? resizable ? 'inset-y-0 right-0 resizable-sheet' : 'inset-y-0 right-0 w-full max-w-lg'
                              : 'left-1/2 top-1/2 max-h-[90dvh] w-[calc(100%-2rem)] -translate-x-1/2 -translate-y-1/2 rounded-xl',
                        !sheet && !navigation && (size === 'wide' ? 'max-w-3xl' : 'max-w-lg'),
                    )}
                >
                    {resize.handle}
                    <DialogPrimitive.Title
                        className={
                            navigation
                                ? 'sr-only'
                                : 'px-5 pt-5 pr-14 text-dialog font-semibold'
                        }
                    >
                        {title}
                    </DialogPrimitive.Title>
                    {description && <DialogPrimitive.Description id={descriptionId}
                        className={
                            navigation
                                ? 'sr-only'
                                : 'muted-text mt-1.5 px-5 text-ui'
                        }
                    >
                        {description}
                    </DialogPrimitive.Description>}
                    <DialogPrimitive.Close asChild>
                        <IconButton
                            label="关闭"
                            variant="subtle"
                            className="absolute right-4 top-4"
                            disabled={busy}
                        >
                            <IconX aria-hidden="true" />
                        </IconButton>
                    </DialogPrimitive.Close>
                    {navigation ? (
                        <div className="min-h-0 flex-1">{children}</div>
                    ) : (
                        <ScrollArea
                            label={title}
                            className="mt-5 flex min-h-0 flex-col"
                            viewportClassName="h-auto min-h-0 flex-auto px-5 pb-5 [overflow-wrap:anywhere]"
                        >
                            {children}
                        </ScrollArea>
                    )}
                </DialogPrimitive.Content>
            </DialogPrimitive.Portal>
        </DialogPrimitive.Root>
    );
}
