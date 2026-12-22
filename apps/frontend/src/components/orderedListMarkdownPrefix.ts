/**
 * 有序列表的 markdown 前缀。官方 @wangeditor/plugin-md 只认 `*` `-` `+` `>` `#`，
 * 没有数字规则，所以 `1. ` 手敲不会变列表——补这一种写法的判定。
 *
 * 只认 `1.`：列表编号由 WangEditor 按 list-item 在列表里的位置自动生成，敲 `2. `
 * 起头也只会显示成 1.，和用户预期对不上，不如让 `2.` 保持成普通文字。
 * `1)` 是 markdown 的另一种写法，官方不支持，这里也不做。
 *
 * 单独成文件是为了能在 node 里直接测：插件本体要 import @wangeditor/editor，
 * 那个包一加载就往 global.navigator 上写，在 node 环境直接抛错。
 */
const ORDERED_LIST_PREFIX = /^1\.$/;

export function isOrderedListPrefix(beforeText: string): boolean {
    return ORDERED_LIST_PREFIX.test(beforeText);
}
