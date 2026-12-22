import { HttpException, UnauthorizedException } from '@nestjs/common';
import { describe, expect, it, vi } from 'vitest';
import { McpHttpExceptionFilter } from './mcp-http-exception.filter';
import { McpJSONRPCRequestException } from '../auth/mcp-request-policy';

describe('McpHttpExceptionFilter', () => {
    it('maps unauthorized exceptions on the standard endpoint to a JSON-RPC error', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({
                    method: 'POST',
                    url: '/agent-mcp/mcp',
                    body: { jsonrpc: '2.0', id: 1, method: 'initialize' },
                }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new UnauthorizedException('缺少平台用户身份'),
            host,
        );

        expect(status).toHaveBeenCalledWith(401);
        expect(send).toHaveBeenCalledWith({
            jsonrpc: '2.0',
            id: 1,
            error: {
                code: -32001,
                message: '缺少平台用户身份',
                data: { code: 'AUTH_REQUIRED', details: null },
            },
        });
    });

    it('returns an explicit JSON-RPC auth error for standard GET session setup failures', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({
                    method: 'GET',
                    url: '/agent-mcp/mcp',
                }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new UnauthorizedException('缺少平台用户身份'),
            host,
        );

        expect(status).toHaveBeenCalledWith(401);
        expect(send).toHaveBeenCalledWith({
            jsonrpc: '2.0',
            id: null,
            error: {
                code: -32001,
                message: '缺少平台用户身份',
                data: { code: 'AUTH_REQUIRED', details: null },
            },
        });
    });

    it('keeps the legacy envelope on the cursor compatibility endpoint', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({ method: 'POST', url: '/agent-mcp/cursor/mcp' }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new UnauthorizedException('缺少平台用户身份'),
            host,
        );

        expect(send).toHaveBeenCalledWith({
            code: 'AUTH_REQUIRED',
            message: '缺少平台用户身份',
            data: null,
        });
    });

    it('maps local HTTP rate limiting on the standard endpoint to JSON-RPC', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({
                    method: 'POST',
                    url: '/agent-mcp/mcp',
                    body: { jsonrpc: '2.0', id: 2, method: 'tools/list' },
                }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new HttpException('MCP request rate limit exceeded', 429),
            host,
        );

        expect(send).toHaveBeenCalledWith({
            jsonrpc: '2.0',
            id: 2,
            error: {
                code: -32002,
                message: 'MCP request rate limit exceeded',
                data: { code: 'RATE_LIMITED', details: null },
            },
        });
    });

    it.each([
        [409, -32000, 'OBJECT_VERSION_CONFLICT'],
        [413, -32000, 'RESPONSE_TOO_LARGE'],
        [503, -32003, 'BACKEND_UNAVAILABLE'],
    ])('maps HTTP %s with a JSON-RPC error contract', (httpStatus, rpcCode, code) => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({
                    method: 'POST',
                    url: '/agent-mcp/mcp',
                    body: { jsonrpc: '2.0', id: 3, method: 'tools/list' },
                }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new HttpException('request failed', httpStatus),
            host,
        );

        expect(send).toHaveBeenCalledWith({
            jsonrpc: '2.0',
            id: 3,
            error: {
                code: rpcCode,
                message: 'request failed',
                data: { code, details: null },
            },
        });
    });

    it('preserves a classified guard error and diagnostic data', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({
                    method: 'POST',
                    url: '/agent-mcp/mcp',
                    body: { jsonrpc: '2.0', id: 4, method: 'initialize' },
                }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new HttpException({
                code: 'MCP_SERVICE_UNAUTHORIZED',
                message: 'service token rejected',
                data: { upstream_status: 401 },
            }, 503),
            host,
        );

        expect(send).toHaveBeenCalledWith({
            jsonrpc: '2.0',
            id: 4,
            error: {
                code: -32005,
                message: 'service token rejected',
                data: {
                    code: 'MCP_SERVICE_UNAUTHORIZED',
                    details: { upstream_status: 401 },
                },
            },
        });
    });

    it('maps Fastify malformed JSON failures on /agent-mcp/context/mcp to a JSON-RPC parse error', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({ method: 'POST', url: '/agent-mcp/context/mcp' }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new HttpException("Body is not valid JSON but content-type is set to 'application/json'", 400),
            host,
        );

        expect(status).toHaveBeenCalledWith(400);
        expect(send).toHaveBeenCalledWith({
            jsonrpc: '2.0',
            id: null,
            error: { code: -32700, message: 'Parse error' },
        });
    });

    it('maps Fastify malformed JSON failures on /agent-mcp/mcp to a JSON-RPC parse error', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({ method: 'POST', url: '/agent-mcp/mcp' }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new HttpException("Body is not valid JSON but content-type is set to 'application/json'", 400),
            host,
        );

        expect(status).toHaveBeenCalledWith(400);
        expect(send).toHaveBeenCalledWith({
            jsonrpc: '2.0',
            id: null,
            error: { code: -32700, message: 'Parse error' },
        });
    });

    it('maps malformed JSON on the Cursor endpoint to a JSON-RPC parse error', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({ method: 'POST', url: '/agent-mcp/cursor/mcp' }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new HttpException("Body is not valid JSON but content-type is set to 'application/json'", 400),
            host,
        );

        expect(status).toHaveBeenCalledWith(400);
        expect(send).toHaveBeenCalledWith({
            jsonrpc: '2.0',
            id: null,
            error: { code: -32700, message: 'Parse error' },
        });
    });

    it('returns one JSON-RPC policy error per batch request id', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const body = [
            { jsonrpc: '2.0', id: 1, method: 'tools/call' },
            { jsonrpc: '2.0', id: 2, method: 'tools/call' },
        ];
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({ method: 'POST', url: '/agent-mcp/mcp', body }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new McpJSONRPCRequestException(-32600, 'Write tools must be called outside JSON-RPC batch'),
            host,
        );

        expect(status).toHaveBeenCalledWith(400);
        expect(send).toHaveBeenCalledWith([
            { jsonrpc: '2.0', id: 1, error: { code: -32600, message: 'Write tools must be called outside JSON-RPC batch' } },
            { jsonrpc: '2.0', id: 2, error: { code: -32600, message: 'Write tools must be called outside JSON-RPC batch' } },
        ]);
    });

    it('returns an explicit JSON-RPC policy error for standard GET requests without ids', () => {
        const send = vi.fn();
        const status = vi.fn().mockReturnValue({ send });
        const host = {
            switchToHttp: () => ({
                getResponse: () => ({ status }),
                getRequest: () => ({ method: 'GET', url: '/agent-mcp/mcp' }),
            }),
        } as never;

        new McpHttpExceptionFilter().catch(
            new McpJSONRPCRequestException(-32001, 'MCP server is busy', 503),
            host,
        );

        expect(status).toHaveBeenCalledWith(503);
        expect(send).toHaveBeenCalledWith({
            jsonrpc: '2.0',
            id: null,
            error: { code: -32001, message: 'MCP server is busy' },
        });
    });
});
