/** Console-owned switch; Radix handles pointer, keyboard and form semantics. */
import * as Primitive from '@radix-ui/react-switch';
import { forwardRef, type ComponentPropsWithoutRef, type ElementRef } from 'react';
import { cn } from '@/lib/utils';
export const Switch = forwardRef<ElementRef<typeof Primitive.Root>, ComponentPropsWithoutRef<typeof Primitive.Root>>(({ className, ...props }, ref) => <Primitive.Root ref={ref} className={cn('console-switch', className)} {...props}><Primitive.Thumb className="console-switch-thumb" /></Primitive.Root>);
Switch.displayName = 'Switch';
