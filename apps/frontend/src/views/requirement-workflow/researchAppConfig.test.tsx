import { it, expect } from 'vitest';
import { validateResearchAppConfig, researchLaunchTarget } from './researchAppConfig';
const config = { name: 'Custom Research', scheme: 'custom-research' };
it('only name and scheme are needed to launch', () => {
    expect(validateResearchAppConfig(config)).toEqual(config);
    expect(researchLaunchTarget('custom-research://workflow/open?ticket=abc', config, config).protocol).toBe('custom-research:');
});
it('rejects invalid identities and mismatched launch responses', () => {
    for (const scheme of ['', 'https', 'file', 'javascript', 'cosignal://']) expect(() => validateResearchAppConfig({ ...config, scheme })).toThrow();
    expect(() => validateResearchAppConfig({ ...config, name: '' })).toThrow();
    for (const changed of [{ ...config, name: 'Other' }, { ...config, scheme: 'other' }]) expect(() => researchLaunchTarget('custom-research://workflow/open?ticket=abc', config, changed)).toThrow();
});
