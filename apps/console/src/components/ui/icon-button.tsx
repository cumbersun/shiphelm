import { forwardRef } from 'react';
import { Button, type ButtonProps } from './button';
import { Tooltip } from './tooltip';

// Keep visual tooltips and accessible names in sync for compact utility actions.
export const IconButton = forwardRef<
    HTMLButtonElement,
    Omit<ButtonProps, 'aria-label' | 'title' | 'asChild' | 'size'> & {
        label: string;
    }
>(({ label, variant = 'secondary', type = 'button', ...props }, ref) => (
    <Tooltip label={label} disabled={props.disabled || props['aria-expanded'] === true}>
    <Button
        ref={ref}
        type={type}
        variant={variant}
        size="icon"
        aria-label={label}
        {...props}
    />
    </Tooltip>
));
IconButton.displayName = 'IconButton';
