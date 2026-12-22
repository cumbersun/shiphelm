import { useEffect, useRef, useState } from 'react';
import { IconSearch, IconX } from '@/ui/icons';
import { InlineLoading } from './InlineLoading';
import './SearchInput.css';
import { Input } from '@gate/gate-ui';
import type { InputProps } from '@gate/gate-ui';

export interface SearchInputProps extends Omit<InputProps, 'leftSection'> {
    iconClassName?: string;
    iconVariant?: 'default' | 'management-list';
}

export function SearchInput({
    className,
    styles,
    size = 'xs',
    h = 32,
    iconClassName,
    iconVariant: _iconVariant = 'default',
    onClear,
    loading = false,
    rightSection,
    value,
    defaultValue,
    onChange,
    disabled,
    readOnly,
    ...props
}: SearchInputProps) {
    const inputRef = useRef<HTMLInputElement>(null);
    const [uncontrolledValue, setUncontrolledValue] = useState(defaultValue ?? '');
    const [showLoading, setShowLoading] = useState(false);
    useEffect(() => {
        if (!loading) {
            setShowLoading(false);
            return;
        }
        const timer = window.setTimeout(() => setShowLoading(true), 150);
        return () => window.clearTimeout(timer);
    }, [loading]);
    const canClear = Boolean(onClear && String(value ?? uncontrolledValue).length && !disabled && !readOnly);
    const searchIcon = <IconSearch size={14} stroke={2} aria-hidden="true" className={`shrink-0 text-[var(--management-search-hint-color)]${iconClassName ? ` ${iconClassName}` : ''}`} />;
    const radiusClassName = 'management-search-input rounded-[99px]';

    return (
        <Input
            type="search"
            ref={inputRef}
            size={size}
            h={h}
            leftSection={loading && showLoading ? <InlineLoading size={14} label="正在搜索" aria-hidden="true" /> : searchIcon}
            rightSection={onClear ? <>
                {canClear && <button
                    type="button"
                    aria-label="清空搜索"
                    className="management-search-clear"
                    onMouseDown={(event) => event.preventDefault()}
                    onClick={() => {
                        onClear();
                        inputRef.current?.focus();
                    }}
                ><IconX size={14} stroke={1.5} aria-hidden="true" /></button>}
                {rightSection}
            </> : rightSection}
            value={value}
            defaultValue={defaultValue}
            disabled={disabled}
            readOnly={readOnly}
            onChange={(event) => {
                setUncontrolledValue(event.currentTarget.value);
                onChange?.(event);
            }}
            aria-busy={loading || undefined}
            className={`${radiusClassName} text-[14px] font-normal leading-[1.3]${className ? ` ${className}` : ''}`}
            styles={styles}
            {...props}
        />
    );
}
