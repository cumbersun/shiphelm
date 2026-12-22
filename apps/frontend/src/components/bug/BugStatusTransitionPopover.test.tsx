import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { BugStatusTransitionPopover } from './BugStatusTransitionPopover';
import { resetBugStatusTransitionDraftCacheForTests, subscribeRetrospectiveRequiredFields } from './bugStatusTransitionPanel';

const { mutateAsync, notify } = vi.hoisted(() => ({ mutateAsync: vi.fn(), notify: vi.fn() }));
vi.mock('@/api/bugApi', () => ({
    useBugEnumsQuery: () => ({ data: undefined }),
    useUpdateBugStatusMutation: () => ({ mutateAsync, isPending: false }),
    usePatchBugMutation: () => ({ mutateAsync, isPending: false }),
}));
vi.mock('@/ui', async () => ({ PopupMenu: (await import('@/ui/PopupMenu')).PopupMenu }));
vi.mock('@gate/gate-ui', () => ({
    Button: ({ children, onClick, disabled }: any) => <button onClick={onClick} disabled={disabled}>{children}</button>,
    Input: ({ value, onChange, placeholder }: any) => <input value={value} onChange={onChange} placeholder={placeholder} />,
    Textarea: ({ value, onChange, placeholder }: any) => <textarea value={value} onChange={onChange} placeholder={placeholder} />,
    Select: ({ data, value, onChange }: any) => <select value={value} onChange={(event) => onChange(event.target.value)}>{data.map((item: any) => <option key={item.value} value={item.value}>{item.label}</option>)}</select>,
    showNotification: notify,
}));

beforeEach(() => {
    mutateAsync.mockReset();
    notify.mockReset();
    resetBugStatusTransitionDraftCacheForTests();
});
function openResolved(onSuccess = vi.fn()) {
    render(<BugStatusTransitionPopover bug={{ id: 'bug-1', title: '测试缺陷', status: 'new' }} onSuccess={onSuccess}><button>新建</button></BugStatusTransitionPopover>);
    fireEvent.click(screen.getByText('新建'));
    fireEvent.click(screen.getByText('已解决'));
    return onSuccess;
}

it('constrains the expanded form to available height with actions outside the scroll area', () => {
    openResolved();
    const scrollArea = screen.getByRole('region', { name: '状态流转表单' });
    expect(scrollArea.className).toContain('overflow-y-auto');
    expect(scrollArea.className).toContain('min-h-0');
    expect(scrollArea.parentElement?.style.maxHeight).toContain('--radix-popover-content-available-height');
    expect(scrollArea.contains(screen.getByText('流转'))).toBe(false);
    expect(screen.getByText('流转').parentElement?.className).toContain('shrink-0');
});

it('submits the resolved payload and refreshes only after success', async () => {
    mutateAsync.mockResolvedValue({});
    const onSuccess = openResolved();
    fireEvent.change(screen.getByPlaceholderText('如4.5'), { target: { value: '4.5' } });
    fireEvent.change(screen.getByPlaceholderText('请描述问题引发的具体接口、代码块，或其他说明描述'), { target: { value: ' 测试根因 ' } });
    fireEvent.click(screen.getByText('流转'));
    await waitFor(() => expect(onSuccess).toHaveBeenCalledOnce());
    expect(mutateAsync).toHaveBeenCalledWith({ status: 'resolved', resolution: { reason: 'fixed', fixDurationHours: 4.5 }, note: '测试根因' });
    expect(screen.queryByText('流转')).toBeNull();
});

it('灰度或生产关闭时复盘必填为空，用已有 warning 提示弹出指定文案', () => {
    const hinted: string[][] = [];
    const unsubscribe = subscribeRetrospectiveRequiredFields((keys) => {
        hinted.push(keys);
    });
    render(
        <BugStatusTransitionPopover
            bug={{
                id: 'bug-online',
                title: '线上缺陷',
                status: 'resolved',
                discoveryPhase: 'prod',
                resolution: { reason: 'fixed' },
            }}
        >
            <button>已解决</button>
        </BugStatusTransitionPopover>,
    );
    fireEvent.click(screen.getByText('已解决'));
    fireEvent.click(screen.getByText('流转'));
    expect(notify).toHaveBeenCalledWith({ type: 'warning', message: '灰度/生产Bug请填写复盘字段' });
    expect(hinted).toEqual([['missedReport', 'missedTest', 'improvement']]);
    expect(mutateAsync).not.toHaveBeenCalled();
    expect(screen.queryByText('流转')).toBeNull();
    unsubscribe();
});

it('keeps the form open and preserves the draft on failure', async () => {
    mutateAsync.mockRejectedValue(new Error('保存失败'));
    const onSuccess = openResolved();
    fireEvent.change(screen.getByPlaceholderText('如4.5'), { target: { value: '2' } });
    fireEvent.click(screen.getByText('流转'));
    await waitFor(() => expect(notify).toHaveBeenCalledWith({ type: 'error', message: '保存失败' }));
    expect((screen.getByPlaceholderText('如4.5') as HTMLInputElement).value).toBe('2');
    expect(screen.getByText('流转')).toBeTruthy();
    expect(onSuccess).not.toHaveBeenCalled();
});
