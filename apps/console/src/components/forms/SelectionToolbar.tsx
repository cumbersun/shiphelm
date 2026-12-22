import { IconPilcrow, IconH1, IconH2, IconH3, IconList, IconListNumbers, IconListCheck } from '@/components/ui/icons';
import { useCallback } from 'react';
import { useEditorState } from '@tiptap/react';
import { BubbleMenu } from '@tiptap/react/menus';
import type { Editor } from '@tiptap/core';
import { Button } from '@/components/ui/button';
import { Select } from '@/components/ui/select';
import { IconBold, IconItalic, IconStrikethrough, IconCode, IconLink, IconQuote } from '@/components/ui/icons';
const options = { placement: 'top' as const, offset: 8, shift: { padding: 12 } };
export function SelectionToolbar({ editor, onLink }: { editor: Editor; onLink: () => void }) {
    const state = useEditorState({ editor, selector: ({ editor }) => ({
        bold: editor.isActive('bold'), italic: editor.isActive('italic'), strike: editor.isActive('strike'), code: editor.isActive('code'),
        link: editor.isActive('link'), blockquote: editor.isActive('blockquote'),
        list: editor.isActive('taskList') ? 'task' : editor.isActive('orderedList') ? 'ordered' : editor.isActive('bulletList') ? 'bullet' : 'none',
        heading: [1, 2, 3].find(level => editor.isActive('heading', { level })) ?? 0,
    }) });
    const shouldShow = useCallback(({ editor }: { editor: Editor }) => {
        const { selection, doc } = editor.state;
        return editor.isEditable && editor.isFocused && !selection.empty && selection.constructor.name !== 'CellSelection'
            && !editor.isActive('codeBlock') && !!doc.textBetween(selection.from, selection.to).trim();
    }, []);
    const controls = [
        { key: 'bold', label: '加粗', icon: IconBold, run: () => editor.chain().focus().toggleBold().run() },
        { key: 'italic', label: '斜体', icon: IconItalic, run: () => editor.chain().focus().toggleItalic().run() },
        { key: 'strike', label: '删除线', icon: IconStrikethrough, run: () => editor.chain().focus().toggleStrike().run() },
        { key: 'code', label: '行内代码', icon: IconCode, run: () => editor.chain().focus().toggleCode().run() },
        { key: 'blockquote', label: '引用', icon: IconQuote, run: () => editor.chain().focus().toggleBlockquote().run() },
        { key: 'link', label: '编辑链接', icon: IconLink, run: onLink },
    ] as const;
    return <BubbleMenu editor={editor} options={options} shouldShow={shouldShow} updateDelay={0}>
        <div role="toolbar" aria-label="选中文字格式" className="markdown-selection-toolbar" onMouseDown={event => event.preventDefault()}>
            <Select aria-label="文字样式" value={String(state.heading)} options={[{value:'0',label:'正文',icon:IconPilcrow},{value:'1',label:'标题 1',icon:IconH1},{value:'2',label:'标题 2',icon:IconH2},{value:'3',label:'标题 3',icon:IconH3}]} onValueChange={value => value === '0' ? editor.chain().focus().setParagraph().run() : editor.chain().focus().setHeading({ level: Number(value) as 1 | 2 | 3 }).run()} />
            <Select aria-label="列表样式" value={state.list} options={[{value:'none',label:'列表',icon:IconList},{value:'bullet',label:'无序列表',icon:IconList},{value:'ordered',label:'有序列表',icon:IconListNumbers},{value:'task',label:'待办列表',icon:IconListCheck}]} onValueChange={value => {
                const chain = editor.chain().focus();
                if (value === 'bullet') chain.toggleBulletList().run();
                else if (value === 'ordered') chain.toggleOrderedList().run();
                else if (value === 'task') chain.toggleTaskList().run();
                else if (state.list === 'bullet') chain.toggleBulletList().run();
                else if (state.list === 'ordered') chain.toggleOrderedList().run();
                else if (state.list === 'task') chain.toggleTaskList().run();
            }} />
            {controls.map(control => <Button key={control.key} variant={state[control.key] ? 'secondary' : 'subtle'} size="icon" aria-label={control.label} title={control.label} aria-pressed={state[control.key]} disabled={state.code && !['code','blockquote'].includes(control.key)} onClick={control.run}><control.icon aria-hidden="true" /></Button>)}
        </div>
    </BubbleMenu>;
}
