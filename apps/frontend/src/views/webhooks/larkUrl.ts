/**
 * 认出 Lark / 飞书群机器人地址。
 *
 * 只用来在用户粘贴地址的当下**给一句提示**——真正决定按什么格式推送的是后端
 * （internal/pkg/webhook.IsLarkBotURL）。两边规则保持一致，但以后端为准：
 * 创建完成后列表行显示的格式是服务端返回的真值，若两者不一致，以行上那个为准。
 *
 * 只认官方两个域名下的自定义机器人路径。认不出就当原始 JSON——
 * 猜错格式的代价是消息发不出去，所以宁可不认。
 */
export function isLarkBotUrl(raw: string): boolean {
    let parsed: URL;
    try {
        parsed = new URL(raw.trim());
    } catch {
        return false;
    }
    const host = parsed.hostname.toLowerCase();
    if (host !== 'open.larksuite.com' && host !== 'open.feishu.cn') return false;
    return parsed.pathname.includes('/open-apis/bot/v2/hook/');
}
