import type { ReactElement } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { ResourcePoolTagPicker, type ResourcePoolTagOption } from './ResourcePoolTagPicker';

vi.mock('@gate/gate-ui', async () => {
    const React = await import('react');

    return {
        SearchSelect: ({ data, onChange, targetComponent: Target, dropdownStyle, filter, withSearchBox, searchPlaceholder }: {
            data: ResourcePoolTagOption[];
            onChange: (value: string | null) => void;
            filter?: (search: string, option: ResourcePoolTagOption) => boolean;
            targetComponent: (props: { onClick: () => void; dropdownOpened?: boolean }) => ReactElement;
            dropdownStyle?: React.CSSProperties;
            withSearchBox?: boolean;
            searchPlaceholder?: string;
        }) => {
            const [opened, setOpened] = React.useState(false);
            const [search, setSearch] = React.useState('');

            return (
                <>
                    <Target onClick={() => setOpened((current) => !current)} dropdownOpened={opened} />
                    {opened ? (
                        <div role="listbox" style={dropdownStyle}>
                            {withSearchBox ? (
                                <input
                                    aria-label={searchPlaceholder}
                                    placeholder={searchPlaceholder}
                                    value={search}
                                    onChange={(event) => setSearch(event.target.value)}
                                />
                            ) : null}
                            {data.filter((option) => !filter || filter(search, option)).map((option) => (
                                <button
                                    key={option.value}
                                    type="button"
                                    aria-label={option.group ? `${option.group} ${option.label}` : option.label}
                                    onClick={() => {
                                        onChange(option.value);
                                        setOpened(false);
                                    }}
                                >
                                    {option.label}
                                </button>
                            ))}
                        </div>
                    ) : null}
                </>
            );
        },
    };
});

const roleOptions: ResourcePoolTagOption[] = [
    { value: '', label: '未设置' },
    { value: 'developer', label: '开发', description: '前端研发' },
];

it('renders the selected role as a tag and changes it from the tag picker', () => {
    const onChange = vi.fn();
    render(<ResourcePoolTagPicker ariaLabel="角色" value="developer" options={roleOptions} emptyLabel="未设置" onChange={onChange} />);

    expect(screen.getByText('开发')).toBeTruthy();
    const target = screen.getByRole('button', { name: '角色' });
    expect(target.getAttribute('title')).toBe('前端研发');
    // 与需求列表多值单元格一致：中性标签、无下拉箭头，展开状态由 aria-expanded 表达。
    expect(target.querySelector('.requirement-business-tag')?.textContent).toBe('开发');
    expect(target.querySelector('svg')).toBeNull();

    fireEvent.click(target);
    expect(target.getAttribute('aria-expanded')).toBe('true');

    const listbox = screen.getByRole('listbox');
    expect((listbox as HTMLElement).style.minWidth).toBe('200px');
    const options = within(listbox);
    fireEvent.click(options.getByRole('button', { name: '未设置' }));

    expect(onChange).toHaveBeenCalledWith(null);
    expect(target.getAttribute('aria-expanded')).toBe('false');
});

it('shows the empty value as secondary text instead of a pill', () => {
    render(<ResourcePoolTagPicker ariaLabel="角色" value="" options={roleOptions} emptyLabel="未设置" onChange={vi.fn()} />);

    expect(screen.getByText('未设置').closest('.requirement-business-tag')).toBeNull();
});

it('filters role options by description in the search box', () => {
    const onChange = vi.fn();
    render(
        <ResourcePoolTagPicker
            ariaLabel="角色"
            value=""
            options={[
                { value: '', label: '未设置' },
                { value: 'developer', label: '开发', description: '前端研发' },
                { value: 'qc', label: 'QC', description: '测试 / 质量' },
            ]}
            emptyLabel="未设置"
            searchPlaceholder="搜索角色名或描述"
            onChange={onChange}
        />,
    );

    fireEvent.click(screen.getByRole('button', { name: '角色' }));
    fireEvent.change(screen.getByPlaceholderText('搜索角色名或描述'), { target: { value: '前端' } });

    const options = within(screen.getByRole('listbox'));
    expect(options.getByRole('button', { name: '开发' })).toBeTruthy();
    expect(options.queryByRole('button', { name: 'QC' })).toBeNull();
});

it('keeps grouped module options selectable in the Gate UI Select', () => {
    const onChange = vi.fn();
    render(
        <ResourcePoolTagPicker
            ariaLabel="用户模块"
            value=""
            options={[
                { value: '', label: '无' },
                { value: 'module-a', label: '通用模块', group: '业务线 A' },
                { value: 'module-b', label: '通用模块', group: '业务线 B' },
            ]}
            emptyLabel="无"
            onChange={onChange}
        />,
    );

    fireEvent.click(screen.getByRole('button', { name: '用户模块' }));
    fireEvent.click(within(screen.getByRole('listbox')).getByRole('button', { name: '业务线 B 通用模块' }));

    expect(onChange).toHaveBeenCalledWith('module-b');
});

it('searches and selects APPQC by its name or description', () => {
    const onChange = vi.fn();
    render(<ResourcePoolTagPicker ariaLabel="角色" value="QC" options={[
        { value: 'QC', label: 'QC', description: '测试 / 质量' },
        { value: 'APPQC', label: 'APPQC', description: '客户端测试 / 质量' },
    ]} emptyLabel="未设置" searchPlaceholder="搜索角色名或描述" onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: '角色' }));
    fireEvent.change(screen.getByPlaceholderText('搜索角色名或描述'), { target: { value: '客户端' } });
    const options = within(screen.getByRole('listbox'));
    expect(options.queryByRole('button', { name: 'QC' })).toBeNull();
    fireEvent.click(options.getByRole('button', { name: 'APPQC' }));
    expect(onChange).toHaveBeenCalledWith('APPQC');
});
