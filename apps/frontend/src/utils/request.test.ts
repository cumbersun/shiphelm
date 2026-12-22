import { describe, expect, it, vi } from 'vitest';
import axios, { AxiosError, CanceledError } from 'axios';
import { appMessage } from './appMessage';
import { request, getApiErrorCode, type ApiRequestError } from './request';

it('preserves HTTP status and structured execution error without changing legacy apiCode', async () => {
    await expect(request.get('/api/execution/conversations/missing', {
        skipErrorToast: true,
        adapter: async (config) => {
            throw new AxiosError('Request failed', 'ERR_BAD_REQUEST', config, undefined, {
                config, status: 404, statusText: 'Not Found', headers: {},
                data: { code: 404, message: 'conversation not found', data: { error_code: 'conversation_not_found' } },
            });
        },
    })).rejects.toMatchObject({ message: 'conversation not found', httpStatus: 404, executionCode: 'conversation_not_found' });
});

it('does not infer missing conversation from a generic proxy 404', async () => {
    try {
        await request.get('/api/execution/conversations/missing', {
            skipErrorToast: true,
            adapter: async (config) => {
                throw new AxiosError('Not Found', 'ERR_BAD_REQUEST', config, undefined, {
                    config, status: 404, statusText: 'Not Found', headers: {}, data: 'proxy not found',
                });
            },
        });
        expect.fail('expected failure');
    } catch (error) {
        expect(error).toMatchObject({ httpStatus: 404 });
        expect((error as ApiRequestError).executionCode).toBeUndefined();
    }
});

it.each([200, 400])('keeps execution and feedback error consumers compatible for HTTP %i', async (httpStatus) => {
    const payload = { code: 400, errorCode: 'FIELD_VALIDATION_ERROR', message: '请检查填写内容', data: {
        error_code: 'conversation_not_found', fieldErrors: { 'confirmation.comment': '请填写 TS 反馈', ignored: 12 },
    } };
    const adapter = async (config: any) => {
        const response = { config, status: httpStatus, statusText: 'Response', headers: {}, data: payload };
        if (httpStatus === 400) throw new AxiosError('Request failed', 'ERR_BAD_REQUEST', config, undefined, response);
        return response;
    };
    await expect(request.get('/api/errors/contract', { skipErrorToast: true, adapter })).rejects.toMatchObject({
        status: 400, httpStatus, executionCode: 'conversation_not_found', apiCode: 'FIELD_VALIDATION_ERROR',
        fieldErrors: { 'confirmation.comment': '请填写 TS 反馈' }, apiData: payload,
    });
});

/**
 * 响应拦截器把后端的业务错误转成 Error，调用方默认只拿得到 message。
 * 页面要按错误码做字段级提示（重名 / 超额度 / 已过期）就得靠这条通道，
 * 这几条钉住「错误码取得出来」，改拦截器时别把它丢了。
 */
describe('getApiErrorCode', () => {
    it('取出挂在 error 上的字符串错误码', () => {
        const error: ApiRequestError = Object.assign(new Error('credential name already exists'), {
            apiCode: 'CREDENTIAL_NAME_DUPLICATED',
        });
        expect(getApiErrorCode(error)).toBe('CREDENTIAL_NAME_DUPLICATED');
    });

    it('没有错误码时返回空串，调用方好走默认分支', () => {
        expect(getApiErrorCode(new Error('boom'))).toBe('');
    });

    it('传进非 Error 的值也不会炸', () => {
        expect(getApiErrorCode(undefined)).toBe('');
        expect(getApiErrorCode(null)).toBe('');
        expect(getApiErrorCode('CREDENTIAL_EXPIRED')).toBe('');
        expect(getApiErrorCode({ apiCode: 'CREDENTIAL_EXPIRED' })).toBe('');
    });

    it('标准化后的数字状态码也能供调用方识别', () => {
        const error = Object.assign(new Error('boom'), { apiCode: '500' }) as unknown;
        expect(getApiErrorCode(error)).toBe('500');
    });
});


it('cancelling an in-flight HTTP request does not produce an error toast', async () => {
    const toast = vi.spyOn(appMessage, 'error').mockReturnValue('');
    const controller = new AbortController();
    let adapterStarted!: () => void;
    const started = new Promise<void>(resolve => { adapterStarted = resolve; });
    try {
        const pending = request.get('/api/requirements/cancel-test', {
            signal: controller.signal,
            adapter: (config) => new Promise<never>((_resolve, reject) => {
                config.signal?.addEventListener?.('abort', () => reject(new CanceledError('cancelled', config)));
                adapterStarted();
            }),
        });
        const assertion = expect(pending).rejects.toSatisfy(axios.isCancel);
        await started;
        controller.abort();
        await assertion;
        expect(toast).not.toHaveBeenCalled();
    } finally { toast.mockRestore(); }
});

it('real request failures still produce an error toast', async () => {
    const toast = vi.spyOn(appMessage, 'error').mockReturnValue('');
    try {
        await expect(request.get('/api/requirements/failure-test', {
            adapter: async (config) => { throw new AxiosError('Network unavailable', 'ERR_NETWORK', config); },
        })).rejects.toThrow('Network unavailable');
        expect(toast).toHaveBeenCalledOnce();
    } finally { toast.mockRestore(); }
});
