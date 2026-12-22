import { useLayoutEffect, useRef, useState, type Ref, type ReactNode } from 'react';
import { PropertyOverflowPopover } from '@/ui/PropertyOverflowPopover';
import { PROPERTY_COUNT_CLASS } from '@/ui/propertyPresentation';
import { IconX } from '@/ui/icons';
import { PropertyTag } from '@/ui/PropertyTag';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { Tag, type TagMonoTone } from '@/ui/Tag';
import { fitRequirementTags, type RequirementDisplayValue } from './requirementMultiValueModel';
import './RequirementMultiValueCell.css';

export type RequirementMultiValueTone = TagMonoTone | 'neutral';

export function RequirementMultiValueCell({ values, label, tone = 'brand', onEdit, editButtonRef, editDisabled, compact = false, preview = false, renderTag, rows = 1, previewDisabled = false, previewReadOnly = false, onValueClick, onRemove, removeDisabled = false, bubbleValueClick = false, emptyLabel }: {
    onValueClick?: () => void;
    emptyLabel?: string;
    /** Embedded in an existing field trigger; keep its click-to-edit behavior. */
    bubbleValueClick?: boolean;
    onRemove?: (id: string) => void;
    removeDisabled?: boolean;
    rows?: 1 | 2 | 'all'; previewDisabled?: boolean;
    previewReadOnly?: boolean;
    renderTag?: (value: RequirementDisplayValue, full: boolean) => ReactNode;
    compact?: boolean; preview?: boolean; values: RequirementDisplayValue[]; label: string; tone?: RequirementMultiValueTone; onEdit?: () => void; editButtonRef?: Ref<HTMLButtonElement>; editDisabled?: boolean;
}) {
    const root = useRef<HTMLSpanElement>(null);
    const measure = useRef<HTMLSpanElement>(null);
    const [visible, setVisible] = useState(values.length);
    const [overflow, setOverflow] = useState(false);
    useLayoutEffect(() => {
        if (rows === 'all') {
            setVisible(values.length);
            setOverflow(false);
            return;
        }
        const update = () => {
            if (!root.current || !measure.current) return;
            const tags = [...measure.current.querySelectorAll<HTMLElement>('[data-measure-tag]')];
            const widths = tags.map(tag => tag.getBoundingClientRect().width);
            const available = root.current.clientWidth;
            const counts = measure.current.querySelectorAll<HTMLElement>('[data-measure-count]');
            const nextVisible = fitRequirementTags(widths, available, hidden => counts[hidden - 1]?.getBoundingClientRect().width ?? 32, 4, rows);
            setVisible(nextVisible);
            const nextOverflow = nextVisible < widths.length || widths.some(width => width > available);
            setOverflow(nextOverflow);
        };
        update();
        const observer = new ResizeObserver(update);
        if (root.current) observer.observe(root.current);
        if (measure.current) observer.observe(measure.current);
        return () => observer.disconnect();
    }, [values, tone, compact, rows]);
    const ValueTag = compact ? PropertyTag : Tag;
    const tag = (value: RequirementDisplayValue, full = false) => renderTag ? renderTag(value, full) : <ValueTag key={value.id} variant="mono" tone={tone === 'neutral' ? 'brand' : tone} className={`requirement-multi-tag${tone === 'neutral' ? ' requirement-business-tag' : ''}${full ? ' requirement-multi-tag-full' : ''}`}>{full && onRemove ? <span className="requirement-multi-removable-tag"><span>{value.label}</span><button type="button" className="requirement-multi-remove" aria-label={`移除${label}：${value.label}`} disabled={removeDisabled || editDisabled} onClick={event => { event.stopPropagation(); onRemove(value.id); }}><IconX size={12} aria-hidden /></button></span> : value.label}</ValueTag>;
    const tagsContent = <>{values.slice(0, visible).map(value => tag(value))}</>;
    const editTrigger = <button ref={editButtonRef} disabled={editDisabled} type="button" aria-label={`编辑${label}`} className={`requirement-multi-trigger min-w-0 ${overflow ? '!w-auto' : 'flex-1'}`} onClick={onEdit}>{values.length ? tagsContent : compact ? <PropertyEmptyValue field={label} readOnly={editDisabled} label={emptyLabel} /> : <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>}</button>;
    const allValues = <div role="list" aria-label={`全部${label}`} className="requirement-multi-values" tabIndex={0}>{values.map(value => <span role="listitem" key={value.id}>{tag(value, true)}</span>)}</div>;
    const count = <span className={`requirement-multi-count ${compact ? PROPERTY_COUNT_CLASS : ''}`}>{values.length > visible ? `+${values.length - visible}` : '…'}</span>;
    const content = <>
        {values.slice(0, visible).map(value => tag(value))}
        {values.length > visible && count}
    </>;
    return <span ref={root} className={`requirement-multi-cell${rows !== 1 ? ' requirement-multi-wrapped-rows' : ''}`} onClick={event => { if (!bubbleValueClick) event.stopPropagation(); onValueClick?.(); }}>
        {!values.length && onEdit ? editTrigger : !values.length ? compact ? <PropertyEmptyValue field={label} label={emptyLabel} /> : <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span> : <>
            <span ref={measure} className="requirement-multi-measure" aria-hidden>
                {values.map(value => <span data-measure-tag key={value.id}>{tag(value)}</span>)}
                {values.map((value, index) => <span key={`count-${value.id}`} data-measure-count className={`requirement-multi-count ${compact ? PROPERTY_COUNT_CLASS : ''}`}>+{index + 1}</span>)}
            </span>
            {preview ? overflow ? <PropertyOverflowPopover passive disabled={previewDisabled} label={`${label} · ${values.length}`} content={allValues} className="w-full">
                <span className="requirement-multi-inline" tabIndex={previewReadOnly && !previewDisabled ? 0 : undefined} aria-label={previewReadOnly ? `查看全部${label}，共 ${values.length} 项` : undefined}>{content}</span>
            </PropertyOverflowPopover> : <span className="requirement-multi-inline">{content}</span> : overflow ? <>
                {onEdit && editTrigger}
                <PropertyOverflowPopover hoverTargetRef={root} label={`${label} · ${values.length}`} content={allValues} className={onEdit ? 'shrink-0' : 'w-full'}>
                    <button type="button" style={onEdit ? { width: 'auto', flexShrink: 0 } : undefined} className="requirement-multi-trigger" aria-label={`查看全部${label}，共 ${values.length} 项`} onClick={event => event.stopPropagation()}>{onEdit ? count : content}</button>
                </PropertyOverflowPopover>
            </> : onEdit ? editTrigger : <span className="requirement-multi-inline">{content}</span>}
        </>}
    </span>;
}
