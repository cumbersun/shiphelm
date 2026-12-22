/**
 * @file src/views/project-space/project-manage/detail/components/detailUi.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情通用 UI 片段
 * @owner miquel-fe
 */
import { Input as GateInput, type InputProps as GateInputProps } from '@gate/gate-ui';
import type { ReactNode } from 'react';
import { SectionHeaderTitle } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';

type GateCountedInputProps = GateInputProps & {
    maxLength: number;
};

function GateCountedInput({ value, maxLength, ...props }: GateCountedInputProps) {
    const text = value == null ? '' : String(value);
    return (
        <GateInput
            {...props}
            value={value}
            maxLength={maxLength}
            size="sm"
            type="primary"
            rightSection={(
                <span className="pointer-events-none whitespace-nowrap text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {text.length} / {maxLength}
                </span>
            )}
            styles={{
                input: { paddingInlineEnd: 68 },
                section: { width: 64 },
            }}
        />
    );
}

function DetailSectionTitle({
    children,
    collapsed,
    onToggleCollapse,
    label,
    className = '',
}: {
    children: ReactNode;
    collapsed?: boolean;
    onToggleCollapse?: () => void;
    label?: string;
    className?: string;
}) {
    const sectionClassName = `project-section-header h-8 w-full ${className}`.trim();
    return (
        <SectionHeaderTitle
            title={children}
            collapsed={collapsed}
            onToggleCollapse={onToggleCollapse}
            label={label}
            className={sectionClassName}
        />
    );
}

function DetailPill({
    children,
    className = 'bg-[var(--app-surface-alt)] text-[var(--app-text-secondary)]',
}: {
    children: ReactNode;
    className?: string;
}) {
    return (
        <span className={`inline-flex max-w-full items-center rounded-md border border-solid px-2 py-0.5 text-[12px] font-semibold ${className}`}>
            <span className="truncate">{children}</span>
        </span>
    );
}

function EmptyPanel({ description }: { description: string }) {
    return <EmptyState label={description} className="py-10" />;
}
export { GateCountedInput, DetailSectionTitle, DetailPill, EmptyPanel };
