/**
 * 实体引用匹配：判断后端返回的这一行，是不是调用方要的那一个。
 *
 * 单独抽出来是因为"编号可以怎么写"这件事散落在三处判据里（requirement.context 的
 * 回参校验、bug.get 的回参校验、activity.save 的写结果契约），2026-09-02 已经踩过一次
 * 不同步：后端放开了纯数字，这三处还只认 REQ-<数字>，于是后端明明解析成功，
 * MCP 侧却把合法响应判成串号拒掉。判据只留一份就不会再漂。
 */

/**
 * 完整编号，如 REQ-2065 / BUG-101 / WI-123 / ART-88。
 * WI / ART 是 REQ-3774 子需求 A 新增的——工作项与产物此前只有 uuid，
 * 人在界面上看到的编号在 Agent 这一侧根本不存在，对不上号。
 */
// PRJ 是 2026-09-22 随 codrive.project.get 一起进来的：项目编号此前只在页面上存在，
// Agent 侧对不上号。它是**零填充**的（PRJ-0851），与其余几族不同，数字部分按数值比。
const FULL_NUMBER = /^(?:REQ|BUG|WI|ART|PRJ|MIS|FB)-\d+$/i;
/** 只给数字，如 "2065"——用户口语里最常见的写法。 */
const BARE_NUMBER = /^\d+$/;

/** 入参看起来是人类可读编号（含只给数字），而不是稳定 ID。 */
export function looksLikeEntityNumber(requested: string): boolean {
    const value = requested.trim();
    return FULL_NUMBER.test(value) || BARE_NUMBER.test(value);
}

/** 取 REQ-2065 / BUG-101 里的数字段。 */
function numberSuffix(entityNo: string): string {
    const value = entityNo.trim();
    const dash = value.lastIndexOf('-');
    return dash >= 0 ? value.slice(dash + 1) : '';
}

/**
 * 返回行的稳定 ID 或编号，是否对得上调用方给的引用。
 * 三种写法都算命中：稳定 ID、完整编号（大小写不敏感）、只给数字。
 */
/** 去掉前导零；全零时留一个 0，避免变成空串把两个不同的东西判成相等。 */
function stripLeadingZeros(value: string): string {
    const stripped = value.replace(/^0+/, '');
    return stripped === '' ? '0' : stripped;
}

export function entityRefMatches(requested: string, id: unknown, entityNo: unknown): boolean {
    const value = requested.trim();
    if (value === '') return false;
    if (typeof id === 'string' && id === value) return true;
    if (typeof entityNo !== 'string') return false;
    const no = entityNo.trim();
    if (no.toUpperCase() === value.toUpperCase()) return true;
    // 编号的数字部分按**数值**比，不按字面比：项目编号是零填充的（PRJ-0851），
    // 而 REQ-/BUG-/WI- 不填充。用户复述时前导零常丢，字面比会把一次正常读判成
    // "返回的不是我要的那个"——2026-09-22 test e2e 实测：project.get 传 851 被误判，
    // 传 0851 才过。对不填充的家族行为不变（去零前后一样）。
    if (BARE_NUMBER.test(value)) return stripLeadingZeros(numberSuffix(no)) === stripLeadingZeros(value);
    // 带前缀但没有零填充：PRJ-853 指的就是 PRJ-0853。后端 agentProjectNoPattern
    // (`^(?i:prj-)?0*(\d{1,9})$`) 认这种写法、写入真的发生，契约这里若按字面比就会判不符，
    // 于是又是一次「写成功却报失败」。**前缀必须相同**才按数值比，否则 REQ-853 会匹配上
    // PRJ-0853——跨种类误判比漏判更糟。
    const requestedPrefix = value.slice(0, value.lastIndexOf('-') + 1).toUpperCase();
    const actualPrefix = no.slice(0, no.lastIndexOf('-') + 1).toUpperCase();
    if (requestedPrefix !== '' && requestedPrefix === actualPrefix) {
        const requestedSuffix = numberSuffix(value);
        const actualSuffix = numberSuffix(no);
        if (BARE_NUMBER.test(requestedSuffix) && BARE_NUMBER.test(actualSuffix)) {
            return stripLeadingZeros(actualSuffix) === stripLeadingZeros(requestedSuffix);
        }
    }
    return false;
}
