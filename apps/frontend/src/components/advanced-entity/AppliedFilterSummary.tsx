import { getBusinessFilterPresentation } from './businessFilterPresentation';
import { Fragment, useEffect, useId, useRef, useState } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { IconTrash, IconX } from '@/ui/icons';
import type { EntityFieldDef, FilterCondition, FilterGroup, SelectOption } from './advancedEntityTypes';
import { countFilterConditions } from './advancedEntityModel';
import { describeFilter, getFilterConditionPresentation } from './filterPresentation';
import { renderFieldIcon, renderValueLabel } from './FilterValuePresentation';
import './AdvancedFilterPopover.css';

type SummaryProps = {
    value?: FilterGroup;
    fields: EntityFieldDef[];
    onEdit: (path: number[], trigger: HTMLButtonElement) => void;
    onClear?: () => void;
    onRemove?: (path: number[]) => void;
    loadFieldOptions?: (key: string, keyword?: string) => Promise<SelectOption[]>;
};

export function AppliedFilterSummary({ value, fields: sourceFields, onEdit, onClear, onRemove, loadFieldOptions }: SummaryProps) {
    const fields = useFilterPresentationFields(value, sourceFields, loadFieldOptions);
    const [expanded, setExpanded] = useState(false);
    const contentId = useId();
    const triggerRef = useRef<HTMLButtonElement>(null);
    const editing = useRef(false);
    const count = countFilterConditions(value);
    useEffect(() => { if (!count) setExpanded(false); }, [count]);
    if (!count || !value) return null;
    const items = value.children.map((node, index) => ({ node, path: [index] }))
        .filter(({ node }) => node.type === 'condition' || countFilterConditions(node) > 0);
    const hasHiddenConditions = items.length > 4 || items.some(({ node }) => node.type === 'group');
    const editFromPreview: SummaryProps['onEdit'] = (path) => {
        editing.current = true;
        setExpanded(false);
        if (triggerRef.current) onEdit(path, triggerRef.current);
    };
    return <div className="applied-filter-summary" role="group" aria-label="已应用筛选条件">
        <div className="applied-filter-summary-bar">
            <span className="applied-filter-label">已筛选</span>
            <div className="applied-filter-preview">
                {items.slice(0, 4).map(({ node, path }, index) => <div className="applied-filter-preview-item" key={path.join('.')}>
                    {index > 0 && <span className="applied-filter-label">{value.logic === 'or' ? '或' : '且'}</span>}
                    <SummaryNode node={node} path={path} fields={fields} onEdit={onEdit} onRemove={onRemove} expanded={false} />
                </div>)}
            </div>
            {hasHiddenConditions && <Popover.Root open={expanded} onOpenChange={(next) => { editing.current = false; setExpanded(next); }}>
                <Popover.Trigger asChild>
                    <button ref={triggerRef} type="button" className="applied-filter-more" aria-controls={contentId}>
                        {`展开全部（${count}条条件）`}
                    </button>
                </Popover.Trigger>
                <Popover.Portal>
                    <Popover.Content className="applied-filter-popup" side="bottom" align="end" sideOffset={6} collisionPadding={16}
                        aria-label="已应用筛选详情" onCloseAutoFocus={(event) => { if (editing.current) event.preventDefault(); }}>
                        <div className="applied-filter-popup-heading">
                            <span>已筛选 · {count}条条件</span>
                            <Popover.Close asChild><button type="button" className="applied-filter-more" aria-label="关闭筛选摘要">
                                <IconX size={14} stroke={1.5} aria-hidden />
                            </button></Popover.Close>
                        </div>
                        <div id={contentId} className="applied-filter-expanded" role="region" aria-label="全部已应用条件" tabIndex={0}>
                            <SummaryNode node={value} path={[]} fields={fields} onEdit={editFromPreview} onRemove={onRemove} expanded />
                        </div>
                    </Popover.Content>
                </Popover.Portal>
            </Popover.Root>}
            {onClear && <button type="button" className="applied-filter-more applied-filter-clear"
                aria-label="清空筛选条件" title="清空筛选条件" onClick={onClear}>
                <IconTrash size={14} stroke={1.5} aria-hidden />
            </button>}
        </div>
    </div>;
}

function SummaryNode({ node, path, fields, onEdit, onRemove, expanded }: Omit<SummaryProps, 'value'> & {
    node: FilterGroup | FilterCondition; path: number[]; expanded: boolean;
}) {
    if (node.type === 'condition') return <SummaryCondition key={JSON.stringify(node)} node={node} path={path}
        fields={fields} onEdit={onEdit} onRemove={onRemove} expanded={expanded} />;
    const count = countFilterConditions(node);
    if (!count) return null;
    const label = `${node.logic === 'and' ? '全部' : '任一'}满足 · ${count}条条件`;
    if (!expanded) {
        const names = [...new Set(node.children.map((child) => child.type === 'condition'
            ? fields.find((field) => field.key === child.field)?.label ?? child.field : '条件组'))].join(' / ');
        return <button type="button" className="applied-filter-chip applied-filter-group-chip" title={describeFilter(node, fields)} data-summary-path={path.join('.')}
            aria-label={`编辑条件组：${label}`} onClick={(event) => onEdit(path, event.currentTarget)}>
            <span>{label}：{names}</span>
        </button>;
    }
    return <div className="applied-filter-tree" role="group" aria-label={label}>
        <div className="filter-logic-lane">
            <span className="filter-logic-bracket" aria-hidden />
            <span className="filter-logic-toggle applied-filter-logic" title={label}>{node.logic === 'and' ? '且' : '或'}</span>
        </div>
        <div className="applied-filter-tree-children">
            {path.length > 0 && <button type="button" className="applied-filter-more applied-filter-group-title" data-summary-path={path.join('.')}
                onClick={(event) => onEdit(path, event.currentTarget)} aria-label={`编辑条件组：${label}`}>{label}</button>}
            {node.children.map((child, index) => <SummaryNode key={index} node={child} path={[...path, index]}
                fields={fields} onEdit={onEdit} onRemove={onRemove} expanded />)}
        </div>
    </div>;
}

function SummaryCondition({ node, path, fields, onEdit, onRemove, expanded }: Omit<SummaryProps, 'value'> & {
    node: FilterCondition; path: number[]; expanded: boolean;
}) {
    const [showValues, setShowValues] = useState(false);
    const valuesId = useId();
    const { field, label, operator, values } = getFilterConditionPresentation(node, fields);
    const multi = Array.isArray(node.value) && node.op !== 'between';
    const visibleValues = expanded || showValues || !multi ? values : values.slice(0, 2);
    return <div className="applied-filter-condition" data-values-expanded={showValues || expanded}>
        <button type="button" className="applied-filter-chip" title={describeFilter(node, fields)} data-summary-path={path.join('.')}
            aria-label={`编辑筛选：${describeFilter(node, fields)}`} onClick={(event) => onEdit(path, event.currentTarget)}>
            {field && renderFieldIcon(field)}
            <span className="applied-filter-field">{label}</span>
            {operator && <span className="applied-filter-label">{operator}</span>}
            <span className="applied-filter-values" id={valuesId}>
                {visibleValues.map((item, index) => <Fragment key={`${item.value}-${index}`}>
                    {node.op === 'between' && index > 0 && <span className="applied-filter-label">至</span>}
                    {multi || field?.renderFilterOption || field?.type === 'user' || getBusinessFilterPresentation(item, field).unavailable
                        ? renderValueLabel(item, field, true)
                        : <span className="applied-filter-text">{item.label}</span>}
                </Fragment>)}
            </span>
        </button>
        {onRemove && <button type="button" className="applied-filter-more applied-filter-remove" aria-label={`移除${label}筛选`} onClick={() => onRemove(path)}><IconX size={13} stroke={1.5} aria-hidden /></button>}
        {!expanded && multi && values.length > 2 && <button type="button" className="applied-filter-more applied-filter-values-toggle"
            aria-label={`${showValues ? '收起' : '展开'}${label}的多选值`} aria-expanded={showValues} aria-controls={valuesId}
            onClick={() => setShowValues((current) => !current)}>{showValues ? '收起值' : `+${values.length - 2}个值`}</button>}
    </div>;
}

/** Resolve only fields used by the summary, through the same cached loader as the editor.
 * Display options never rewrite predicates or their persisted dictionaries.
 */
function useFilterPresentationFields(value: FilterGroup | undefined, fields: EntityFieldDef[], load?: SummaryProps['loadFieldOptions']) {
    const [resolved, setResolved] = useState<{ source: EntityFieldDef[]; options: Map<string, SelectOption[]> }>();
    const keys = new Set<string>();
    const visit = (node: FilterGroup | FilterCondition) => {
        if (node.type === 'group') node.children.forEach(visit);
        else keys.add(node.field);
    };
    if (value) visit(value);
    const keyList = JSON.stringify([...keys].sort());
    useEffect(() => {
        if (!load) return;
        let current = true;
        const needed = (JSON.parse(keyList) as string[]).filter(key => fields.some(field => field.key === key && field.optionsLoadable));
        void Promise.all(needed.map(async key => {
            try { return [key, await load(key)] as const; }
            catch { return [key, [] as SelectOption[]] as const; }
        })).then(entries => { if (current) setResolved({ source: fields, options: new Map(entries) }); });
        return () => { current = false; };
    }, [keyList, fields, load]);
    return resolved?.source === fields ? fields.map(field => {
        const options = resolved.options.get(field.key);
        return options?.length ? { ...field, options } : field;
    }) : fields;
}
