import { useCallback, useEffect, useId, useImperativeHandle, useMemo, useRef, useState, type Ref, type PointerEvent as ReactPointerEvent } from 'react';
import {
    Button as GateButton,
    Avatar as GateAvatar,
    Input as GateInput,
    MultiSelect as GateMultiSelect,
    Radio,
    Skeleton as GateSkeleton,
    showNotification,
} from '@gate/gate-ui';
import { DatePickerDesktop } from '@/ui/DatePicker';
import { Plus, Trash2 } from 'lucide-react';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import {
    type AcceptanceReportContent,
    type AcceptanceReport,
    type EnvironmentAcceptanceContent,
    type AcceptanceTable,
    useAcceptanceReportQuery,
    useSaveAcceptanceReportMutation,
} from '@/api/acceptanceReportApi';
import { InlineRichTextField, type InlineRichTextFieldHandle } from '@/components/rich-text-editor/InlineRichTextField';
import { IconAlertCircle, IconCircleCheck, IconCheck, IconChevronRight, IconMinus, IconX } from '@/ui/icons';
import { isRichTextBlank } from '@/utils/richTextBlank';
import { RequiredFieldLabel } from '@/ui/FormFieldFeedback';
import { EmptyState } from '@/ui/EmptyState';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { PopupMenu } from '@/ui/PopupMenu';
import type { BugListItem } from '@/types/bug';
import { RequirementBugPanelV5 } from '../RequirementBugPanelV5';
import { acceptanceReportErrors, validatePreReleaseDifference } from './acceptanceReportValidation';
import { shouldShowMergedAcceptanceReport } from './acceptanceReportViewMode';
import './AcceptanceReportWorkspace.css';

const acceptanceChannelOptions = [
    { value: 'Web', label: 'Web' },
    { value: 'H5', label: 'H5' },
    { value: 'App', label: 'App' },
    { value: '服务端', label: '服务端' },
];

const basicInfoFields: Array<{
    key: keyof AcceptanceReportContent['basicInfo'];
    label: string;
    placeholder: string;
}> = [
    { key: 'acceptor', label: '验收人', placeholder: '选择验收人' },
    { key: 'acceptanceEnvironment', label: '验收环境', placeholder: '填写环境序号' },
    { key: 'acceptanceChannel', label: '验收端', placeholder: '选择验收端' },
    { key: 'deviceModel', label: '设备型号', placeholder: '填写设备型号和系统版本' },
    { key: 'acceptanceDate', label: '验收时间', placeholder: 'YYYY-MM-DD' },
    { key: 'testAccount', label: '测试账号', placeholder: '填写测试账号' },
];

const LAST_BASIC_INFO_KEY = 'acceptance-report:last-basic-info';
type ChecklistResult = { passed: boolean | null; notApplicable?: boolean; remark: string };

function readLastBasicInfo(): Pick<AcceptanceReportContent['basicInfo'], 'deviceModel' | 'testAccount'> {
    try {
        const value = JSON.parse(localStorage.getItem(LAST_BASIC_INFO_KEY) ?? '{}') as Record<string, unknown>;
        return {
            deviceModel: typeof value.deviceModel === 'string' ? value.deviceModel : '',
            testAccount: typeof value.testAccount === 'string' ? value.testAccount : '',
        };
    } catch {
        return { deviceModel: '', testAccount: '' };
    }
}

function rememberBasicInfo(basicInfo: AcceptanceReportContent['basicInfo']): void {
    try {
        localStorage.setItem(LAST_BASIC_INFO_KEY, JSON.stringify({
            deviceModel: basicInfo.deviceModel ?? '',
            testAccount: basicInfo.testAccount ?? '',
        }));
    } catch {
        // 本地存储不可用时不影响验收报告编辑。
    }
}

function cloneContent<T>(content: T): T {
    return JSON.parse(JSON.stringify(content)) as T;
}

function environmentContentWithDefaultDifference(content: EnvironmentAcceptanceContent): EnvironmentAcceptanceContent {
    return { ...cloneContent(content), diffFromTest: content.diffFromTest ?? false };
}

function nonBlankScopeTable(table: AcceptanceTable): AcceptanceTable {
    return { ...table, rows: table.rows.filter((row) => Object.values(row.cells).some((cell) => cell.value.trim())) };
}

function blankRow(table: AcceptanceTable): AcceptanceTable['rows'][number] {
    return { id: crypto.randomUUID(), cells: Object.fromEntries(table.columns.map(({ id }) => [id, { value: '', type: 'text' }])) };
}

function testReportForDisplay(content: AcceptanceReportContent, editable: boolean): AcceptanceReportContent {
    const prepare = (table: AcceptanceTable) => {
        const next = nonBlankScopeTable(table);
        if (editable) {
            const emptyRowCount = next.rows.length ? 1 : 3;
            for (let index = 0; index < emptyRowCount; index++) next.rows.push(blankRow(table));
        }
        return next;
    };
    return { ...content, scope: { coreFlow: prepare(content.scope.coreFlow), keyMetrics: prepare(content.scope.keyMetrics) } };
}

function fieldLabel(label: string, required: boolean) {
    return required ? <RequiredFieldLabel>{label}</RequiredFieldLabel> : label;
}

function FieldError({ message }: { message?: string }) {
    return message ? <p className="acceptance-field-error">{message}</p> : null;
}

function parseAcceptanceDate(value: string | undefined): Date | null {
    if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return null;
    const date = new Date(`${value}T00:00:00`);
    return Number.isNaN(date.getTime()) ? null : date;
}

function formatAcceptanceDate(date: Date): string {
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
}

function updateTable(table: AcceptanceTable, update: (next: AcceptanceTable) => void) {
    return {
        setCell(rowId: string, columnId: string, value: string) {
            const next = structuredClone(table);
            const row = next.rows.find((item) => item.id === rowId);
            if (row) {
                row.cells[columnId] = { value, type: 'text' };
                if (row === next.rows[next.rows.length - 1] && value.trim()) next.rows.push(blankRow(next));
            }
            update(next);
        },
        insertRow(afterIndex: number) {
            const next = structuredClone(table);
            next.rows.splice(afterIndex + 1, 0, blankRow(next));
            update(next);
        },
        removeRow(rowId: string) {
            if (table.rows.length <= 1) return;
            const rows = table.rows.filter((row) => row.id !== rowId);
            if (Object.values(rows[rows.length - 1].cells).some((cell) => cell.value.trim())) rows.push(blankRow(table));
            update({ ...table, rows });
        },
        removeColumn(columnId: string) {
            if (table.columns.length <= 1) return;
            const next = structuredClone(table);
            next.columns = next.columns.filter((column) => column.id !== columnId);
            next.rows.forEach((row) => { delete row.cells[columnId]; });
            update(next);
        },
        setColumnTitle(columnId: string, title: string) {
            const next = structuredClone(table);
            const column = next.columns.find((item) => item.id === columnId);
            if (column) column.title = title;
            update(next);
        },
    };

}

function ScopeTableCellEditor({ value, onChange, readOnly, columnTitle }: { columnTitle: string; value: string; onChange: (value: string) => void; readOnly: boolean }) {
    const editorRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const editor = editorRef.current;
        if (editor && document.activeElement !== editor && editor.innerText !== value) {
            editor.innerText = value;
        }
    }, [value]);

    return <div
        ref={editorRef}
        aria-label="表格单元格"
        aria-multiline="true"
        role="textbox"
        contentEditable={!readOnly}
        suppressContentEditableWarning
        data-placeholder={readOnly ? undefined : `填写${columnTitle || '内容'}`}
        className={`flex min-h-6 w-full flex-col justify-center whitespace-pre-wrap break-words px-1 py-0.5 leading-5 outline-none empty:before:content-[attr(data-placeholder)] empty:before:text-[var(--color-text-text-tertiary,#a0a3a7)] ${readOnly ? 'cursor-default' : 'cursor-text'}`}
        onInput={(event) => onChange(event.currentTarget.innerText.replace(/\r/g, ''))}
    />;
}

function ScopeTableEditor({ title, table, onChange, readOnly, numbered = false, required = false }: { required?: boolean; numbered?: boolean; title: string; table: AcceptanceTable; onChange: (table: AcceptanceTable) => void; readOnly: boolean }) {
    const actions = updateTable(table, onChange);
    const [selectedRowId, setSelectedRowId] = useState<string | null>(null);
    const [selectedColumnId, setSelectedColumnId] = useState<string | null>(null);
    const selectedRowRef = useRef<string | null>(null);
    const selectedColumnRef = useRef<string | null>(null);
    const selectedRow = table.rows.find((row) => row.id === selectedRowId);
    const selectedColumn = table.columns.find((column) => column.id === selectedColumnId);

    function removeSelectedRow() {
        if (!selectedRow) return;
        actions.removeRow(selectedRow.id);
        selectedRowRef.current = null;
        setSelectedRowId(null);
    }

    function removeSelectedColumn() {
        if (!selectedColumn) return;
        actions.removeColumn(selectedColumn.id);
        selectedColumnRef.current = null;
        setSelectedColumnId(null);
    }

    function selectRow(rowId: string) {
        selectedRowRef.current = rowId;
        selectedColumnRef.current = null;
        setSelectedRowId(rowId);
        setSelectedColumnId(null);
    }

    function selectColumn(columnId: string) {
        selectedColumnRef.current = columnId;
        selectedRowRef.current = null;
        setSelectedColumnId(columnId);
        setSelectedRowId(null);
    }

    function handleRowOpenChange(rowId: string, open: boolean) {
        if (open) {
            selectRow(rowId);
            return;
        }
        if (!open && selectedRowRef.current === rowId) {
            selectedRowRef.current = null;
            setSelectedRowId(null);
        }
    }

    function handleColumnOpenChange(columnId: string, open: boolean) {
        if (open) {
            selectColumn(columnId);
            return;
        }
        if (!open && selectedColumnRef.current === columnId) {
            selectedColumnRef.current = null;
            setSelectedColumnId(null);
        }
    }

    return (
        <section className={readOnly ? 'acceptance-scope-readonly' : undefined}>

            <div className="mb-2">
                <h3 className="m-0 text-[15px] font-semibold text-[var(--color-text-text-primary,#202124)]">{numbered ? <NumberedTitle title={title} required={required} /> : fieldLabel(title, required)}</h3>
            </div>
            <fieldset disabled={readOnly} className="m-0 min-w-0 border-0 p-0">
                <table className="acceptance-scope-table w-full min-w-[560px] table-fixed border-collapse text-left text-[13px]">
                    <colgroup><col className="w-12" />{table.columns.map((column) => <col key={column.id} />)}</colgroup>
                    <thead><tr><th scope="col" className="w-12 border border-solid border-[var(--color-line-divider-strong,#e6e8eb)] bg-[var(--color-cmpt-bg-soft,#f7f8fa)] p-2 text-center">#</th>
                        {table.columns.map((column) => <th key={column.id} scope="col" className="group relative border border-solid border-[var(--color-line-divider-strong,#e6e8eb)] bg-[var(--color-cmpt-bg-soft,#f7f8fa)] p-1 text-left">
                            {!readOnly && table.columns.length > 1 && <PopupMenu open={selectedColumnId === column.id} onOpenChange={(open) => { handleColumnOpenChange(column.id, open); }}><PopupMenu.Trigger><button type="button" aria-label={`选择${column.title || '未命名'}列`} aria-pressed={selectedColumnId === column.id} className="acceptance-scope-handle acceptance-column-handle" onPointerDown={(event) => { event.stopPropagation(); selectColumn(column.id); }} onClick={(event) => { event.preventDefault(); selectColumn(column.id); }} /></PopupMenu.Trigger><PopupMenu.Content aria-label="列操作" size="sm" side="top" align="center" sideOffset={4} menu={[]} popupRender={() => <GateButton size="xs" type="secondary" aria-label="删除选中列" className="!h-5 !min-h-5 !w-5 !min-w-5 !rounded-[4px] !border-0 !p-0" onClick={removeSelectedColumn}><Trash2 size={16} /></GateButton>} classNames={{ content: 'z-[1500] min-w-0 border-0 bg-transparent p-0 shadow-none' }} /></PopupMenu>}
                            <GateInput size="xs" value={column.title} classNames={{ input: '!border-0 !bg-transparent !text-left !shadow-none focus:!border-0 focus:!bg-transparent focus:!outline-none focus:!shadow-none' }} onChange={(event) => actions.setColumnTitle(column.id, event.currentTarget.value)} /></th>)}</tr></thead>
                    <tbody>{table.rows.map((row, rowIndex) => <tr key={row.id}><td className="group relative border border-solid border-[var(--color-line-divider-strong,#e6e8eb)] p-1 text-center"><PopupMenu open={selectedRowId === row.id} onOpenChange={(open) => { handleRowOpenChange(row.id, open); }}><PopupMenu.Trigger><button type="button" aria-label={`选择第${rowIndex + 1}行`} aria-pressed={selectedRowId === row.id} className="acceptance-scope-handle acceptance-row-handle" onPointerDown={(event) => { event.stopPropagation(); selectRow(row.id); }} onClick={(event) => { event.preventDefault(); selectRow(row.id); }} /></PopupMenu.Trigger><PopupMenu.Content aria-label="行操作" size="sm" side="left" align="center" sideOffset={4} menu={[]} popupRender={() => <GateButton size="xs" type="secondary" aria-label="删除选中行" className="!h-5 !min-h-5 !w-5 !min-w-5 !rounded-[4px] !border-0 !p-0" disabled={table.rows.length <= 1} onClick={removeSelectedRow}><Trash2 size={16} /></GateButton>} classNames={{ content: 'z-[1500] min-w-0 border-0 bg-transparent p-0 shadow-none' }} /></PopupMenu><button type="button" aria-label={`在第${rowIndex + 1}行后插入行`} title="插入行" className="acceptance-insert-row" onClick={(event) => { event.stopPropagation(); actions.insertRow(rowIndex); }}><Plus size={14} /></button><span className="flex h-7 items-center justify-center text-[var(--color-text-text-tertiary,#8b8d91)]">{rowIndex + 1}</span></td>{table.columns.map((column) => <td key={column.id} onClick={(event) => {
                            if (!readOnly && event.target === event.currentTarget) event.currentTarget.querySelector<HTMLElement>('[contenteditable]')?.focus();
                        }} className="border border-solid border-[var(--color-line-divider-strong,#e6e8eb)] p-1 align-middle"><ScopeTableCellEditor columnTitle={column.title} readOnly={readOnly} value={row.cells[column.id]?.value ?? ''} onChange={(value) => actions.setCell(row.id, column.id, value)} /></td>)}</tr>)}</tbody>
                </table>
            </fieldset>
        </section>
    );
}

function BasicInfoTable({
    basicInfo,
    onChange,
    readOnly,
    assignee,
    errors = {},
}: {
    basicInfo: AcceptanceReportContent['basicInfo'];
    onChange: (key: keyof AcceptanceReportContent['basicInfo'], value: string) => void;
    readOnly: boolean;
    errors?: Record<string, string>;
    assignee: { id?: string; name?: string; avatarUrl?: string };
}) {
    const acceptanceChannels = (basicInfo.acceptanceChannel ?? '').split(',').map((value) => value.trim()).filter(Boolean);
    return (
        <div className="acceptance-basic-info-container overflow-x-auto border border-solid border-[var(--color-line-divider-strong,#e6e8eb)]">
            <style>{`.acceptance-basic-info-table tbody tr:not(:last-child) > :is(th, td) { border-bottom: 1px solid var(--color-line-divider-strong, #e6e8eb) !important; }`}</style>
            <table className="acceptance-basic-info-table w-full min-w-[680px] border-collapse text-left">
                <tbody>
                    {basicInfoFields.map((field) => (
                        <tr key={field.key} className="last:[&>th]:border-b-0 last:[&>td]:border-b-0">
                            <th scope="row" className="w-[160px] border-0 border-r border-b border-solid border-[var(--color-line-divider-strong,#e6e8eb)] bg-[var(--color-cmpt-bg-soft,#f7f8fa)] px-2 py-1 text-left text-[14px] font-semibold text-[var(--color-text-text-primary,#202124)]">
                                {fieldLabel(field.label, !readOnly)}
                            </th>
                            <td data-invalid={errors[field.key] ? true : undefined} tabIndex={errors[field.key] ? -1 : undefined} className="border-0 border-b border-solid border-[var(--color-line-divider-strong,#e6e8eb)] px-2 py-1">
                                {field.key === 'acceptor' ? <div aria-label="验收人" className="flex min-h-8 w-full items-center gap-2 px-1 text-left">
                                    {assignee.name ? <><GateAvatar size={20} src={assignee.avatarUrl || null} name={assignee.name} rounded autoContrast /><span className="min-w-0 truncate text-[13px] text-[var(--color-text-text-primary,#202124)]">{assignee.name}</span></> : <span className="text-[13px] text-[var(--color-text-text-tertiary,#a0a3a7)]">未分配责任人</span>}
                                </div> : <div className="acceptance-basic-info-editor">
                                    {field.key === 'acceptanceChannel' ? <GateMultiSelect
                                        aria-label="验收端"
                                        data={acceptanceChannelOptions}
                                        value={acceptanceChannels}
                                        size="sm"
                                        dropdownSize="sm"
                                        placeholder={field.placeholder}
                                        disabled={readOnly}
                                        className="acceptance-basic-info-channel"
                                        classNames={{
                                            input: '!border-0 !bg-transparent !shadow-none',
                                            option: '!px-2 !py-1.5 !text-[13px]',
                                        }}
                                        onChange={(value: string[]) => onChange('acceptanceChannel', value.join(','))}
                                    /> : field.key === 'acceptanceDate' ? <DatePickerDesktop
                                        aria-label="验收时间"
                                        locale="zh"
                                        inputFormat="YYYY-MM-DD"
                                        value={parseAcceptanceDate(basicInfo.acceptanceDate)}
                                        size="sm"
                                        targetComponent={({ value }) => <span className="acceptance-basic-info-date-display" data-empty={!value || undefined}>{value || field.placeholder}</span>}
                                        placeholder={field.placeholder}
                                        hideIcons
                                        withClear={false}
                                        withinPortal
                                        zIndex={1300}
                                        dropdownPosition="bottom-start"
                                        popoverOffset={4}
                                        w="100%"
                                        disabled={readOnly}
                                        onChange={(date) => onChange('acceptanceDate', date ? formatAcceptanceDate(date) : '')}
                                    /> : <GateInput
                                        aria-label={field.label}
                                        aria-invalid={Boolean(errors[field.key])}
                                        size="sm"
                                        value={basicInfo[field.key] ?? ''}
                                        readOnly={readOnly}
                                        placeholder={field.placeholder}
                                        classNames={{ input: '!border-0 !bg-transparent !shadow-none focus:!border-0 focus:!outline-none focus:!shadow-none' }}
                                        onChange={(event) => onChange(field.key, event.currentTarget.value)}
                                    />}
                                </div>}
                                <FieldError message={errors[field.key]} />
                            </td>
                        </tr>
                    ))}
                </tbody>
            </table>
        </div>
    );
}

function NumberedTitle({ title, required = false }: { title: string; required?: boolean }) {
    const split = title.indexOf(' ');
    return <><span className="acceptance-heading-number">{title.slice(0, split)}</span>{' '}{fieldLabel(title.slice(split + 1), required)}</>;
}

const checklistChoices = [{ value: 'passed', label: '通过' }, { value: 'not-applicable', label: '不涉及', selectedIcon: IconMinus }] as const;
const conclusionChoices = [{ value: 'passed', label: '通过', icon: IconCircleCheck }, { value: 'conditional_passed', label: '条件通过', icon: IconAlertCircle }] as const;

function ResultChoices<T extends string>({ choices, value, label, onChange, onClear }: {
    choices: readonly { value: T; label: string; icon?: typeof IconCheck; selectedIcon?: typeof IconCheck }[];
    value?: string;
    label: string;
    onChange: (value: T) => void;
    onClear?: () => void;
}) {
    const name = useId();
    return <div role="radiogroup" aria-label={label} className="acceptance-result-choices">
        {choices.map(({ value: option, label: text, icon: Icon, selectedIcon: SelectedIcon = IconCheck }) => <label key={option} data-choice={option}>
            <input type="radio" name={name} value={option} checked={value === option} onChange={() => onChange(option)} onClick={() => { if (value === option) onClear?.(); }} />
            <span>
                {Icon && <Icon size={16} aria-hidden />}
                <SelectedIcon className="acceptance-choice-check" size={14} aria-hidden />
                {text}
            </span>
        </label>)}
    </div>;
}

function checklistSelection(value?: ChecklistResult) {
    if (value?.passed === true) return 'passed';
    if (value?.notApplicable || (value?.passed === false && !value.remark?.trim())) return 'not-applicable';
    if (value?.passed === false || (value?.notApplicable !== false && value?.remark?.trim())) return 'failed';
    return undefined;
}

function ChecklistTable({
    content,
    results,
    errors = {},
    compact = false,
    onChange,
    readOnly,
}: {
    content: AcceptanceReportContent;
    errors?: Record<string, string>;
    compact?: boolean;
    results: NonNullable<AcceptanceReportContent['checklistResults']>;
    onChange: (itemId: string, value: ChecklistResult) => void;
    readOnly: boolean;
}) {
    const [columnWidths, setColumnWidths] = useState(compact ? [10, 52, 18, 20] : [16, 40, 20, 24]);
    const resizeRef = useRef<{ index: number; startX: number; tableWidth: number; widths: number[] } | null>(null);
    const minimumColumnWidths = [compact ? 8 : 12, 26, 18, 18];

    const startColumnResize = (index: number, event: ReactPointerEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();
        const tableWidth = event.currentTarget.closest('table')?.getBoundingClientRect().width ?? window.innerWidth;
        resizeRef.current = { index, startX: event.clientX, tableWidth, widths: columnWidths };
        const onPointerMove = (moveEvent: PointerEvent) => {
            const resize = resizeRef.current;
            if (!resize) return;
            const delta = (moveEvent.clientX - resize.startX) / Math.max(resize.tableWidth, 1) * 100;
            const minimumDelta = minimumColumnWidths[resize.index] - resize.widths[resize.index];
            const maximumDelta = resize.widths[resize.index + 1] - minimumColumnWidths[resize.index + 1];
            const appliedDelta = Math.min(Math.max(delta, minimumDelta), maximumDelta);
            const left = resize.widths[resize.index] + appliedDelta;
            setColumnWidths(resize.widths.map((width, widthIndex) => (
                widthIndex === resize.index ? left : widthIndex === resize.index + 1 ? resize.widths[widthIndex] - appliedDelta : width
            )));
        };
        const stopResize = () => {
            resizeRef.current = null;
            window.removeEventListener('pointermove', onPointerMove);
            window.removeEventListener('pointerup', stopResize);
        };
        window.addEventListener('pointermove', onPointerMove);
        window.addEventListener('pointerup', stopResize, { once: true });
    };

    return (
        <div className="acceptance-checklist-table overflow-x-auto border border-solid border-[var(--color-line-divider-strong,#e6e8eb)]">
            <style>{`
                .acceptance-checklist-table :is(img, video) {
                    display: block;
                    max-width: min(100%, 360px);
                    height: auto;
                }
                .acceptance-checklist-table .acceptance-checklist-result-options,
                .acceptance-checklist-table .acceptance-checklist-result-options label {
                    white-space: nowrap;
                }
            `}</style>
            <table className="w-full min-w-[840px] table-fixed border-collapse text-left text-[14px]">
                <colgroup>{columnWidths.map((width, index) => <col key={index} style={{ width: `${width}%` }} />)}</colgroup>
                <thead>
                    <tr className="bg-[var(--color-cmpt-bg-soft,#f7f8fa)] text-[var(--color-text-text-primary,#202124)]">
                        {['分类', '验收项', '是否通过', '备注'].map((title, index) => <th key={title} className="relative border-0 border-r border-b border-solid border-[var(--color-line-divider-strong,#e6e8eb)] px-3 py-2 text-left font-semibold last:border-r-0">
                            {fieldLabel(title, !readOnly && title === '是否通过')}
                            {index < columnWidths.length - 1 ? <button type="button" aria-label={`调整${title}列宽`} className="acceptance-checklist-resize-handle" onPointerDown={(event) => startColumnResize(index, event)} /> : null}
                        </th>)}
                    </tr>
                </thead>
                {content.checklist.groups.map((group) => <tbody key={group.id}>
                    {group.items.map((item, itemIndex) => {
                        const storedValue = results[item.id] ?? { passed: null, remark: '' };
                        const value = storedValue.passed === false && !storedValue.remark.trim()
                            ? { ...storedValue, passed: null, notApplicable: true }
                            : storedValue;
                        return (
                            <tr key={item.id} data-checklist-item={item.id}>
                                {itemIndex === 0 ? <th scope="rowgroup" rowSpan={group.items.length} className="border-0 border-r border-b border-solid border-[var(--color-line-divider-strong,#e6e8eb)] bg-[var(--color-cmpt-bg-soft,#f7f8fa)] px-3 py-2 text-left align-middle font-semibold text-[var(--color-text-text-primary,#202124)]">{group.title}</th> : null}
                                <td className="border-0 border-r border-b border-solid border-[var(--color-line-divider-strong,#e6e8eb)] px-3 py-2 text-[13px] font-normal leading-5 text-[var(--color-text-text-primary,#202124)]">{item.text}</td>
                                <td data-invalid={errors[`checklist-${item.id}`] ? true : undefined} className="border-0 border-r border-b border-solid border-[var(--color-line-divider-strong,#e6e8eb)] px-3 py-2 text-left">
                                    {compact && readOnly ? (
                                        <span className={value.passed ? 'acceptance-result-passed' : 'acceptance-result-static'}>
                                            {value.passed ? <><IconCheck size={15} aria-hidden />通过</> : value.notApplicable ? <><IconMinus size={15} aria-hidden />不涉及</> : checklistSelection(value) === 'failed' ? '未通过' : '—'}
                                        </span>
                                    ) : compact ? (
                                        <ResultChoices label={`${item.text}是否通过`} choices={checklistChoices} value={checklistSelection(value)}
                                            onClear={() => onChange(item.id, { ...value, passed: null, notApplicable: false })}
                                            onChange={(selected) => onChange(item.id, { ...value, passed: selected === 'passed' ? true : null, notApplicable: selected === 'not-applicable' })} />
                                    ) : (
                                    <Radio.Group
                                        aria-label={`${item.text}是否通过`}
                                        value={value.passed === true ? 'passed' : value.notApplicable ? 'not-applicable' : undefined}
                                        readOnly={readOnly}
                                        onChange={(selected) => onChange(item.id, selected === 'passed'
                                            ? { ...value, passed: true, notApplicable: false }
                                            : { ...value, passed: null, notApplicable: true })}
                                    >
                                        <div className="acceptance-checklist-result-options flex gap-3 whitespace-nowrap">
                                            <Radio disabled={readOnly} value="passed" label="通过" />
                                            <Radio disabled={readOnly} value="not-applicable" label="不涉及" />
                                        </div>
                                    </Radio.Group>
                                    )}
                                    <FieldError message={errors[`checklist-${item.id}`]} />
                                </td>
                                <td onClick={(event) => { if (!readOnly && event.target === event.currentTarget) event.currentTarget.querySelector<HTMLElement>('[contenteditable]')?.focus(); }} className="border-0 border-b border-solid border-[var(--color-line-divider-strong,#e6e8eb)] p-0"><ChecklistRemarkEditor readOnly={readOnly} value={value.remark} onChange={(remark) => onChange(item.id, { ...value, remark })} /></td>
                            </tr>
                        );
                    })}
                </tbody>)}
            </table>
        </div>
    );
}

function ChecklistRemarkEditor({ value, onChange, readOnly, required = false }: { required?: boolean; value: string; onChange: (value: string) => void; readOnly: boolean }) {
    const editorRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const editor = editorRef.current;
        if (editor && document.activeElement !== editor && editor.innerText !== value) {
            editor.innerText = value;
        }
    }, [value]);

    return <div
        ref={editorRef}
        role="textbox"
        aria-label={required ? '未通过原因' : '备注'}
        aria-required={required || undefined}
        aria-multiline="true"
        contentEditable={!readOnly}
        suppressContentEditableWarning
        data-placeholder={readOnly ? undefined : '填写备注'}
        className={`min-h-[36px] whitespace-pre-wrap break-words px-3 py-2 leading-5 outline-none empty:before:content-[attr(data-placeholder)] empty:before:text-[var(--color-text-text-tertiary,#a0a3a7)] ${readOnly ? 'cursor-default' : 'cursor-text'}`}
        onInput={(event) => onChange(event.currentTarget.innerText.replace(/\r/g, ''))}
    />;
}

export interface AcceptanceDraftHandle {
    dirty: boolean;
    busy: boolean;
    saveDraft: () => Promise<boolean>;
}

interface WorkspaceProps {
    requirement: Requirement;
    workItem: WorkItem;
    embeddedPreview?: boolean;
    documentView?: boolean;
    onSubmitted?: () => void;
    draftRef?: Ref<AcceptanceDraftHandle>;
}

export function AcceptanceReportWorkspace(props: WorkspaceProps) {
    const userId = useCurrentUserStore(state => state.user?.userId);
    // 切换登录人或报告时重建工作区，避免沿用上一位用户的本地草稿。
    return <AcceptanceReportWorkspaceContent key={`${userId ?? ''}:${props.requirement.id}:${props.workItem.id}`} {...props} />;
}

function AcceptanceReportWorkspaceContent(props: WorkspaceProps) {
    const reportQuery = useAcceptanceReportQuery(props.workItem.id, true);
    const report = reportQuery.data;
    if (reportQuery.isLoading) return <GateSkeleton h={128} radius={8} aria-label="正在加载验收报告" />;
    if (reportQuery.isError || !report) return <p>验收报告加载失败，请刷新后重试。</p>;
    if (report.environment !== 'test') {
        if (report.testContent && shouldShowMergedAcceptanceReport(Boolean(props.documentView), report)) {
            return <MergedAcceptanceDocument {...props} report={report} testContent={report.testContent} />;
        }
        return <EnvironmentAcceptanceWorkspace key={props.workItem.id} {...props} report={report} />;
    }
    return <TestAcceptanceWorkspace key={props.workItem.id} {...props} report={report} />;
}

function testPayload(content: AcceptanceReportContent) {
    return { ...content, scope: { coreFlow: nonBlankScopeTable(content.scope.coreFlow), keyMetrics: nonBlankScopeTable(content.scope.keyMetrics) } };
}

function ReportFooter({ busy, dirty, version, total, pending, onNext, save }: {
    busy: boolean; dirty: boolean; version: number; total: number; pending: number;
    onNext: () => void; save: (submit: boolean) => Promise<boolean>;
}) {
    return <div className="acceptance-floating-footer">
        <div className="acceptance-footer-status">
            <span role="status">{busy ? '保存中…' : dirty ? '有未保存修改' : version > 0 ? '草稿已保存' : '尚未保存'}</span>
            {total > 0 && <button type="button" disabled={!pending || busy} onClick={onNext}
                title={pending ? '跳到下一条未核对项' : undefined}>已核对 {total - pending}/{total} 项</button>}
        </div>
        <div className="acceptance-footer-actions">
            <GateButton size="sm" type="secondary" disabled={busy} onClick={() => void save(false)}>保存草稿</GateButton>
            <GateButton size="sm" type="primary" disabled={busy} onClick={() => void save(true)}>确认提交</GateButton>
        </div>
    </div>;
}

function focusFirstError(root: HTMLElement | null) {
    requestAnimationFrame(() => {
        const field = root?.querySelector<HTMLElement>('[data-invalid="true"]');
        if (!field) return;
        const control = field.querySelector<HTMLElement>('[contenteditable="true"]')
            ?? field.querySelector<HTMLElement>('input:not([type="hidden"]):not(:disabled), select:not(:disabled), [role="button"], button:not(:disabled)');
        (control ?? field).focus({ preventScroll: true });
        field.scrollIntoView?.({ block: 'center' });
    });
}

function BugDisclosure({ expanded, count, toggle }: { expanded: boolean; count: number; toggle: () => void }) {
    return <button className="acceptance-bug-toggle" type="button" aria-expanded={expanded} onClick={toggle}>
        <IconChevronRight size={16} aria-hidden />遗留问题（{count}）
    </button>;
}

const bugFilterMenu = {
    withinPortal: true,
    dropdownPosition: 'top-start',
    popoverWidth: 196,
    popoverMaxWidth: 'calc(100vw - 32px)',
    maxDropdownHeight: 240,
    zIndex: 1300,
} as const;

function TestAcceptanceWorkspace({ requirement, workItem, embeddedPreview = false, report, onSubmitted, draftRef }: WorkspaceProps & { report: AcceptanceReport }) {
    const saveMutation = useSaveAcceptanceReportMutation(workItem.id);
    const canEdit = report.canEdit && workItem.status !== 'completed';
    const [editSubmitted, setEditSubmitted] = useState(false);
    const readOnly = !canEdit || (report.submissionCount > 0 && !report.hasDraftChanges && !editSubmitted);
    const initial = useMemo(() => {
        const next = testReportForDisplay(report.content, !readOnly);
        next.basicInfo = { ...next.basicInfo };
        if (!readOnly) {
            const remembered = readLastBasicInfo();
            for (const key of ['deviceModel', 'testAccount'] as const) {
                if (!next.basicInfo[key]?.trim() && remembered[key]) next.basicInfo[key] = remembered[key];
            }
        }
        const assigneeName = workItem.assigneeName?.trim();
        const assigneeID = workItem.assigneeUserId?.trim();
        if (assigneeName && assigneeID) {
            next.basicInfo.acceptor = assigneeName;
            next.basicInfo.acceptorUserId = assigneeID;
            next.basicInfo.acceptorAvatarUrl = workItem.assigneeAvatarUrl ?? '';
        }
        return next;
    }, [report.content, report.version, readOnly, workItem.assigneeName, workItem.assigneeUserId, workItem.assigneeAvatarUrl]);
    const [content, setContent] = useState(initial);
    const [baseline, setBaseline] = useState(initial);
    const [baseVersion, setBaseVersion] = useState(report.version);
    const resultEditor = useRef<InlineRichTextFieldHandle>(null);
    const resultHtml = useRef(content.resultHtml);
    const [editorDirty, setEditorDirty] = useState(false);
    const workspaceRef = useRef<HTMLElement>(null);
    const savingRef = useRef(false);
    const [busy, setBusy] = useState(false);
    const [validating, setValidating] = useState(false);
    const [bugsExpanded, setBugsExpanded] = useState(false);
    const [openBugs, setOpenBugs] = useState<BugListItem[]>([]);
    const useSavedBugs = report.bugIds?.length > 0 || (report.version > 0 && (readOnly || report.content.conclusion === 'conditional_passed'));
    const initialBugIds = useSavedBugs ? report.bugIds : undefined;
    const [linkedBugIds, setLinkedBugIds] = useState<string[] | undefined>(initialBugIds);
    const [bugSelectionChanged, setBugSelectionChanged] = useState(false);
    const dirty = !readOnly && (editorDirty || JSON.stringify(testPayload(content)) !== JSON.stringify(testPayload(baseline))
        || (content.conclusion === 'conditional_passed' && bugSelectionChanged));
    const lastInitial = useRef(initial);
    useEffect(() => {
        if (lastInitial.current === initial || busy || (dirty && !readOnly)) return;
        lastInitial.current = initial;
        setContent(initial);
        setBaseline(initial);
        setBaseVersion(report.version);
        resultHtml.current = initial.resultHtml;
        setLinkedBugIds(initialBugIds);
        setBugSelectionChanged(false);
    }, [initial, initialBugIds, report.version, busy, dirty, readOnly]);
    const handleOpenBugs = useCallback((bugs: BugListItem[]) => {
        setOpenBugs((current) => (
            current.length === bugs.length && current.every((bug, index) => bug.id === bugs[index]?.id && bug.status === bugs[index]?.status)
                ? current
                : bugs
        ));
        if (bugs.length) setLinkedBugIds((current) => current ?? bugs.map((bug) => bug.id));
    }, []);
    const update = (apply: (next: AcceptanceReportContent) => void) => setContent((current) => {
        const next = cloneContent(current);
        apply(next);
        return next;
    });
    const save = async (submit: boolean) => {
        if (savingRef.current) return false;
        savingRef.current = true;
        setBusy(true);
        try {
            if (resultEditor.current && !await resultEditor.current.save()) return false;
            const payload = { ...testPayload(content), resultHtml: resultHtml.current };
            if (submit && Object.keys(acceptanceReportErrors(payload)).length) {
                setValidating(true);
                focusFirstError(workspaceRef.current);
                return false;
            }
            const bugIds = content.conclusion === 'conditional_passed'
                ? (linkedBugIds ?? openBugs.map((bug) => bug.id))
                : [];
            const savedReport = await saveMutation.mutateAsync({ content: payload, expectedVersion: baseVersion, submit, bugIds });
            const saved = testReportForDisplay(savedReport.content, !readOnly);
            rememberBasicInfo(saved.basicInfo);
            setContent(saved);
            setBaseline(saved);
            setBaseVersion(savedReport.version);
            resultHtml.current = saved.resultHtml;
            setEditorDirty(false);
            setBugSelectionChanged(false);
            setValidating(false);
            showNotification({ type: 'success', message: submit ? '测试验收报告已提交' : '草稿已保存' });
            if (submit) onSubmitted?.();
            return true;
        } catch {
            return false;
        } finally {
            savingRef.current = false;
            setBusy(false);
        }
    };
    const errors = validating ? acceptanceReportErrors(content) : {};
    const checklistResults = content.checklistResults ?? {};
    const items = content.checklist.groups.flatMap((group) => group.items);
    const pendingItems = items.filter((item) => !checklistSelection(checklistResults[item.id]));
    const lastJump = useRef<string>();
    function jumpToPending() {
        const last = items.findIndex((item) => item.id === lastJump.current);
        const target = items.slice(last + 1).find((item) => !checklistSelection(checklistResults[item.id])) ?? pendingItems[0];
        if (!target) return;
        lastJump.current = target.id;
        const row = Array.from(workspaceRef.current?.querySelectorAll<HTMLElement>('[data-checklist-item]') ?? [])
            .find((element) => element.dataset.checklistItem === target.id);
        row?.scrollIntoView?.({ block: 'center' });
        row?.querySelector<HTMLInputElement>('input[type="radio"]')?.focus({ preventScroll: true });
    }
    useImperativeHandle(draftRef, () => ({ dirty, busy, saveDraft: () => save(false) }));
    return (
        <section ref={workspaceRef} className="acceptance-report-workspace acceptance-document" aria-busy={busy}>
            <div className="acceptance-document-body" ref={(element) => { if (element) element.inert = busy; }}>
                <div className="flex items-baseline gap-2"><h2 className="m-0 text-[18px] font-semibold text-[var(--color-text-text-primary,#202124)]">验收文档</h2><span className="text-[12px] text-[var(--color-text-text-secondary,#84888c)]">PD验收 · 测试</span></div>
                {canEdit && readOnly ? <div><GateButton type="secondary" size="sm" onClick={() => setEditSubmitted(true)}>编辑报告</GateButton></div> : null}
                {!canEdit ? <p className="m-0 text-[13px] text-[var(--color-text-text-secondary,#84888c)]">{workItem.status === 'completed' ? '当前任务已完成，验收报告仅可查看。' : '仅当前任务责任人可编辑此验收报告。'}</p> : null}
                {!readOnly && report.hasDraftChanges ? <p className="m-0 text-[13px] text-[var(--color-text-text-warning,#d97706)]">当前内容包含提交后的草稿修改，尚未重新提交。</p> : null}
                <section><h3 className="mb-2 mt-0 text-[16px] font-semibold text-[var(--color-text-text-primary,#202124)]"><NumberedTitle title="1. 需求基本信息" /></h3><BasicInfoTable errors={errors} basicInfo={content.basicInfo} readOnly={readOnly} assignee={{ id: workItem.assigneeUserId, name: workItem.assigneeName, avatarUrl: workItem.assigneeAvatarUrl }} onChange={(key, value) => update((next) => { next.basicInfo[key] = value; })} /></section>
                <section className="flex flex-col gap-3">
                    <h3 className="m-0 text-[16px] font-semibold text-[var(--color-text-text-primary,#202124)]"><NumberedTitle title="2. 验收范围" /></h3>
                    <div className="acceptance-validation-block" data-invalid={errors.coreFlow ? true : undefined}>
                        <ScopeTableEditor readOnly={readOnly} required={!readOnly} title="2.1 核心流程" numbered table={content.scope.coreFlow} onChange={(table) => update((next) => { next.scope.coreFlow = table; })} />
                        <FieldError message={errors.coreFlow} />
                    </div>
                    <ScopeTableEditor readOnly={readOnly} title="2.2 关键数据指标" numbered table={content.scope.keyMetrics} onChange={(table) => update((next) => { next.scope.keyMetrics = table; })} />
                </section>
                <section><h3 className="mb-2 mt-0 text-[16px] font-semibold text-[var(--color-text-text-primary,#202124)]"><NumberedTitle title="3. 验收 CheckList" /></h3><ChecklistTable compact errors={errors} readOnly={readOnly} content={content} results={checklistResults} onChange={(itemId, value) => update((next) => { next.checklistResults = { ...(next.checklistResults ?? {}), [itemId]: value }; })} /></section>
                <section className="flex flex-col gap-2">
                    <h3 className="m-0 text-[16px] font-semibold text-[var(--color-text-text-primary,#202124)]"><NumberedTitle title="4. 验收结果" required={!readOnly} /></h3>
                    <div className="acceptance-result-field" data-invalid={errors.resultHtml ? true : undefined}>
                        <InlineRichTextField
                            ref={resultEditor}
                            minHeight={76}
                            ownerId={workItem.id}
                            readOnly={readOnly}
                            value={content.resultHtml}
                            projectId={requirement.projectId}
                            placeholder="填写验收结果"
                            emptyLabel="暂无验收结果"
                            ariaLabel="编辑验收结果"
                            savedMessage="已写入表单"
                            onDraftDirtyChange={setEditorDirty}
                            persist={async (html) => {
                                resultHtml.current = html;
                                update((next) => { next.resultHtml = html; });
                            }}
                            renderFooter={(draft) => <FieldError message={isRichTextBlank(draft) ? errors.resultHtml : undefined} />}
                        />
                        <div className="acceptance-preview-error"><FieldError message={errors.resultHtml} /></div>
                    </div>
                </section>
                <section className="acceptance-conclusion flex flex-col">
                    <h3 className="m-0 text-[16px] font-semibold text-[var(--color-text-text-primary,#202124)]"><NumberedTitle title="5. 验收结论" required={!readOnly} /></h3>
                    <div className="acceptance-validation-block" data-invalid={errors.conclusion ? true : undefined}>{readOnly ? <strong>{conclusionChoices.find((choice) => choice.value === content.conclusion)?.label ?? '—'}</strong> :
                        <ResultChoices label="验收结论" choices={conclusionChoices} value={content.conclusion} onChange={(value) => {
                            setBugsExpanded(value === 'conditional_passed');
                            update((next) => { next.conclusion = value; });
                        }} />}
                        <FieldError message={errors.conclusion} /></div>
                    <div>
                        <BugDisclosure expanded={bugsExpanded} count={linkedBugIds?.length ?? openBugs.length} toggle={() => setBugsExpanded(!bugsExpanded)} />
                        {!readOnly && content.conclusion === 'passed' && <span className="acceptance-muted">本次报告不关联遗留问题</span>}
                        <div className="acceptance-bug-list" hidden={!bugsExpanded}>
                            <RequirementBugPanelV5
                                req={requirement}
                                enabled
                                controlsVisible={bugsExpanded}
                                embeddedPreview={embeddedPreview}
                                presentation="table"
                                filterMenuProps={bugFilterMenu}
                                allowDelete={!readOnly}
                                readOnly={readOnly}
                                selectedBugIds={linkedBugIds}
                                onRemoveSelectedBug={(bugId) => { setBugSelectionChanged(true); setLinkedBugIds((current) => (current ?? openBugs.map((bug) => bug.id)).filter((id) => id !== bugId)); }}
                                onCreatedBug={(bugId) => { setBugSelectionChanged(true); setLinkedBugIds((current) => current?.includes(bugId) ? current : current ? [...current, bugId] : undefined); }}
                                onBugsChange={handleOpenBugs}
                            />
                        </div>
                    </div>
                </section>
            </div>
            {!readOnly && <ReportFooter busy={busy} dirty={dirty} version={baseVersion} total={items.length} pending={pendingItems.length} onNext={jumpToPending} save={save} />}
        </section>
    );
}

function MergedAcceptanceDocument({ requirement, workItem, report, testContent, embeddedPreview = false }: WorkspaceProps & { report: AcceptanceReport; testContent: AcceptanceReportContent }) {
    const [expanded, setExpanded] = useState(false);
    const content = report.content as unknown as EnvironmentAcceptanceContent;
    const scopeCount = Object.values(testContent.scope).reduce((sum, table) => sum + nonBlankScopeTable(table).rows.length, 0);
    const productionContent = report.productionContent ?? content;
    const finalConclusion = testContent?.conclusion === 'passed'
        && (!report.preReleaseContent || report.preReleaseContent.conclusion === 'passed')
        && productionContent.conclusion === 'passed' ? '通过' : '条件通过';
    const finalBugIds = [...new Set([
        ...(report.testBugIds ?? []),
        ...(report.preReleaseContent?.bugIds ?? []),
        ...(productionContent.bugIds ?? []),
    ])];
    const finalKeyMetrics = nonBlankScopeTable(testContent.scope.keyMetrics);
    return <section className="acceptance-report-workspace acceptance-document"><div className="acceptance-document-body">
            <h2 className="m-0 text-[20px] font-semibold">产品验收报告：{requirement.title}</h2>
            <section><h3><NumberedTitle title="1. 需求基本信息" /></h3><BasicInfoTable basicInfo={testContent.basicInfo} readOnly assignee={{ name: testContent.basicInfo.acceptor, avatarUrl: testContent.basicInfo.acceptorAvatarUrl }} onChange={() => {}} /></section>
            <section className="flex flex-col gap-3"><h3><NumberedTitle title="2. 验收范围" /></h3><ScopeTableEditor numbered title="2.1 核心流程" table={nonBlankScopeTable(testContent.scope.coreFlow)} readOnly onChange={() => {}} />{finalKeyMetrics.rows.length ? <ScopeTableEditor numbered title="2.2 关键数据指标" table={finalKeyMetrics} readOnly onChange={() => {}} /> : null}</section>
            <section><h3><NumberedTitle title="3. 验收 CheckList" /></h3><ChecklistTable compact content={testContent} results={testContent.checklistResults ?? {}} readOnly onChange={() => {}} /></section>
            <section><h3><NumberedTitle title="4. 验收结果" /></h3><InlineRichTextField ownerId={workItem.id} value={testContent.resultHtml} readOnly placeholder="填写验收结果" ariaLabel="验收结果" emptyLabel="暂无验收结果" persist={async () => {}} /></section>
            <section className="acceptance-conclusion flex flex-col"><h3><NumberedTitle title="5. 验收结论" /></h3><p className="m-0 font-medium">{finalConclusion}</p>{testContent.remainingIssues ? <p>{testContent.remainingIssues}</p> : null}<BugDisclosure expanded={expanded} count={finalBugIds.length} toggle={() => setExpanded(!expanded)} /><div className="acceptance-bug-list" hidden={!expanded}>{finalBugIds.length ? <RequirementBugPanelV5 filterMenuProps={bugFilterMenu} req={requirement} enabled controlsVisible={expanded} embeddedPreview={embeddedPreview} presentation="table" readOnly selectedBugIds={finalBugIds} /> : <span className="acceptance-muted">无遗留问题</span>}</div></section>
            <section><h3><NumberedTitle title="6. 环境确认记录" /></h3><div className="acceptance-checklist-table acceptance-environment-table overflow-x-auto"><table className="w-full min-w-[840px] text-left"><thead><tr>{['环境', '确认方式', '版本', '与测试环境差异', '验收范围', '结论', '确认人 / 时间'].map((label) => <th key={label}>{label}</th>)}</tr></thead><tbody>{[
                { label: '测试', value: null },
                ...(report.preReleaseContent ? [{ label: '预发', value: report.preReleaseContent }] : []),
                { label: '生产', value: report.productionContent ?? content },
            ].map(({ label, value }) => <tr key={label}><td>{label}</td><td>{value ? '增量确认' : '完整主验收'}</td><td>{value?.versionLabel ?? testContent.basicInfo.acceptanceEnvironment}</td><td>{label === '测试' ? '—' : value?.diffFromTest ? '有差异' : '无差异'}</td><td>{value ? `${Object.values(value.scopeResults ?? {}).filter((item) => item.passed).length} / ${scopeCount} 项通过` : '完整主验收'}</td><td>{(value?.conclusion ?? testContent.conclusion) === 'conditional_passed' ? '条件通过' : '通过'}</td><td>{label === '测试' ? `${testContent.basicInfo.acceptor ?? '—'} / ${testContent.basicInfo.acceptanceDate ?? '—'}` : label === '预发' ? `${report.preReleaseSubmittedBy ?? '—'} / ${report.preReleaseSubmittedAt?.slice(0, 10) ?? '—'}` : `${report.submittedBy ?? '—'} / ${report.lastSubmittedAt?.slice(0, 10) ?? '—'}`}</td></tr>)}</tbody></table></div></section>
        </div></section>;
}

const scopeChoices = [{ value: 'passed', label: '通过' }, { value: 'failed', label: '未通过', selectedIcon: IconX }] as const;
const differenceChoices = [{ value: 'same', label: '无差异' }, { value: 'different', label: '有差异' }] as const;
function scopeIssue(result?: EnvironmentAcceptanceContent['scopeResults'][string]) {
    if (!result) return '请选择核对结果';
    if (!result.passed && !result.remark?.trim()) return '请填写未通过原因';
}

function EnvironmentAcceptanceWorkspace({ requirement, workItem, report, embeddedPreview = false, onSubmitted, draftRef }: WorkspaceProps & { report: AcceptanceReport }) {
    const saveMutation = useSaveAcceptanceReportMutation(workItem.id);
    const readOnly = !report.canEdit || workItem.status === 'completed';
    const preRelease = report.environment === 'pre_release';
    const initial = useMemo(() => environmentContentWithDefaultDifference(report.content as unknown as EnvironmentAcceptanceContent), [report.content]);
    const [content, setContent] = useState(initial);
    const [baseline, setBaseline] = useState(initial);
    const [version, setVersion] = useState(report.version);
    const [openBugs, setOpenBugs] = useState<BugListItem[]>([]);
    const initialIds = report.submissionCount || initial.bugSelectionExplicit ? initial.bugIds ?? [] : undefined;
    const [linkedBugIds, setLinkedBugIds] = useState<string[] | undefined>(initialIds);
    const [bugsEdited, setBugsEdited] = useState(false);
    const [expanded, setExpanded] = useState(true);
    const [validating, setValidating] = useState(false);
    const [busy, setBusy] = useState(false);
    const saving = useRef(false);
    const root = useRef<HTMLElement>(null);
    const differenceEditor = useRef<InlineRichTextFieldHandle>(null);
    const differenceHtml = useRef(initial.differenceHtml ?? '');
    const [editorDirty, setEditorDirty] = useState(false);
    const dirty = !readOnly && (editorDirty || bugsEdited || JSON.stringify(content) !== JSON.stringify(baseline));
    const lastInitial = useRef(initial);
    useEffect(() => {
        if (lastInitial.current === initial || report.version < version || busy || dirty) return;
        lastInitial.current = initial;
        setContent(initial);
        setBaseline(initial);
        setVersion(report.version);
        differenceHtml.current = initial.differenceHtml ?? '';
        setLinkedBugIds(initialIds);
        setBugsEdited(false);
    }, [initial, report.version, version, busy, dirty, initialIds]);

    const groups = report.testContent ? [
        { title: '核心流程', ...nonBlankScopeTable(report.testContent.scope.coreFlow) },
        { title: '关键数据指标', ...nonBlankScopeTable(report.testContent.scope.keyMetrics) },
    ].filter((group) => group.rows.length) : [];
    const rows = groups.flatMap((group) => group.rows);
    const pending = rows.filter((row) => scopeIssue(content.scopeResults?.[row.id]));
    const ids = linkedBugIds ?? openBugs.map((bug) => bug.id);
    const patch = (fields: Partial<EnvironmentAcceptanceContent>) => setContent((current) => ({ ...current, ...fields }));
    const setRow = (id: string, fields: Partial<EnvironmentAcceptanceContent['scopeResults'][string]>) => {
        setContent((current) => ({ ...current, scopeResults: { ...current.scopeResults, [id]: {
            ...(current.scopeResults?.[id] ?? { passed: false, remark: '' }), ...fields,
        } } }));
    };
    const lastJump = useRef<string>();
    function jumpToPending() {
        const previous = rows.findIndex((row) => row.id === lastJump.current);
        const target = rows.slice(previous + 1).find((row) => scopeIssue(content.scopeResults?.[row.id])) ?? pending[0];
        if (!target) return;
        lastJump.current = target.id;
        const row = Array.from(root.current?.querySelectorAll<HTMLElement>('[data-checklist-item]') ?? []).find((el) => el.dataset.checklistItem === target.id);
        row?.scrollIntoView?.({ block: 'center' });
        row?.querySelector<HTMLElement>(content.scopeResults?.[target.id] ? '[contenteditable="true"]' : 'input[type="radio"]')?.focus({ preventScroll: true });
    }
    const differenceError = preRelease && validatePreReleaseDifference(content);
    const save = async (submit: boolean) => {
        if (readOnly || saving.current) return false;
        saving.current = true;
        setBusy(true);
        try {
            if (differenceEditor.current && !await differenceEditor.current.save()) return false;
            const payload = { ...content, differenceHtml: differenceHtml.current, bugIds: ids };
            if (!submit && bugsEdited) payload.bugSelectionExplicit = true;
            if (submit) delete payload.bugSelectionExplicit;
            if (submit && (!payload.versionLabel?.trim() || !rows.length || pending.length || !payload.conclusion || (preRelease && validatePreReleaseDifference(payload)))) {
                setValidating(true);
                focusFirstError(root.current);
                return false;
            }
            const saved = await saveMutation.mutateAsync({ content: payload, expectedVersion: version, submit });
            const next = environmentContentWithDefaultDifference(saved.content as unknown as EnvironmentAcceptanceContent);
            setContent(next);
            setBaseline(next);
            setVersion(saved.version);
            differenceHtml.current = next.differenceHtml ?? '';
            setBugsEdited(false);
            setEditorDirty(false);
            setValidating(false);
            showNotification({ type: 'success', message: submit ? '验收结论已提交' : '草稿已保存' });
            if (submit) onSubmitted?.();
            return true;
        } catch {
            return false;
        } finally {
            saving.current = false;
            setBusy(false);
        }
    };
    useImperativeHandle(draftRef, () => ({ dirty, busy, saveDraft: () => save(false) }));
    const versionError = validating && !content.versionLabel?.trim();
    return <section ref={root} className="acceptance-report-workspace acceptance-document" aria-busy={busy}>
        <div className="acceptance-document-body" ref={(el) => { if (el) el.inert = busy; }}>
            <header><h2 className="m-0 font-semibold">{preRelease ? '预发验收' : '生产验收'}</h2>
                <p className="acceptance-stage-caption">{report.canCompleteWithoutReport ? '测试验收节点已随研发流程跳过，可在任务列表直接完成生产验收。' : readOnly ? (!report.testContent ? '请先提交测试环境验收报告' : '当前验收记录仅可查看。') :
                    preRelease ? '提交后，本次预发确认记录将纳入合并验收报告。' : '提交后将在文档区生成合并验收报告。'}</p>
            </header>
            <section><h3><NumberedTitle title="1. 验收环境" /></h3>
                <div className="acceptance-environment-fields">
                    <div data-invalid={versionError || undefined}><label>{fieldLabel('验收环境', !readOnly)}
                        {readOnly ? <span>{content.versionLabel || '—'}</span> : <input aria-label="验收环境" aria-required="true" value={content.versionLabel ?? ''} placeholder="请填写验收环境和App版本号" aria-invalid={Boolean(versionError)} onChange={(e) => patch({ versionLabel: e.target.value })} />}
                    </label><FieldError message={versionError ? '请填写验收环境和版本号' : undefined} /></div>
                    {preRelease && <div><span>{fieldLabel('与测试环境是否有差异', !readOnly)}</span>{readOnly ? <span>{content.diffFromTest ? '有差异' : '无差异'}</span> :
                        <ResultChoices label="与测试环境是否有差异" choices={differenceChoices} value={content.diffFromTest ? 'different' : 'same'} onChange={(v) => patch({ diffFromTest: v === 'different' })} />}</div>}
                </div>
                {preRelease && <div hidden={!content.diffFromTest} className="acceptance-difference-block">
                    <h4>{fieldLabel('与测试环境的差异说明', !readOnly)}</h4>
                    <div className="acceptance-result-field" data-invalid={(validating && Boolean(differenceError)) || undefined}>
                        <InlineRichTextField ref={differenceEditor} ownerId={workItem.id} projectId={requirement.projectId} minHeight={76}
                            readOnly={readOnly} value={content.differenceHtml ?? ''} placeholder="填写与测试环境的差异说明" emptyLabel="暂无差异说明" ariaLabel="编辑差异说明"
                            savedMessage="已写入表单" onDraftDirtyChange={setEditorDirty} persist={async (html) => { differenceHtml.current = html; patch({ differenceHtml: html }); }}
                            renderFooter={(draft) => <FieldError message={validating && differenceError && isRichTextBlank(draft) ? differenceError : undefined} />} />
                        <div className="acceptance-preview-error"><FieldError message={validating && differenceError || undefined} /></div>
                    </div>
                </div>}
            </section>
            <section><h3><NumberedTitle title="2. 验收范围验证" /></h3>
                {rows.length ? <div className="acceptance-checklist-table acceptance-environment-table overflow-x-auto"><table className="w-full min-w-[840px] table-fixed text-left">
                    <colgroup>{[14, 40, 21, 25].map((w) => <col key={w} style={{ width: w + '%' }} />)}</colgroup>
                    <thead><tr>{['分类', '验收项', '是否通过', '备注'].map((title) => <th key={title}>{fieldLabel(title, !readOnly && title === '是否通过')}</th>)}</tr></thead>
                    {groups.map((group) => <tbody key={group.title}>{group.rows.map((row, index) => {
                        const result = content.scopeResults?.[row.id];
                        const error = validating ? scopeIssue(result) : undefined;
                        const choice = !result ? undefined : result.passed ? 'passed' : 'failed';
                        return <tr key={row.id} data-checklist-item={row.id}>
                            {index === 0 && <th scope="rowgroup" rowSpan={group.rows.length}>{group.title}</th>}
                            <td>{group.columns.map((col) => row.cells[col.id]?.value).filter(Boolean).join(' · ')}</td>
                            <td data-invalid={(!result && error) ? true : undefined}>{readOnly ?
                                <span className={result?.passed ? 'acceptance-result-passed' : 'acceptance-result-static'}>{result?.passed ? <IconCheck size={14} /> : result ? <IconX size={14} /> : null}{result ? result.passed ? '通过' : '未通过' : '—'}</span> :
                                <ResultChoices label={group.title + '第' + (index + 1) + '项结果'} choices={scopeChoices} value={choice} onChange={(v) => setRow(row.id, { passed: v === 'passed' })} />}
                                {!result && <FieldError message={error} />}</td>
                            <td className="acceptance-environment-remark" data-invalid={(result && error) ? true : undefined}>
                                {!readOnly && result?.passed === false && <div className="px-3 pt-2 text-xs"><RequiredFieldLabel>未通过原因</RequiredFieldLabel></div>}
                                <ChecklistRemarkEditor required={!readOnly && result?.passed === false} readOnly={readOnly} value={result?.remark ?? ''} onChange={(remark) => setRow(row.id, { remark })} />
                                {result && <FieldError message={error} />}</td>
                        </tr>;
                    })}</tbody>)}
                </table></div> : <div tabIndex={-1} data-invalid={validating || undefined}><EmptyState variant="compact" label="测试报告暂无验收范围" /></div>}
            </section>
            <section className="acceptance-conclusion flex flex-col"><h3><NumberedTitle title="3. 验收结论" required={!readOnly} /></h3>
                <div className="acceptance-validation-block" data-invalid={(validating && !content.conclusion) || undefined}>{readOnly ? <strong>{conclusionChoices.find((c) => c.value === content.conclusion)?.label ?? '—'}</strong> :
                    <ResultChoices label="验收结论" choices={conclusionChoices} value={content.conclusion} onChange={(v) => { patch({ conclusion: v }); setExpanded(v === 'conditional_passed'); }} />}
                    <FieldError message={validating && !content.conclusion ? '请选择验收结论' : undefined} /></div>
                <div><BugDisclosure expanded={expanded} count={ids.length} toggle={() => setExpanded(!expanded)} />
                    <div className="acceptance-bug-list" hidden={!expanded}><RequirementBugPanelV5 req={requirement} enabled controlsVisible={expanded} embeddedPreview={embeddedPreview} presentation="table" filterMenuProps={bugFilterMenu}
                        readOnly={readOnly} allowDelete={!readOnly} selectedBugIds={linkedBugIds} onBugsChange={setOpenBugs}
                        onRemoveSelectedBug={(id) => { setBugsEdited(true); setLinkedBugIds(ids.filter((bugId) => bugId !== id)); }}
                        onCreatedBug={(id) => { setBugsEdited(true); setLinkedBugIds([...new Set([...ids, id])]); }} /></div>
                </div>
            </section>
        </div>
        {!readOnly && <ReportFooter busy={busy} dirty={dirty} version={version} total={rows.length} pending={pending.length} onNext={jumpToPending} save={save} />}
    </section>;
}
