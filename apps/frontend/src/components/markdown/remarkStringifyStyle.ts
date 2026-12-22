import { remarkStringifyOptionsCtx } from '@milkdown/core';
import type { Ctx } from '@milkdown/ctx';

/**
 * 让编辑器保存时尽量保留作者原本的 Markdown 书写风格。
 *
 * Milkdown 保存走 remark-stringify，默认风格与常见手写风格不一致：改一个标题也会
 * 把全文的列表标记、分隔线、软换行统统重写一遍（实测改 2 个字符 → 45 删 31 增），
 * 内容没丢，但作者会以为自己误改了全文，文档进版本库后 diff 也全是噪音。
 *
 * 这里只对齐「写法」，不碰任何语义。
 */

export function applyRemarkStringifyStyle(ctx: Ctx) {
    ctx.update(remarkStringifyOptionsCtx, (prev) => ({
        ...prev,
        // 无序列表用 `-`，默认是 `*`
        bullet: '-' as const,
        // 分隔线用 `---`，默认是 `***`
        rule: '-' as const,
        // 围栏代码块保持 ```，避免退化成缩进代码块
        fences: true,
        // handlers 必须在默认值上 merge —— Milkdown 自己定制了 text/strong/emphasis，
        // 整个覆盖会把那些定制一起丢掉
        handlers: {
            ...prev.handlers,
            // 软换行输出行尾双空格，默认是行尾反斜杠
            break: () => '  \n',
        },
    }));
}
