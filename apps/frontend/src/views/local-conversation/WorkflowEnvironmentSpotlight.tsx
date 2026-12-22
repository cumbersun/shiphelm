import { useLayoutEffect, useRef, type ReactNode } from 'react';
import { useGatewayDialogCount } from '@/components/gateway-connection/gatewayDialogVisibility';
import { driver } from 'driver.js';
import 'driver.js/dist/driver.css';

export function WorkflowEnvironmentSpotlight({ active, children }: { active: boolean; children: ReactNode }) {
    const notice = useRef<HTMLDivElement>(null);
    const dismissed = useRef(false);
    const dialogOpen = useGatewayDialogCount(count => count > 0);

    useLayoutEffect(() => {
        if (dialogOpen) {
            dismissed.current = true;
            return;
        }
        const target = notice.current;
        const button = target?.querySelector<HTMLButtonElement>('button:not([disabled])');
        if (!active || dismissed.current || !target || !button) return;

        const guide = driver({
            animate: false,
            focus: 'none',
            popoverClass: 'cli-environment-guide',
            onDestroyStarted: () => {
                dismissed.current = true;
                guide.destroy();
            },
            stagePadding: 5,
            stageRadius: 10,
            overlayOpacity: 0.48,
        });
        guide.highlight({
            element: target,
            popover: {
                side: 'top',
                align: 'start',
                title: '使用本地AI工具执行任务',
                description: '检测本机环境尚未配置完成，点击下方右侧按钮完成配置步骤。',
                showButtons: [],
            },
        });
        target.focus({ preventScroll: true });
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || !guide.isActive()) return;
            dismissed.current = true;
            event.preventDefault();
            event.stopImmediatePropagation();
            guide.destroy();
        };
        window.addEventListener('keydown', closeOnEscape, true);
        return () => {
            window.removeEventListener('keydown', closeOnEscape, true);
            guide.destroy();
        };
    }, [active, dialogOpen]);

    if (!active) return <>{children}</>;
    return (
        <div ref={notice} className="cli-environment-spotlight" tabIndex={-1} onClickCapture={event => {
            if (event.target instanceof Element && event.target.closest('button')) dismissed.current = true;
        }}>
            {children}
        </div>
    );
}
