import { forwardRef, type ComponentProps } from 'react';
import { Button as ConsoleButton } from '@/components/ui/button';
type Props = Omit<ComponentProps<typeof ConsoleButton>, 'variant' | 'size'> & {
 variant?: 'default'|'destructive'|'outline'|'secondary'|'ghost'|'link';
 size?: 'default'|'xs'|'sm'|'lg'|'icon'|'icon-xs'|'icon-sm'|'icon-lg';
};
/** Preserve source component props using the Console control variants. */
export const Button = forwardRef<HTMLButtonElement, Props>(({variant, size, ...props}, ref) =>
 <ConsoleButton ref={ref} variant={variant === 'outline' ? 'secondary' : variant === 'ghost' || variant === 'link' ? 'subtle' : variant}
 size={size?.startsWith('icon') ? 'icon' : size === 'xs' || size === 'sm' ? 'sm' : size === 'lg' ? 'form' : 'default'} {...props}/>);
Button.displayName = 'HarnessButton';
