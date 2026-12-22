import { useRef } from 'react';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { PropertyOverflowPopover } from './PropertyOverflowPopover';

it('hover reveals every value without stealing focus and allows entering the panel', async () => {
    const user = userEvent.setup(); const edit = vi.fn();
    render(<><input aria-label="其他字段" /><PropertyOverflowPopover label="所属端 · 3" content={<div>WEB / APP / 服务端</div>}><button onClick={edit}>+2</button></PropertyOverflowPopover></>);
    await user.click(screen.getByLabelText('其他字段'));
    await user.hover(screen.getByRole('button', { name: '+2' }));
    const panel = await screen.findByRole('dialog');
    expect(panel.textContent).toContain('WEB / APP / 服务端');
    expect(document.activeElement).toBe(screen.getByLabelText('其他字段'));
    await user.hover(panel);
    expect(screen.getByRole('dialog')).toBeTruthy();
    await user.unhover(panel);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(edit).not.toHaveBeenCalled();
});
it('passive count previews on focus of the editing button; clicking still enters the editor', async () => {
    const user = userEvent.setup(); const edit = vi.fn();
    render(<button onClick={edit}>标签<PropertyOverflowPopover passive label="标签 · 3" content={<div>一 二 三</div>}><span>+2</span></PropertyOverflowPopover></button>);
    await user.tab();
    expect(await screen.findByRole('dialog')).toBeTruthy();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '标签+2' }));
    await user.click(screen.getByText('+2'));
    expect(edit).toHaveBeenCalledTimes(1);
});

it('整个值区可悬停预览；点击值仍编辑，点击数量仍可固定预览', async () => {
    const user = userEvent.setup(); const edit = vi.fn();
    function Field() {
        const area = useRef<HTMLSpanElement>(null);
        return <span ref={area}><button onClick={edit}>WEB</button>
            <PropertyOverflowPopover hoverTargetRef={area} label="所属端 · 3" content={<div>WEB / APP / H5</div>}><button>+2</button></PropertyOverflowPopover>
        </span>;
    }
    render(<Field />);
    await user.hover(screen.getByRole('button', { name: 'WEB' }));
    expect(await screen.findByRole('dialog')).toBeTruthy();
    expect(edit).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: 'WEB' }));
    expect(edit).toHaveBeenCalledOnce();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '+2' }));
    expect(await screen.findByRole('dialog')).toBeTruthy();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
});
it('预览中的操作可点击，不因编辑按钮失焦而提前关闭', async () => {
    const user = userEvent.setup(); const open = vi.fn();
    render(<button>关联需求<PropertyOverflowPopover passive label="关联需求 · 2" content={<button onClick={open}>打开关联需求</button>}><span>REQ-1 +1</span></PropertyOverflowPopover></button>);
    await user.tab();
    await user.click(await screen.findByRole('button', { name: '打开关联需求' }));
    expect(open).toHaveBeenCalledOnce();
});

it('passive previews also follow keyboard focus on legacy role-button owners', async () => {
    const user = userEvent.setup(); const edit = vi.fn();
    render(<span role="button" tabIndex={0} onClick={edit}><PropertyOverflowPopover passive label="已选人员" content={<div>完整姓名</div>}><span>头像</span></PropertyOverflowPopover></span>);
    await user.tab();
    expect(await screen.findByRole('dialog', { name: '已选人员' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(edit).not.toHaveBeenCalled();
});
