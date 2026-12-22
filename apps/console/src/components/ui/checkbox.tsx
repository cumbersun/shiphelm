import { forwardRef, type InputHTMLAttributes } from 'react';
import { IconCheck } from './icons';
import { cn } from '@/lib/utils';

export const Checkbox = forwardRef<
    HTMLInputElement,
    Omit<InputHTMLAttributes<HTMLInputElement>, 'type'>
>(({ className, ...props }, ref) => (
    <span className={cn('relative inline-flex size-4 shrink-0', className)}>
        <input
            ref={ref}
            type="checkbox"
            className="checkbox-control peer"
            {...props}
        />
        <IconCheck
            aria-hidden="true"
            className="checkbox-mark icon-small pointer-events-none absolute left-px top-px opacity-0 peer-checked:opacity-100"
        />
    </span>
));
Checkbox.displayName = 'Checkbox';
