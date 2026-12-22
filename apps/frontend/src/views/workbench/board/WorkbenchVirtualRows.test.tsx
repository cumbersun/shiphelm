import { useMemo, useRef } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { WorkbenchVirtualRows } from './WorkbenchVirtualRows';
function Fixture({ count = 10000, locateKey, pinnedKeys = [] }: { count?: number; locateKey?: string; pinnedKeys?: string[] }) {
    const scrollRef = useRef<HTMLDivElement>(null);
    const rows = useMemo(() => Array.from({ length: count }, (_, i) => ({ key: `row-${i}`, height: 84, value: i })), [count]);
    return <div ref={scrollRef} data-testid="scroll" style={{ height: 600, overflowY: 'auto' }}>
        <WorkbenchVirtualRows rows={rows} scrollRef={scrollRef} locateKey={locateKey} pinnedKeys={pinnedKeys} renderRow={row => <button>任务{row.value}</button>} />
    </div>;
}
afterEach(() => vi.restoreAllMocks());
describe('工作台大数据窗口渲染', () => {
    it('mounts a bounded viewport for 10,000 rows and reaches the last row on scroll', async () => {
        render(<Fixture />);
        expect(screen.getAllByRole('button').length).toBeLessThan(40);
        expect(screen.queryByText('任务9999')).toBeNull();
        fireEvent.scroll(screen.getByTestId('scroll'), { target: { scrollTop: 839400 } });
        expect(await screen.findByText('任务9999')).toBeTruthy();
        expect(screen.getAllByRole('button').length).toBeLessThan(40);
        expect(screen.queryByText('任务0')).toBeNull();
    });
    it('keeps an editing or dragging row mounted outside the viewport', async () => {
        const view = render(<Fixture pinnedKeys={['row-0']} />);
        fireEvent.scroll(screen.getByTestId('scroll'), { target: { scrollTop: 420000 } });
        await screen.findByText('任务5000');
        expect(screen.getByText('任务0')).toBeTruthy();
        view.rerender(<Fixture />);
        await waitFor(() => expect(screen.queryByText('任务0')).toBeNull());
    });
    it('locates an unmounted target and clamps the viewport after filtering', async () => {
        const view = render(<Fixture locateKey="row-9000" />);
        expect(await screen.findByText('任务9000')).toBeTruthy();
        view.rerender(<Fixture count={2} />);
        expect(await screen.findByText('任务0')).toBeTruthy();
        expect(screen.getByText('任务1')).toBeTruthy();
    });
    it('keeps keyboard focus mounted when scrolling', async () => {
        render(<Fixture />);
        act(() => screen.getByText('任务0').focus());
        fireEvent.scroll(screen.getByTestId('scroll'), { target: { scrollTop: 420000 } });
        await screen.findByText('任务5000');
        expect(document.activeElement?.textContent).toBe('任务0');
    });
});
