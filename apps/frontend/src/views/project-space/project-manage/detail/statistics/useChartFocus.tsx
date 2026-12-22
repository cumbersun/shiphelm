import { StatisticsIconButton } from './StatisticsIconButton';
import { createContext, useContext, useRef, useState, type ReactElement } from 'react';
import { Modal } from '@gate/gate-ui';
import { IconMaximize, IconMinimize } from '@/ui/icons';
import { useDrawerDismissLayer } from '@/ui/RightDrawer';

export const ChartDetailOpenContext = createContext(false);

export function useChartFocus(title: string) {
    const [expanded, setExpanded] = useState(false);
    const toggle = useRef<HTMLButtonElement>(null);
    const detailOpen = useContext(ChartDetailOpenContext);
    useDrawerDismissLayer(expanded);

    function close() {
        setExpanded(false);
        requestAnimationFrame(() => toggle.current?.focus({ preventScroll: true }));
    }

    const button = (
        <StatisticsIconButton ref={toggle}
            aria-label={(expanded ? '收起' : '放大') + title} tooltip={expanded ? '收起图表' : '放大图表'}
            aria-haspopup={expanded ? undefined : 'dialog'}
            onClick={expanded ? close : () => setExpanded(true)}>
            {expanded ? <IconMinimize size={14} /> : <IconMaximize size={14} />}
        </StatisticsIconButton>
    );

    function present(card: ReactElement) {
        if (!expanded) return card;
        return (
            <Modal opened withCloseButton={false} onClose={close} closeOnEscape={!detailOpen} closeOnClickOutside={!detailOpen} zIndex={1024}
                styles={{
                    inner: { alignItems: 'center', justifyContent: 'center' },
                    content: { flex: '0 1 auto', width: '1080px', maxWidth: 'calc(100vw - 32px)', padding: 0 },
                    body: { padding: 0 },
                }}
                classNames={{ content: 'stat-focus-dialog detail-surface-theme', header: 'stat-focus-dialog-heading' }}
                title={title}>
                {card}
            </Modal>
        );
    }

    return { expanded, button, present };
}
