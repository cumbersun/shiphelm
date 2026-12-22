import { useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { IconArrowUpRight } from '@/ui/icons';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import './RequirementToolbarSummary.css';
import './RequirementRelationCell.css';

/** Read-only relation labels stay separate from both row navigation and explicit project navigation. */
export function RequirementRelationCell({ value, projectId, project = false, icon, onOpen, openLabel }: {
    value?: string; projectId?: string; project?: boolean; icon?: ReactNode; onOpen?: () => void; openLabel?: string;
}) {
    const text = useRef<HTMLSpanElement>(null);
    const [overflow, setOverflow] = useState(false);
    const [opened, setOpened] = useState(false);
    const empty = !value || value === '-';
    useLayoutEffect(() => {
        const element = text.current;
        if (!element) return;
        const measure = () => setOverflow(element.scrollWidth > element.clientWidth + 1);
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(element);
        return () => observer.disconnect();
    }, [value]);
    return <span className="requirement-relation-cell" onClick={event => event.stopPropagation()} onAuxClick={event => event.stopPropagation()}>
        {(project || icon) && !empty && <span className="requirement-relation-icon">{icon ?? <SidebarMenuItemIcon itemKey="/project-space/projects" fallback={null} />}</span>}
        <Tooltip label={value} disabled={empty || !overflow} opened={overflow && opened}
            events={{ hover: false, focus: false }} position="bottom-start" multiline withinPortal zIndex={1400}
            classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}>
            <span ref={text} tabIndex={overflow && !empty ? 0 : undefined}
                className={`requirement-relation-name ${empty ? 'text-[var(--color-text-text-tertiary)]' : ''}`}
                onMouseEnter={() => setOpened(true)} onMouseLeave={() => setOpened(false)}
                onFocus={() => setOpened(true)} onBlur={() => setOpened(false)}
                onKeyDown={event => {
                    if (event.key === 'Escape' && opened) {
                        event.preventDefault(); event.stopPropagation(); setOpened(false);
                    }
                }}>{empty ? '-' : value}</span>
        </Tooltip>
        {projectId && <a className="requirement-project-open" href={`/project-space/projects/${encodeURIComponent(projectId)}`}
            target="_blank" rel="noopener noreferrer" aria-label={`打开项目：${value}（新标签页）`} title="在新标签页打开项目"
            onClick={event => event.stopPropagation()} onAuxClick={event => event.stopPropagation()}>
            <IconArrowUpRight size={14} stroke={1.5} aria-hidden />
        </a>}
        {!projectId && onOpen && !empty && <button type="button" className="requirement-project-open border-0 bg-transparent p-0 cursor-pointer"
            aria-label={openLabel ?? `打开关联项：${value}`} title={openLabel ?? '打开关联项'}
            onClick={event => { event.stopPropagation(); onOpen(); }}>
            <IconArrowUpRight size={14} stroke={1.5} aria-hidden />
        </button>}
    </span>;
}
