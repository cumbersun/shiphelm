import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, render } from '@testing-library/react';
import { ConversationTurns } from './RunTimeline';
import type { Message } from './session';
vi.mock('@gate/gate-ui', () => ({ Tooltip: ({children}: {children: React.ReactNode}) => children, showNotification: vi.fn() }));
vi.mock('@/ui', () => ({ InlineLoading: () => <span /> }));
vi.mock('./api', () => ({ conversationAPI: {} }));
afterEach(cleanup);
const content = '按照😀 及 workflow\n生成文档';
const message: Message = { id: 'u', role: 'user', content, content_meta: { agent: {name:'Agent A'}, materials:[{id:'d',name:'文档 A'}], skills:[{id:'s',name:'检索'}, {id:'t',name:'审查'}], selection:{skill_ids:['s','t'],skill_mentions:[{skill_id:'s',offset:4},{skill_id:'t',offset:content.length}]} } };
function mount(row: Message) { return render(<ConversationTurns state={{messages:[row],runs:[],busy:false,text:'',status:''}} onCancel={() => {}}/>); }
test('persisted UTF-16 positions render inside message text without changing Agent/doc chips', () => {
    const persisted = JSON.parse(JSON.stringify(message));
    const {container,unmount} = mount(persisted);
    expect(container.querySelector('.cli-message-skill-content')?.textContent).toBe('按照😀检索 及 workflow\n生成文档审查');
    expect(container.querySelectorAll('.cli-message-inline-skill')).toHaveLength(2);
    expect(container.querySelectorAll('.cli-resource-chip--skill')).toHaveLength(0);
    expect(container.querySelector('.cli-resource-chip--agent')?.textContent).toBe('Agent AAgent');
    expect(container.querySelector('.cli-resource-chip--document')?.textContent).toBe('文档 A');
    unmount();
    expect(mount(persisted).container.querySelector('.cli-message-skill-content')?.textContent).toBe('按照😀检索 及 workflow\n生成文档审查');
});
test('zero offset and same-position skills retain selection order', () => {
    const {container}=mount({...message,content_meta:{...message.content_meta,selection:{skill_mentions:[{skill_id:'t',offset:0},{skill_id:'s',offset:0}]}}});
    expect(container.querySelector('.cli-message-skill-content')?.textContent).toBe('审查检索'+content);
});
test('invalid mentions preserve existing resource and markdown rendering', () => {
    const {container}=mount({...message,content_meta:{...message.content_meta,selection:{skill_mentions:[{skill_id:'missing',offset:0},{skill_id:'s',offset:-1},{skill_id:'t',offset:1000}]}}});
    expect(container.querySelector('.cli-message-skill-content')).toBeNull();
    expect(container.querySelectorAll('.cli-resource-chip--skill')).toHaveLength(2);
    expect(container.querySelector('.cli-markdown')?.textContent).toContain('按照😀');
});
