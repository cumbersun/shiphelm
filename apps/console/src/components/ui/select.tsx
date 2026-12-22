// Console-owned shadcn/Radix Select; empty values are mapped at this boundary.
import * as Primitive from '@radix-ui/react-select';
import { forwardRef } from 'react';
import { IconCheck, IconChevronDown, IconChevronUp } from './icons';
import { OptionIcon, type Option } from './option-label';
import { cn } from '@/lib/utils';

const ALL = '__console_all__';
export const Select = forwardRef<
    HTMLButtonElement,
    {
        value: string;
        onValueChange: (value: string) => void;
        options: Option[];
        id?: string;
        name?: string;
        disabled?: boolean;
        className?: string;
        'aria-label'?: string;
        'aria-required'?: boolean | 'true' | 'false';
        'aria-invalid'?: boolean;
        'aria-describedby'?: string;
    }
>(
    (
        {
            value,
            onValueChange,
            options,
            id,
            name,
            disabled,
            className,
            'aria-label': label,
            'aria-required': required,
            'aria-invalid': invalid,
            'aria-describedby': describedBy,
        },
        ref,
    ) => (
        <Primitive.Root
            value={value || ALL}
            onValueChange={(next) => onValueChange(next === ALL ? '' : next)}
            disabled={disabled}
        >
            {name && (
                <input
                    type="hidden"
                    name={name}
                    value={value}
                    disabled={disabled}
                />
            )}
            <Primitive.Trigger
                ref={ref}
                id={id}
                aria-label={label}
                aria-required={required}
                aria-invalid={invalid}
                aria-describedby={describedBy}
                className={cn(
                    'field items-center justify-between gap-2 ',
                    className,
                )}
            >
                <Primitive.Value />
                <Primitive.Icon asChild>
                    <IconChevronDown aria-hidden="true" className="muted-text" />
                </Primitive.Icon>
            </Primitive.Trigger>
            <Primitive.Portal>
                <Primitive.Content
                    position="popper"
                    sideOffset={4}
                    collisionPadding={8}
                    className="motion-popup select-content rounded-md border-0 surface-overlay p-1 shadow-md"
                >
                    <Primitive.ScrollUpButton className="flex justify-center py-1">
                        <IconChevronUp aria-hidden="true" />
                    </Primitive.ScrollUpButton>
                    <Primitive.Viewport>
                        {options.map((option) => (
                            <Primitive.Item
                                key={option.value}
                                value={option.value || ALL}
                                className="menu-item relative pr-8"
                            >
                                <Primitive.ItemText>
                                    <span className="inline-flex items-center gap-2">{option.icon && <OptionIcon option={option} />}{option.label}</span>
                                </Primitive.ItemText>
                                <Primitive.ItemIndicator className="absolute right-2">
                                    <IconCheck aria-hidden="true" />
                                </Primitive.ItemIndicator>
                            </Primitive.Item>
                        ))}
                    </Primitive.Viewport>
                    <Primitive.ScrollDownButton className="flex justify-center py-1">
                        <IconChevronDown aria-hidden="true" />
                    </Primitive.ScrollDownButton>
                </Primitive.Content>
            </Primitive.Portal>
        </Primitive.Root>
    ),
);
Select.displayName = 'Select';
