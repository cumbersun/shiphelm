/**
 * T12：在需求列表/工作台的"半屏预览抽屉"里点 Abee 回答中的需求链接时，保持当前窗口形态。
 *
 * 现象（Jory 2026-08-14 反馈）：从需求列表点开一条需求是"略大于半屏"的抽屉；此时再点
 * Abee 回答里返回的另一条需求链接，期望是抽屉原地换成新需求，实际却变成了满屏详情页。
 *
 * 根因：需求详情有两套展示机制——列表页的抽屉靠**当前 URL 上的 `previewRequirementId`
 * 参数**驱动（pathname 不变），而 `resolveAgentRoute` 给 Abee 的一律是
 * `/project-space/requirements/<id>` 这个**独立全屏路由**。react-router 一换 pathname，
 * 列表页连同抽屉一起被卸载，改挂全屏页，窗口形态就变了。
 * （Bug 详情没这个毛病：Bug 列表本身就用 `/project-space/bugs/:id` 路径参数，
 * 和 Abee 生成的 URL 恰好同一套。）
 *
 * 判定为什么用"URL 上有没有这个参数"而不是判断 pathname：抽屉开着时这个参数一定在 URL 上，
 * 没开就一定不在，正好等价于"用户现在是不是正看着半屏窗口"——也正是"窗口形态不能变"的语义。
 * 附带好处是**天然向后兼容**：抽屉深链是 V5 重构带来的（目前只在 test 分支上，master 上
 * 那版列表页用的是组件内 state、URL 里永远没有这个参数），在 master 上这里必然走原路返回，
 * 行为与改动前完全一致，不需要 import 任何 V5 专属文件。
 *
 * T111（2026-08-26）追记：resolveAgentRoute.ts 已改为直接输出 `/project-space/requirements-v2`
 * 抽屉路由（而非本文件原先吐槽的独立全屏路由 `/project-space/requirements/<id>`），
 * pathname 与列表页本身一致，react-router 换 query 不会再卸载组件——这个函数原本要解决的
 * "pathname 突变导致抽屉变满屏"场景已不会由 resolveAgentRoute 触发，下面的正则也就不再命中，
 * 单纯 no-op 直通。保留而不删除，是留给 Abee 消息正文里可能出现的旧式自由文本链接
 * （resolveAgentMarkdownInternalHref 那条不同的白名单路径，不经过这里）之外的防御性兜底；
 * 如果未来 resolveAgentRoute 的输出路径形态又变了，这里要跟着重新核对。
 */

/** V5 需求预览抽屉的深链参数名（与 requirement-lifecycle/requirementDetailPreview.ts 一致）。 */
const PREVIEW_REQUIREMENT_ID_PARAM = 'previewRequirementId';

/** 只认"不带 query 的纯需求详情路径"；带 agentTab 等参数的另有语义，交回原全屏逻辑。 */
const REQUIREMENT_DETAIL_PATH = /^\/project-space\/requirements\/([^/?#]+)$/;

/**
 * 把 `resolveAgentRoute` 给出的全屏路径，在"抽屉正开着"时改写成同 pathname 的换参跳转。
 * 其余情况原样返回。
 */
export function resolveRequirementNavigationTarget(
    resolvedPath: string,
    current: { pathname: string; search: string },
): string {
    const matched = REQUIREMENT_DETAIL_PATH.exec(resolvedPath);
    if (!matched) return resolvedPath;

    const params = new URLSearchParams(current.search);
    if (!params.get(PREVIEW_REQUIREMENT_ID_PARAM)?.trim()) return resolvedPath;

    let requirementId: string;
    try {
        requirementId = decodeURIComponent(matched[1]);
    } catch {
        requirementId = matched[1];
    }
    params.set(PREVIEW_REQUIREMENT_ID_PARAM, requirementId);
    return `${current.pathname}?${params.toString()}`;
}
