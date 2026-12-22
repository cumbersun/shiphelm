import type { EntityKind } from './advancedEntityTypes';
import { useEffect, useRef, useState } from 'react';
import { showNotification } from '@gate/gate-ui';
import { IconCheck, IconCopy } from '@/ui/icons';
import { copyText } from '@/utils/clipboard';

/** Copy the public identifier without opening the row's detail drawer. */
export function ListNumberCell({ value, entityLabel = '' }: { value?: string; entityLabel?: string }) {
    const [copied, setCopied] = useState(false);
    const timer = useRef<ReturnType<typeof setTimeout>>();
    const request = useRef(0);

    useEffect(() => {
        setCopied(false);
        return () => {
            request.current += 1;
            clearTimeout(timer.current);
        };
    }, [value]);

    if (!value) return <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>;

    const handleCopy = async () => {
        const requestId = ++request.current;
        const ok = await copyText(value);
        if (requestId !== request.current) return;
        clearTimeout(timer.current);
        setCopied(ok);
        if (ok) timer.current = setTimeout(() => setCopied(false), 2000);
        else showNotification({ type: 'error', message: '复制失败，请重试' });
    };

    return <button
        type="button"
        aria-label={`复制${entityLabel}编号：${value}`}
        title={copied ? '已复制' : `复制${entityLabel}编号：${value}`}
        className="group/requirement-number inline-flex max-w-full min-w-0 cursor-pointer items-center gap-1 rounded px-1 py-1 border-0 bg-transparent text-[13px] font-normal text-[var(--color-text-text-primary)] hover:bg-[var(--gui-button-secondary-bg)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-primary)] transition-colors motion-reduce:transition-none"
        onClick={(event) => { event.stopPropagation(); void handleCopy(); }}
        onAuxClick={(event) => event.stopPropagation()}
    >
        <span className="min-w-0 truncate">{value}</span>
        {copied ? <IconCheck size={14} stroke={1.5} className="shrink-0" aria-hidden />
            : <IconCopy size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-secondary)] opacity-0 group-hover/requirement-number:opacity-100 group-focus-visible/requirement-number:opacity-100 transition-opacity duration-150 motion-reduce:transition-none" aria-hidden />}
        <span className="sr-only" role="status">{copied ? `已复制${entityLabel}编号` : ''}</span>
    </button>;
}

/** Public identifier belongs to the current entity, never to one of its relations. */
export function getListEntityNumber(row: Record<string, unknown>, entity: EntityKind): string | undefined {
    const keys = { requirements: ['requirement_no', 'requirementNo'], tasks: ['mission_no', 'missionNo'], bugs: ['bug_no', 'bugNo'], feedbacks: ['feedback_no', 'feedbackNo'], projects: ['project_no', 'projectNo'] }[entity];
    const value = row[keys[0]] ?? row[keys[1]];
    return typeof value === 'string' && value ? value : undefined;
}
