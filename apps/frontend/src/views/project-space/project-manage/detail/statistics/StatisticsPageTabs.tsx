import { Tabs } from '@gate/gate-ui';
import { useTabStripDrag } from './useTabStripDrag';
import type { Board } from './demoCharts';

type Props = {
    pages: Board[];
    selected: string;
    sortable: boolean;
    onSelect: (id: string) => void;
    onReorder: (order: string[]) => void;
};

export function StatisticsPageTabs({ pages, selected, sortable, onSelect, onReorder }: Props) {
    const custom = pages.filter(({ id }) => id !== 'overview' && id !== 'demo').map(({ id }) => id);
    const enabled = sortable && custom.length > 1;
    const { strip, viewport, start, preview, suppressClick } = useTabStripDrag(custom, enabled, onReorder);
    const dragged = preview && pages.find((page) => page.id === preview.id);
    const visible = pages.filter((page) => page !== dragged);
    if (preview && dragged) visible.splice(pages.length - custom.length + preview.index, 0, dragged);

    return (
        <div className="stat-tab-strip" ref={strip} data-sorting={!!dragged || undefined}
            onPointerDownCapture={() => { suppressClick.current = false; }}
            onClickCapture={(event) => {
                if (suppressClick.current && event.detail > 0) {
                    event.stopPropagation();
                    event.preventDefault();
                    suppressClick.current = false;
                }
            }}>
            <div className="stat-page-tabs" ref={viewport}>
                <Tabs type="capsules" size="sm" value={'stat-' + selected} onChange={(value) => {
                    if (value && value !== 'stat-' + selected) onSelect(value.slice(5));
                }}>
                    <Tabs.List aria-label="统计子页">
                        {visible.map(({ id, name }) => {
                            const movable = enabled && custom.includes(id);
                            return (
                                <Tabs.Tab
                                    key={id}
                                    value={'stat-' + id}
                                    title={movable ? '拖动调整顺序，或按 Alt + 左右方向键移动' : undefined}
                                    aria-keyshortcuts={movable ? 'Alt+ArrowLeft Alt+ArrowRight' : undefined}
                                    data-sort-id={movable ? id : undefined}
                                    data-drop-slot={dragged?.id === id || undefined}
                                    onPointerDown={movable ? (event) => start(event, id) : undefined}
                                    onKeyDownCapture={(event) => {
                                        if (!movable || preview || !event.altKey || !['ArrowLeft', 'ArrowRight'].includes(event.key)) return;
                                        event.preventDefault();
                                        event.stopPropagation();
                                        const from = custom.indexOf(id);
                                        const to = from + (event.key === 'ArrowLeft' ? -1 : 1);
                                        if (to < 0 || to >= custom.length) return;
                                        const next = [...custom];
                                        [next[from], next[to]] = [next[to], next[from]];
                                        onReorder(next);
                                    }}
                                >
                                    {name}
                                </Tabs.Tab>
                            );
                        })}
                    </Tabs.List>
                </Tabs>
            </div>
            {dragged && <span aria-hidden="true" className="stat-tab-drag-label">{dragged.name}</span>}
        </div>
    );
}
