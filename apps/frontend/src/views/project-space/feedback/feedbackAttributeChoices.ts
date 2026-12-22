import type { BusinessLineCascaderOption } from '@/api/parentBusinessApi';
import type { FeedbackAttributes } from '@/api/feedbackApi';

export const FEEDBACK_SITES = ['主站CEX', '主站DEX（Web3）', '全局', '主站', '土耳其站', '欧洲站', '美国站', '澳洲站', '阿联酋站', '英国站', '巴哈马站', '日本站', '新加坡站', '巴西站'];
export const FEEDBACK_CLIENTS = ['Flutter', 'iOS', 'Android', 'FE', 'H5', 'Plugin', 'BE', 'WBE', 'API', 'Engine', 'WS', 'Admin', 'DATA', 'GA', 'PD', 'AI'];
export const FEEDBACK_TAGS = ['涉及资损', '多用户多次反馈', '大客户反馈', 'KOL反馈', '用户情绪很大', '其他'];
const MAIN_SITES = ['主站DEX（Web3）', '主站CEX'];
export const FEEDBACK_BRANCH_SITES = FEEDBACK_SITES.filter((site) => !MAIN_SITES.includes(site) && site !== '主站' && site !== '全局');

export function feedbackSiteValues(site: FeedbackAttributes['site']): string[] {
    const values = Array.isArray(site) ? site : site ? [site] : [];
    if (!values.includes('全局')) return values;
    return [...new Set(values.flatMap((value) => value === '全局' ? FEEDBACK_BRANCH_SITES : [value]))];
}

function feedbackSiteGroup(site: string) {
    return site === '主站' ? '主站CEX' : MAIN_SITES.includes(site) ? site : '分站';
}

export function feedbackSiteSelection(previous: string[], next: string[]): string[] {
    const added = next.find(site => !previous.includes(site));
    return added === undefined ? next : next.filter(site => feedbackSiteGroup(site) === feedbackSiteGroup(added));
}

export const feedbackOptions = (values: string[]) => values.map((value) => ({ value, label: value }));
export function feedbackCreationAttributeError(attributes: FeedbackAttributes): string {
    for (const [label, values, choices] of [
        ['所属站点', feedbackSiteValues(attributes.site), FEEDBACK_SITES],
        ['所属端', attributes.clientTypes, FEEDBACK_CLIENTS],
        ['反馈单打标', attributes.tagIds, FEEDBACK_TAGS],
    ] as const) {
        if (!values.length || values.some((value) => !choices.includes(value)) || (label === '反馈单打标' && values.length !== 1)) return `请选择有效的${label}`;
    }
    const sites = feedbackSiteValues(attributes.site);
    if (sites.length > 1 && sites.some(site => feedbackSiteGroup(site) !== '分站')) return '所属站点只能选择一个一级分类';
    return '';
}

export function feedbackSiteOptions(value: string[]): BusinessLineCascaderOption[] {
    return [
        ...feedbackOptions(MAIN_SITES),
        { value: '分站', label: '分站', children: feedbackOptions(FEEDBACK_BRANCH_SITES) },
        ...(value.includes('主站') ? [{ value: '主站', label: '主站CEX（历史）' }] : []),
    ];
}
export const FEEDBACK_SOURCES = ['客户', '问题转建议', '咨询转建议'] as const;
