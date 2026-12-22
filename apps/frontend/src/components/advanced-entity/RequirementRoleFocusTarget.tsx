import { useEffect, useRef, type ReactNode } from 'react';
import { useRevealRequirementProperties } from '@/views/requirement-lifecycle/RequirementDetailV5Layout';
import './RequirementPeopleCell.css';

/** One-shot list navigation only. Never activates a role editor or changes members. */
export function RequirementRoleFocusTarget({ roleKey, requirementId, children }: {
    roleKey?: string; requirementId: string; children: ReactNode;
}) {
    const revealProperties = useRevealRequirementProperties();
    const root = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!roleKey || !root.current) return;
        const container = root.current;
        const aliases = roleKey === 'PM' ? ['PMO', 'PM'] : roleKey === 'DEV' ? ['DEV', 'FE', 'WBE'] : [roleKey];
        let target: HTMLElement | undefined;
        let frame = 0;
        let removeTransitionListener = () => {};
        let timer: ReturnType<typeof setTimeout> | undefined;
        let originalTabIndex: string | null = null;
        const locate = () => {
            if (target) return;
            const rows = [...container.querySelectorAll<HTMLElement>('[data-participant-role], [data-requirement-person-field]')];
            target = aliases.map(role => rows.find(row => (row.dataset.participantRole ?? row.dataset.requirementPersonField) === role)).find(Boolean);
            if (!target && roleKey === 'UI') target = container.querySelector<HTMLElement>('[data-requirement-participants][data-participants-ready="true"]') ?? undefined;
            if (!target) return;
            originalTabIndex = target.getAttribute('tabindex');
            target.tabIndex = -1;
            target.setAttribute('data-list-role-highlight', '');
            const focusRole = () => {
                target?.scrollIntoView({ block: 'center', inline: 'nearest', behavior: 'instant' });
                target?.focus({ preventScroll: true });
            };
            const panel = target.closest<HTMLElement>('.requirement-detail-properties');
            // Narrow layouts animate a previously hidden properties panel. Focus after it becomes visible.
            if (panel && getComputedStyle(panel).visibility === 'hidden') {
                const onTransitionEnd = (event: TransitionEvent) => {
                    if (event.target !== panel || getComputedStyle(panel).visibility === 'hidden') return;
                    focusRole(); removeTransitionListener();
                };
                panel.addEventListener('transitionend', onTransitionEnd);
                removeTransitionListener = () => panel.removeEventListener('transitionend', onTransitionEnd);
            }
            revealProperties?.();
            frame = requestAnimationFrame(() => {
                frame = requestAnimationFrame(() => {
                    if (!panel || getComputedStyle(panel).visibility !== 'hidden') { focusRole(); removeTransitionListener(); }
                });
            });
            timer = setTimeout(() => target?.removeAttribute('data-list-role-highlight'), 2000);
        };
        const observer = new MutationObserver(locate);
        observer.observe(container, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-participants-ready'] });
        locate();
        return () => {
            observer.disconnect(); clearTimeout(timer); cancelAnimationFrame(frame); removeTransitionListener();
            target?.removeAttribute('data-list-role-highlight');
            if (originalTabIndex === null) target?.removeAttribute('tabindex');
            else target?.setAttribute('tabindex', originalTabIndex);
        };
    }, [roleKey, requirementId, revealProperties]);
    if (!roleKey) return <>{children}</>;
    return <div ref={root} className="requirement-role-focus-target">{children}</div>;
}
