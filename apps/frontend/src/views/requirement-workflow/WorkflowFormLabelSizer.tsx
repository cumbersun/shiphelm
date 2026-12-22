import { useLayoutEffect, useRef } from 'react';
import type { RuntimeField } from './runtimeApi';

/** Measure unwrapped labels in the same font; all rows share the resulting column. */
export function WorkflowFormLabelSizer({ fields }: { fields: RuntimeField[] }) {
    const probe = useRef<HTMLDivElement>(null);
    const labelsKey = JSON.stringify(fields.map(({ fieldKey, label, required }) => [fieldKey, label, required]));
    useLayoutEffect(() => {
        const element = probe.current;
        const form = element?.parentElement;
        if (!element || !form) return;
        const measure = () => {
            const width = Math.max(0, ...Array.from(element.children, child => child.getBoundingClientRect().width));
            form.style.setProperty('--wf-property-measured-label-width', `${Math.ceil(width) + 8}px`);
        };
        measure();
        const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(measure);
        for (const child of element.children) observer?.observe(child);
        return () => {
            observer?.disconnect();
            form.style.removeProperty('--wf-property-measured-label-width');
        };
    }, [labelsKey]);
    return <div ref={probe} className="wf-form-label-probe" aria-hidden="true">
        {fields.map(field => <span key={field.fieldKey}>{field.required && <span className="wf-property-required">*</span>}{field.label}</span>)}
    </div>;
}
