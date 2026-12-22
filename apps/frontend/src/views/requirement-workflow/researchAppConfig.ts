export interface ResearchAppConfig { name: string; scheme: string }
export const researchAppConfigURL = '/api/integrations/competitive-research/app-config';
export function validateResearchAppConfig(value: ResearchAppConfig): ResearchAppConfig {
    if (!value || typeof value.name !== 'string' || typeof value.scheme !== 'string' || !/^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,59}$/u.test(value.name) || !/^[a-z][a-z0-9-]{2,63}$/.test(value.scheme) || ['http', 'https', 'file', 'javascript', 'data', 'mailto', 'tel', 'ftp', 'ws', 'wss', 'chrome', 'about'].includes(value.scheme)) throw Error('invalid application config');
    return { name: value.name, scheme: value.scheme };
}
export function researchLaunchTarget(raw: string, expected: ResearchAppConfig, returned: ResearchAppConfig): URL {
    validateResearchAppConfig(returned);
    for (const key of ['name', 'scheme'] as const) if (expected[key] !== returned[key]) throw Error('application config changed');
    const target = new URL(raw);
    if (target.protocol !== expected.scheme + ':' || target.host !== 'workflow' || target.pathname !== '/open' || target.username || target.password || target.hash || !target.searchParams.get('ticket') || target.searchParams.get('ticket')!.length > 512 || target.searchParams.getAll('ticket').length !== 1) throw Error('invalid launch');
    return target;
}
