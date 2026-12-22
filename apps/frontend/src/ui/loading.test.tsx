import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Button, ConfigProvider, Modal, Spin } from 'antd';
import { InlineLoading } from './InlineLoading';
import { SectionLoading } from './SectionLoading';
import { DataTable } from './data-table/DataTable';
import { configureStaticLoading, loadingConfig } from './loadingConfig';

const columns = [{ accessorKey: 'name', header: '名称' }];

describe('Unified loading feedback', () => {
    it('uses the same accessible ring for inline and section loading, with scene-specific sizes', () => {
        const { container } = render(<><InlineLoading /><SectionLoading /><InlineLoading size={8} /></>);
        const rings = screen.getAllByRole('status');
        expect(rings).toHaveLength(3);
        expect(rings.every((ring) => ring.classList.contains('app-concentric-loading'))).toBe(true);
        expect(rings.map((ring) => ring.style.width)).toEqual(['12px', '24px', '12px']);
        expect(container.textContent).toContain('加载中');
        expect(rings[1].parentElement?.style.height).toBe('88px');
    });

    it('preserves rows while showing a refresh ring and clears it when the request finishes', () => {
        const { rerender } = render(<DataTable columns={columns} data={[{ name: '原有需求' }]} loading />);
        expect(screen.getByText('原有需求')).toBeTruthy();
        expect(screen.getByRole('status', { name: '正在刷新' })).toBeTruthy();
        rerender(<DataTable columns={columns} data={[{ name: '新的需求' }]} />);
        expect(screen.queryByRole('status')).toBeNull();
        expect(screen.getByText('新的需求')).toBeTruthy();
    });

    it('does not add a ring to the initial skeleton or show empty state while loading', () => {
        render(<DataTable columns={columns} data={[]} loading loadingVariant="skeleton" empty="暂无数据" />);
        expect(screen.queryByRole('status')).toBeNull();
        expect(screen.queryByText('暂无数据')).toBeNull();
    });

    it('shows a ring for the non-skeleton empty-table loading state', () => {
        render(<DataTable columns={columns} data={[]} loading />);
        expect(screen.getByRole('status')).toBeTruthy();
        expect(screen.queryByText('暂无数据')).toBeNull();
    });

    it('adapts native AntD button and Spin without allowing a duplicate submit', () => {
        const submit = vi.fn();
        const { container, rerender } = render(<ConfigProvider {...loadingConfig}><Button loading onClick={submit}>保存</Button><Spin /></ConfigProvider>);
        expect(container.querySelectorAll('.app-concentric-loading')).toHaveLength(2);
        fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));
        expect(submit).not.toHaveBeenCalled();
        rerender(<ConfigProvider {...loadingConfig}><Button onClick={submit}>保存</Button></ConfigProvider>);
        fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));
        expect(submit).toHaveBeenCalledOnce();
    });
    it('also adapts a static confirmation dialog while its request is pending', async () => {
        configureStaticLoading(undefined);
        let finish!: () => void;
        const pending = new Promise<void>((resolve) => { finish = resolve; });
        act(() => { Modal.confirm({ title: '确认保存', onOk: () => pending }); });
        try {
            fireEvent.click(await screen.findByRole('button', { name: /OK/ }));
            await waitFor(() => expect(document.querySelector('.ant-modal .app-concentric-loading')).not.toBeNull());
            await act(async () => { finish(); await pending; });
            await waitFor(() => expect(document.querySelector('.ant-modal .app-concentric-loading')).toBeNull());
        } finally {
            act(() => { Modal.destroyAll(); });
            ConfigProvider.config({ holderRender: undefined });
        }
    });

});
