import {expect,it} from 'vitest'
import {renderToStaticMarkup} from 'react-dom/server'
import {Markdown} from '../reused/components/markdown/markdown'
it('migrated Markdown renders emphasis, lists, tables and code while model HTML remains inert',()=>{
 const html=renderToStaticMarkup(<Markdown content={'**简短**\n\n| 编号 | 标题 |\n| --- | --- |\n| BUG-1 | 测试 |\n\n- 列表\n\n```json\n{"ok":true}\n```\n\n<script>alert(1)</script>\n\n[危险](javascript:alert(1))\n\n![跟踪](https://outside.invalid/pixel)'}/> )
 expect(html).toContain('<strong>简短</strong>');expect(html).toContain('<table');expect(html).toContain('<li>列表</li>');expect(html).toContain('&quot;ok&quot;')
 expect(html).not.toContain('<script>');expect(html).not.toContain('href="javascript:');expect(html).not.toContain('<img');expect(html).toContain('[图片：跟踪]')
})
