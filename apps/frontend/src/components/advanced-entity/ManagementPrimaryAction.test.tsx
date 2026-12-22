import { useState } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { ManagementPrimaryAction, ManagementPrimaryActionContext } from './ManagementPrimaryAction';

it('moves only the active panel action and preserves panel draft state across tab switches', () => {
    const target = document.createElement('div');
    document.body.append(target);
    function Panel({ name }: { name: string }) {
        const [draft, setDraft] = useState('');
        return <><input aria-label={name} value={draft} onChange={event => setDraft(event.target.value)} />
            <ManagementPrimaryAction><button>{`新建${name}`}</button></ManagementPrimaryAction></>;
    }
    function Panels({ active }: { active: string }) {
        return <>{['业务线', '群组'].map(name => <ManagementPrimaryActionContext.Provider key={name} value={{ target, active: name === active }}>
            <div hidden={name !== active}><Panel name={name} /></div>
        </ManagementPrimaryActionContext.Provider>)}</>;
    }
    const view = render(<Panels active="业务线" />);
    expect(target.textContent).toBe('新建业务线');
    fireEvent.change(screen.getByLabelText('业务线'), { target: { value: '草稿' } });
    view.rerender(<Panels active="群组" />);
    expect(target.textContent).toBe('新建群组');
    view.rerender(<Panels active="业务线" />);
    expect((screen.getByLabelText('业务线') as HTMLInputElement).value).toBe('草稿');
    view.unmount();
    expect(target.childElementCount).toBe(0);
    target.remove();
});

it('keeps standalone page actions inline', () => {
    const { container } = render(<ManagementPrimaryAction><button>新建</button></ManagementPrimaryAction>);
    expect(container.contains(screen.getByRole('button', { name: '新建' }))).toBe(true);
});
