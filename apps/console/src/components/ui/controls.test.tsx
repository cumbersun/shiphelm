import { expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { IconButton } from './icon-button';
import { IconRefresh, IconSearch } from './icons';
import { Checkbox } from './checkbox';

it('names icon actions and only submits when explicitly configured as a submit button', async () => {
    const submit = vi.fn();
    const refresh = vi.fn();
    render(
        <form
            onSubmit={(event) => {
                event.preventDefault();
                submit();
            }}
        >
            <IconButton label="刷新" onClick={refresh}>
                <IconRefresh aria-hidden="true" />
            </IconButton>
            <IconButton label="搜索" type="submit">
                <IconSearch aria-hidden="true" />
            </IconButton>
        </form>,
    );
    const button = screen.getByRole('button', { name: '刷新' });
    expect(button.title).toBe('');
    await userEvent.click(button);
    expect(refresh).toHaveBeenCalledOnce();
    expect(submit).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: '搜索' }));
    expect(submit).toHaveBeenCalledOnce();
});
it('retains checkbox label activation, keyboard toggling and fieldset disabling', async () => {
    function Example() {
        const [checked, setChecked] = useState(false);
        return (
            <>
                <label>
                    <Checkbox
                        checked={checked}
                        onChange={(event) => setChecked(event.target.checked)}
                    />
                    帮助中心
                </label>
                <fieldset disabled>
                    <label>
                        <Checkbox />
                        版本更新
                    </label>
                </fieldset>
            </>
        );
    }
    render(<Example />);
    const checkbox = screen.getByRole('checkbox', {
        name: '帮助中心',
    }) as HTMLInputElement;
    await userEvent.click(screen.getByText('帮助中心'));
    expect(checkbox.checked).toBe(true);
    checkbox.focus();
    await userEvent.keyboard(' ');
    expect(checkbox.checked).toBe(false);
    const disabled = screen.getByRole('checkbox', {
        name: '版本更新',
    }) as HTMLInputElement;
    await userEvent.click(screen.getByText('版本更新'));
    expect(disabled.checked).toBe(false);
    expect(disabled.matches(':disabled')).toBe(true);
});
