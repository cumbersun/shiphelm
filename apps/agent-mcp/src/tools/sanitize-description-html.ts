/**
 * T16 事后加固：实测发现模型在拿不到真实 platform_url 时会编造一个看起来像真的图片
 * URL 写进 description 的 <img src>，渲染出来是裂图（prompt 层面"不许编造 URL"的
 * 约束挡不住，需要代码层兜底）。这里对 description 里的每个 <img> 按 src 域名白名单
 * 过滤，域名不在白名单的整个 <img> 标签直接剥除（不只是清空 src，避免留下空标签）。
 *
 * 白名单的**唯一**来源是 TRUSTED_MATERIAL_IMAGE_HOSTS 环境变量（每个环境各自下发本环境
 * 图床域名，即 ImageBed.PublicURLTemplate 对应的 host）。
 *
 * 2026-09-24（REQ-5209）：内置默认值已清空。此前这里硬编码着一个 test 环境的图床域名，
 * 于是「默认真相」错位成了 test——生产/预发的图床域名不在名单里，网页悬浮窗让 Abee 建
 * Bug 时，描述里的 <img> 会被整段剥掉，表现为"图没了"，而代码看起来一切正常。
 * 域名属于环境配置，按宪法⑤归配置中心，不该由代码内置。
 *
 * ⚠️ 清空默认值意味着**没配 env 的环境会剥掉所有图片**。这是有意的失败方式：宁可
 * 明显地不显示，也不要靠一个硬编码的他环境域名蒙混过关。agent-mcp 只读 env 不读 Nacos，
 * 因此三个环境都要在 Nimbus 的分组配置里配这一项，配错地方等于没配。
 *
 * 反向依赖（REQ-5209）：codrive.image.upload 产出的正是图床域名下的 URL。
 * 这份白名单漏配本环境图床域名时，模型用我们自己发的 URL 写 <img> 也会被剥掉——
 * 传图成功、Bug 里没图、全程不报错。两处必须是同一个域名。
 *
 * 放开域名 ≠ 取消白名单：白名单是 T16 事后加固，防的是模型拿不到真 URL 时编一个出来
 * 渲染成裂图。机制保留，只是把数据源从代码挪到配置。
 */

const DEFAULT_TRUSTED_IMAGE_HOSTS: readonly string[] = [];

const IMG_TAG_RE = /<img\b[^>]*>/gi;
const SRC_ATTR_RE = /\bsrc\s*=\s*(?:"([^"]*)"|'([^']*)')/i;

export function sanitizeDescriptionImages(html: string, extraTrustedHosts: string[] = []): string {
    if (!html || !html.includes('<img')) return html;
    const trustedHosts = new Set(
        [...DEFAULT_TRUSTED_IMAGE_HOSTS, ...extraTrustedHosts].map((host) => host.toLowerCase()),
    );
    return html.replace(IMG_TAG_RE, (tag) => {
        const match = tag.match(SRC_ATTR_RE);
        const src = match?.[1] ?? match?.[2];
        if (!src) return '';
        let hostname: string;
        try {
            hostname = new URL(src).hostname.toLowerCase();
        } catch {
            return '';
        }
        return trustedHosts.has(hostname) ? tag : '';
    });
}
