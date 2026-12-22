/** ≥1000 友好显示成 "7.9k"，否则下取整原始数字。 */
export function formatTokens(n: number): string {
  const v = Math.floor(n)
  if (v >= 1000) return `${(v / 1000).toFixed(1)}k`
  return String(v)
}

/** cache 命中率（百分比整数）；input 为 0 时返回 0。 */
export function cacheRatePct(cacheRead: number, input: number): number {
  if (input <= 0) return 0
  return Math.round((cacheRead / input) * 100)
}
