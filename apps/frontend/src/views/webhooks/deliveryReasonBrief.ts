/**
 * 把投递失败原因压成一句能放进弹窗的话。
 *
 * 后端给的原因是「人话（原始信息：技术原文）」，完整一条能有两百多字——
 * 排查时有用，弹窗里放不下也没人看。这里只取人话那半句，
 * 完整内容留在「投递记录」抽屉里。
 *
 * 括号那段找不到时退回整句截断：宁可显示一句技术原文，也不能把原因吞掉。
 */
export function briefReason(reason: string, maxLength = 60) {
    const cut = reason.indexOf('（原始信息：');
    const brief = (cut > 0 ? reason.slice(0, cut) : reason).trim();
    return brief.length > maxLength ? `${brief.slice(0, maxLength)}…` : brief;
}
