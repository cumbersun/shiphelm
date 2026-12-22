import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ModelPicker } from './ModelPicker';

afterEach(cleanup);

test('dynamic models show the selection and default can be restored', () => {
    const change = vi.fn();
    render(<ModelPicker models={[{ id: 'a', label: 'Model A' }]} value="a" disabled={false} onChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: '模型：Model A' }));
    expect(screen.getByRole('button', { name: 'Model A' }).getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: '默认' }));
    expect(change).toHaveBeenCalledWith('');
    expect(screen.queryByText('选择模型')).toBeNull();
});

test('a historical model missing from the catalog remains visible without substitution', () => {
    const change = vi.fn();
    render(<ModelPicker models={[]} value="old-model" disabled={false} onChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: '模型：old-model（未在目录中）' }));
    expect(screen.getByRole('button', { name: 'old-model（未在目录中）' }).getAttribute('aria-pressed')).toBe('true');
    expect(change).not.toHaveBeenCalled();
});

test('locked model picker cannot open', () => {
    render(<ModelPicker value="" disabled onChange={vi.fn()} />);
    const trigger = screen.getByRole('button', { name: '模型：默认模型' });
    expect(trigger.hasAttribute('disabled')).toBe(true);
    fireEvent.click(trigger);
    expect(screen.queryByText('选择模型')).toBeNull();
});


test('shows the reported default model without changing the default selection', () => {
    const change = vi.fn();
    const { rerender } = render(<ModelPicker models={[{ id: 'a', label: 'Model A', is_default: true }]} value="" disabled={false} onChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: '模型：Model A' }));
    expect(screen.getByRole('button', { name: '默认（Model A）' }).getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: '默认（Model A）' }));
    expect(change).toHaveBeenCalledWith('');
    rerender(<ModelPicker models={[{ id: 'b', label: 'Model B', is_default: true }]} value="" disabled={false} onChange={change} />);
    expect(screen.getByRole('button', { name: '模型：Model B' })).toBeTruthy();
});

test('never infers a default from catalog order and preserves an explicit model choice', () => {
    const { rerender } = render(<ModelPicker models={[{ id: 'a', label: 'Model A' }]} value="" disabled={false} onChange={vi.fn()} />);
    expect(screen.getByRole('button', { name: '模型：默认模型' })).toBeTruthy();
    rerender(<ModelPicker models={[{ id: 'a', label: 'Model A', is_default: true }, { id: 'b', label: 'Model B' }]} value="b" disabled={false} onChange={vi.fn()} />);
    expect(screen.getByRole('button', { name: '模型：Model B' })).toBeTruthy();
});
