import { type ComponentType, type RefObject } from 'react';
import { EditorTip } from './EditorTip';
import type { Editor } from '@tiptap/core';
import {
    IconArrowsJoin2, IconArrowsSplit2, IconColumnInsertLeft, IconColumnInsertRight, IconColumnRemove, IconLayoutNavbar,
    IconRowInsertBottom, IconRowInsertTop, IconRowRemove, IconTrash, type IconProps,
} from '@/ui/icons';

type Action = { label: string; disabledHint?: string; icon: ComponentType<IconProps>; run: (editor: Editor) => boolean; enabled?: (editor: Editor) => boolean; pressed?: boolean; danger?: boolean };

/** 光标所在表格的外层容器（含横向滚动的 tableWrapper）。 */
function activeTable(editor: Editor): HTMLElement | null {
    try {
        const { node } = editor.view.domAtPos(editor.state.selection.from);
        const element = node instanceof Element ? node : node.parentElement;
        return element?.closest<HTMLElement>('.tableWrapper') ?? element?.closest<HTMLElement>('table') ?? null;
    } catch {
        return null;
    }
}

/** 表格浮动操作条：贴在当前表格上方，按 行 / 列 / 单元格 / 删除 分组的图标按钮。 */
export function TableToolbar({ editor, root, disabled }: { editor: Editor; root: RefObject<HTMLDivElement | null>; disabled: boolean }) {
    const table = activeTable(editor);
    const bounds = root.current?.getBoundingClientRect();
    if (!table || !bounds) return null;
    const rect = table.getBoundingClientRect();
    const headerOn = Boolean(table.querySelector('tr:first-child > th'));
    const groups: Action[][] = [
        [
            { label: '在上方插入行', icon: IconRowInsertTop, run: e => e.chain().focus().addRowBefore().run() },
            { label: '在下方插入行', icon: IconRowInsertBottom, run: e => e.chain().focus().addRowAfter().run() },
            { label: '删除行', icon: IconRowRemove, run: e => e.chain().focus().deleteRow().run() },
        ],
        [
            { label: '在左侧插入列', icon: IconColumnInsertLeft, run: e => e.chain().focus().addColumnBefore().run() },
            { label: '在右侧插入列', icon: IconColumnInsertRight, run: e => e.chain().focus().addColumnAfter().run() },
            { label: '删除列', icon: IconColumnRemove, run: e => e.chain().focus().deleteColumn().run() },
        ],
        [
            { label: headerOn ? '取消表头行' : '设为表头行', icon: IconLayoutNavbar, run: e => e.chain().focus().toggleHeaderRow().run(), pressed: headerOn },
            { label: '合并单元格', disabledHint: '合并单元格（先拖选多个单元格）', icon: IconArrowsJoin2, run: e => e.chain().focus().mergeCells().run(), enabled: e => e.can().mergeCells() },
            { label: '拆分单元格', disabledHint: '拆分单元格（仅对已合并的单元格可用）', icon: IconArrowsSplit2, run: e => e.chain().focus().splitCell().run(), enabled: e => e.can().splitCell() },
        ],
        [{ label: '删除表格', icon: IconTrash, run: e => e.chain().focus().deleteTable().run(), danger: true }],
    ];
    // 默认浮在表格上方 4px；上方空间不足（贴近编辑器顶部）时改放到表格下方。
    const above = rect.top - bounds.top - 40;
    const top = above >= 0 ? above : rect.bottom - bounds.top + 4;
    return <div className="crte-table-toolbar" role="toolbar" aria-label="表格操作" style={{ top, left: Math.max(4, rect.left - bounds.left) }}>
        {groups.map((group, index) => <div key={index} className="crte-table-toolbar-group" role="group">
            {group.map(action => {
                const Icon = action.icon;
                const unavailable = disabled || (action.enabled ? !action.enabled(editor) : false);
                return <EditorTip key={action.label} label={unavailable && action.disabledHint ? action.disabledHint : action.label}>
                    <button type="button" aria-label={action.label}
                        aria-pressed={action.pressed === undefined ? undefined : action.pressed} data-danger={action.danger || undefined}
                        disabled={unavailable}
                        onMouseDown={event => event.preventDefault()} onClick={() => action.run(editor)}>
                        <Icon size={16} stroke={1.6} aria-hidden />
                    </button>
                </EditorTip>;
            })}
        </div>)}
    </div>;
}
