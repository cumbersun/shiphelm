import * as Primitive from '@radix-ui/react-collapsible';
import { forwardRef, type ComponentPropsWithoutRef, type ElementRef, type ReactNode } from 'react';
import { IconChevronRight } from './icons';
import { cn } from '@/lib/utils';

export const Collapsible = Primitive.Root;
export const CollapsibleTrigger = Primitive.Trigger;
export const CollapsibleContent = forwardRef<
    ElementRef<typeof Primitive.Content>, ComponentPropsWithoutRef<typeof Primitive.Content>
>(({ className, ...props }, ref) => (
    <Primitive.Content ref={ref} className={cn('disclosure-content', className)} {...props} />
));
CollapsibleContent.displayName = 'CollapsibleContent';

export function Disclosure({ title, children, className, open, onOpenChange }: {
    title: ReactNode;
    children: ReactNode;
    className?: string;
    open?: boolean;
    onOpenChange?: (open: boolean) => void;
}) {
    return <Collapsible className={className} open={open} onOpenChange={onOpenChange}>
        <CollapsibleTrigger className="disclosure-trigger">
            <IconChevronRight aria-hidden="true" className="disclosure-icon icon-small" />{title}
        </CollapsibleTrigger>
        <CollapsibleContent>{children}</CollapsibleContent>
    </Collapsible>;
}
