/** Console-owned keyboard-accessible segmented tabs. */
import * as Primitive from '@radix-ui/react-tabs';
import { forwardRef, type ComponentPropsWithoutRef, type ElementRef } from 'react';
import { cn } from '@/lib/utils';
export const Tabs = Primitive.Root;
export const TabsList = forwardRef<ElementRef<typeof Primitive.List>, ComponentPropsWithoutRef<typeof Primitive.List>>(({ className, ...props }, ref) => <Primitive.List ref={ref} className={cn('segmented-tabs', className)} {...props} />);
export const TabsTrigger = forwardRef<ElementRef<typeof Primitive.Trigger>, ComponentPropsWithoutRef<typeof Primitive.Trigger>>(({ className, ...props }, ref) => <Primitive.Trigger ref={ref} className={cn('segmented-tab', className)} {...props} />);
export const TabsContent = forwardRef<ElementRef<typeof Primitive.Content>, ComponentPropsWithoutRef<typeof Primitive.Content>>(({ className, ...props }, ref) => <Primitive.Content ref={ref} className={cn('min-w-0 focus-visible:outline-none', className)} {...props} />);
TabsList.displayName = 'TabsList'; TabsTrigger.displayName = 'TabsTrigger'; TabsContent.displayName = 'TabsContent';
