import '@/test/resizeObserver';
import { forwardRef, useImperativeHandle, useRef } from 'react';
import { afterEach, vi } from 'vitest';
import { cleanup } from '@testing-library/react';
afterEach(cleanup);
vi.mock('@gate/gate-ui', () => ({
    showNotification: vi.fn(),
    Modal: Object.assign(({ opened, title, children, onClose }: any) => opened ? <div role="dialog" aria-label={title}><button aria-label="关闭" onClick={onClose}>×</button>{children}</div> : null, { Footer: ({ children }: any) => <footer>{children}</footer> }),
    Skeleton: () => <span aria-hidden="true" />,
    Tooltip: ({ children }: any) => <>{children}</>,
    Empty: ({label,bottomSection}:any) => <div>{label}{bottomSection}</div>,
    Radio: ({ label, className, styles: _styles, ...props }: any) => <label className={className}><input type="radio" {...props} />{label}</label>,
    Avatar: ({ children }: any) => <span>{children}</span>,
    Button: ({ children, loading: _loading, type: _type, htmlType, ...props }: any) => <button type={htmlType ?? 'button'} {...props}>{children}</button>,
    Textarea: ({ size: _size, resize: _resize, ...props }: any) => <textarea {...props} />,
    Input: ({ htmlType, rightSection, invalid, error, ...props }: any) => <><input {...props} type={htmlType} />{rightSection}</>,
    Select: ({ data, value, onChange, disabled, 'aria-label': label }: any) => <select aria-label={label} value={value ?? ''} disabled={disabled} onChange={event => onChange(event.target.value || null)}><option value="" />{data.map((item: any) => <option key={item.value ?? item} value={item.value ?? item}>{item.label ?? item}</option>)}</select>,
    MultiSelect: ({ data, value, onChange, disabled, 'aria-label': label }: any) => <select multiple aria-label={label} value={value} disabled={disabled} onChange={event => onChange(Array.from(event.target.selectedOptions).map(option => option.value))}>{data.map((item: any) => <option key={item.value} value={item.value}>{item.label}</option>)}</select>,
}));
vi.mock('@/ui', () => ({
    RightDrawer: ({ children }: any) => <div>{children}</div>,
    DangerConfirmDialog: ({ open, title, onConfirm, onOpenChange, loading }: any) => open ? <div role="dialog" aria-label={title}><button type="button" onClick={() => onOpenChange?.(false)}>取消</button><button disabled={loading} onClick={onConfirm}>确认删除</button></div> : null,
}));
vi.mock('@/components/MarkdownPreviewEditor', () => ({ MarkdownPreviewEditor: ({ value, onChange, disabled }: any) => <textarea aria-label="描述" value={value} disabled={disabled} onChange={event => onChange(event.target.value)} /> }));
vi.mock('@/components/activity/ActivityRichTextEditor', () => ({ ActivityRichTextEditor: ({ value, onChange, disabled }: any) => <textarea aria-label="评论内容" value={value} disabled={disabled} onChange={event => onChange({ content: event.target.value, mentionedUserIds: [] })} /> }));
vi.mock('@/components/activity/activityTimelineShared', () => ({ ActivityContent: ({ content }: any) => <p>{content.raw}</p> }));

vi.mock('@/components/RichTextEditor', () => ({ RichTextEditor: forwardRef(({ value, onChange, onBlur, disabled }: any, ref) => { const latest = useRef(value); latest.current = value; useImperativeHandle(ref, () => ({ getHtmlAfterUploads: async () => latest.current }), []); return <textarea aria-label="任务描述编辑器" onBlur={onBlur} value={value} disabled={disabled} onChange={event => onChange(event.target.value)} />; }) }));

vi.mock('@/views/requirement-create/CreateRequirementSidebar', () => ({
    REQUIREMENT_CREATE_SIDEBAR_Z_INDEX: 1300,
    SidebarGroup: ({ title, children }: any) => <section><h3>{title}</h3>{children}</section>,
    PrioritySidebarField: ({ value, onChange }: any) => <select aria-label="优先级 *" value={value} onChange={event => onChange(event.target.value)}>{['P0','P1','P2','P3'].map(item => <option key={item}>{item}</option>)}</select>,
    ParticipantRoleRow: ({ roleKey, selectedIds, options, onSelectedIdsChange, multiple = true }: any) => <select multiple={multiple} aria-label={roleKey === '经办人' ? '经办人 *' : roleKey} value={multiple ? selectedIds : selectedIds[0] ?? ''} onChange={event => onSelectedIdsChange(Array.from(event.target.selectedOptions).map(option => option.value))}>{options.map((item: any) => <option key={item.value} value={item.value}>{item.label}</option>)}</select>,
    BusinessLineEditableRow: ({ value, options, onChange }: any) => <select aria-label="主导业务线 *" value={value} onChange={event => onChange(event.target.value)}><option value="" />{options.map((item: any) => <option key={item.value} value={item.value}>{item.label}</option>)}</select>,
    IterationEditableField: ({ value, options, onChange }: any) => <select aria-label="所属迭代" value={value} onChange={event => onChange(event.target.value)}><option value="" />{options.map((item: any) => <option key={item.value} value={item.value}>{item.label}</option>)}</select>,
}));
vi.mock('@/components/advanced-entity/ManagementDatePicker', () => ({ ManagementDateRangePicker: ({ 'aria-label': label }: any) => <input aria-label={label} />, ManagementDatePicker: ({ 'aria-label': label }: any) => <input aria-label={label} type="date" /> }));
Object.defineProperty(window, 'matchMedia', { writable: true, value: (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }) });

vi.mock('@/components/BusinessLineCascader', () => ({ BusinessLineCascader: ({ value, options, onChange }: any) => <select aria-label="主导业务线 *" value={value} onChange={event => onChange(event.target.value)}>{options.map((item: any) => <option key={item.value} value={item.value}>{item.label}</option>)}</select> }));

vi.mock('@/views/requirement-lifecycle/work-item-execution-v5/LocalToolsHeaderButton', () => ({ LocalToolsHeaderButton: ({ disabledReason }: any) => <button disabled={Boolean(disabledReason)} title={disabledReason}>本地工具</button> }));

vi.mock('@/ui/SidebarUserSelect', async (importOriginal) => {
    const gate = await import('@gate/gate-ui');
    return { ...await importOriginal<typeof import('@/ui/SidebarUserSelect')>(), SidebarUserSelect: gate.Select, SidebarUserMultiSelect: gate.MultiSelect, SidebarUserOptionRow: ({ label }: any) => <span>{label}</span>, SidebarUserOptionCheck: () => null };
});
