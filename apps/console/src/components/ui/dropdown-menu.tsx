import * as Primitive from '@radix-ui/react-dropdown-menu';
import {
    forwardRef,
    type ComponentPropsWithoutRef,
    type ElementRef,
} from 'react';
import { cn } from '@/lib/utils';
export const DropdownMenu = Primitive.Root;
export const DropdownMenuTrigger = Primitive.Trigger;
export const DropdownMenuLabel = Primitive.Label;
export const DropdownMenuContent = forwardRef<
    ElementRef<typeof Primitive.Content>,
    ComponentPropsWithoutRef<typeof Primitive.Content>
>(({ className, ...props }, ref) => (
    <Primitive.Portal>
        <Primitive.Content
            ref={ref}
            sideOffset={8}
            collisionPadding={8}
            className={cn(
                'motion-popup menu-content min-w-48 rounded-md border-0 surface-overlay p-1 shadow-md',
                className,
            )}
            {...props}
        />
    </Primitive.Portal>
));
DropdownMenuContent.displayName = 'DropdownMenuContent';
export const DropdownMenuItem = forwardRef<
    ElementRef<typeof Primitive.Item>,
    ComponentPropsWithoutRef<typeof Primitive.Item>
>(({ className, ...props }, ref) => (
    <Primitive.Item
        ref={ref}
        className={cn('menu-item', className)}
        {...props}
    />
));
DropdownMenuItem.displayName = 'DropdownMenuItem';
