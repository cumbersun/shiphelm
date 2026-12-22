import { expect, it, vi } from 'vitest';
import { isBugDetailNotFound } from './bugDetailError';
vi.mock('@/utils/request', () => ({ getApiErrorCode: (error: { apiCode?: string }) => error?.apiCode ?? '' }));
it('distinguishes the backend missing-BUG response from network and permission failures', () => {
    expect(isBugDetailNotFound(new Error('bug not found'))).toBe(true);
    expect(isBugDetailNotFound(Object.assign(new Error('missing'), { apiCode: 'BUG_NOT_FOUND' }))).toBe(true);
    expect(isBugDetailNotFound(new Error('Network Error'))).toBe(false);
    expect(isBugDetailNotFound(new Error('Forbidden'))).toBe(false);
});
