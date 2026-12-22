// shadcn/ui Radix button pattern (MIT): https://ui.shadcn.com/docs/components/radix/button
import * as React from 'react';
import { Slot } from '@radix-ui/react-slot';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '@/lib/utils';
const variants = cva(
    'control-button inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border-0 font-medium transition-colors disabled:pointer-events-none',
    {
        variants: {
            variant: {
                default: 'control-primary',
                secondary: 'control-secondary',
                subtle: 'control-subtle',
                destructive: 'control-destructive',
                dangerSubtle: 'control-danger-subtle',
            },
            size: { default: 'button-default', sm: 'button-compact', form: 'button-form', icon: 'button-icon' },
        },
        defaultVariants: { variant: 'default', size: 'default' },
    },
);
export interface ButtonProps
    extends React.ButtonHTMLAttributes<HTMLButtonElement>,
        VariantProps<typeof variants> {
    asChild?: boolean;
}
export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
    ({ className, variant, size, asChild, ...props }, ref) => {
        const Component = asChild ? Slot : 'button';
        return (
            <Component
                {...(!asChild ? { type: 'button' as const } : {})}
                ref={ref}
                className={cn(variants({ variant, size }), className)}
                {...props}
            />
        );
    },
);
Button.displayName = 'Button';
