import {
    ArgumentsHost,
    Catch,
    ExceptionFilter,
    HttpException,
} from '@nestjs/common';
import type { FastifyReply, FastifyRequest } from 'fastify';
import {
    jsonRpcRequestIds,
    McpJSONRPCRequestException,
} from '../auth/mcp-request-policy';
import { normalizeAgentErrorCode } from '../backend/agent-api-error';
import {
    isMcpStreamableHttpPath,
    mcpSurfaceForPath,
    type McpSurface,
} from './mcp-routes';

@Catch(HttpException)
export class McpHttpExceptionFilter implements ExceptionFilter {
    catch(exception: HttpException, host: ArgumentsHost): void {
        const http = host.switchToHttp();
        const response = http.getResponse<FastifyReply>();
        const request = http.getRequest<FastifyRequest>();
        const body = exception.getResponse();
        const bodyRecord = body && typeof body === 'object' && !Array.isArray(body)
            ? body as Record<string, unknown>
            : undefined;
        const message = typeof body === 'string'
            ? body
            : String(bodyRecord?.message ?? 'request failed');
        const status = exception.getStatus();
        const path = request.url.split(/[?#]/, 1)[0];
        const surface = mcpSurfaceForPath(path);

        // The body parser rejects oversized JSON before request.body exists.
        // No id here does not mean this was a JSON-RPC notification: returning
        // 202 would hide the rejection and leave clients waiting for a result.
        if (status === 413 && request.body === undefined && isMcpStreamableHttpPath(path)) {
            // Fastify's parser adds Connection: close before entering Nest.
            // Closing while the client/proxy is still writing can turn the 413
            // into EPIPE/upstream 502. Drain without buffering so the explicit
            // rejection can be delivered on the existing connection.
            const sendRejection = () => response.status(status).send({
                jsonrpc: '2.0',
                id: null,
                error: {
                    code: -32000,
                    message: 'Request body is too large. Reduce the payload before retrying.',
                    data: { code: 'REQUEST_TOO_LARGE' },
                },
            });
            const closeRequested = request.headers.connection?.toLowerCase().split(',')
                .some((token) => token.trim() === 'close');
            if (closeRequested && !request.raw.readableEnded) {
                // Honor clients/proxies asking to close, but finish discarding
                // their upload before ending the response and closing the socket.
                request.raw.once('end', sendRejection);
            } else {
                response.removeHeader('connection');
                sendRejection();
            }
            request.raw.resume();
            return;
        }

        if (exception instanceof McpJSONRPCRequestException) {
            const ids = jsonRpcRequestIds(request?.body);
            if (ids.length === 0) {
                if (shouldEmitStandardNoIdError(request, surface)) {
                    response.status(status).send({
                        jsonrpc: '2.0',
                        id: null,
                        error: { code: exception.rpcCode, message: exception.rpcMessage },
                    });
                    return;
                }
                response.status(202).send();
                return;
            }
            const errors = ids.map((id) => ({
                jsonrpc: '2.0',
                id,
                error: { code: exception.rpcCode, message: exception.rpcMessage },
            }));
            response.status(status).send(Array.isArray(request.body) ? errors : errors[0]);
            return;
        }

        // Fastify 会在 MCP transport 之前解析 JSON。这里恢复 JSON-RPC 的 parse error，
        // 避免协议客户端收到平台自定义 envelope 后无法关联请求。
        if (isMcpJSONParseFailure(request, status, message, path)) {
            response.status(status).send({
                jsonrpc: '2.0',
                id: null,
                error: { code: -32700, message: 'Parse error' },
            });
            return;
        }

        if (surface === 'standard') {
            writeStandardMcpError(response, request, status, message, bodyRecord);
            return;
        }

        response.status(status).send({
            code: normalizeAgentErrorCode(bodyRecord?.code, status),
            message,
            data: bodyRecord && Object.prototype.hasOwnProperty.call(bodyRecord, 'data')
                ? bodyRecord.data
                : null,
        });
    }
}

function isMcpJSONParseFailure(
    request: FastifyRequest | undefined,
    status: number,
    message: string,
    path: string,
): boolean {
    if (status !== 400 || request?.method !== 'POST') return false;
    if (!isMcpStreamableHttpPath(path)) return false;
    const normalized = message.toLowerCase();
    return normalized.includes('not valid json')
        || normalized.includes('invalid json')
        || normalized.includes('json parse');
}

function writeStandardMcpError(
    response: FastifyReply,
    request: FastifyRequest,
    status: number,
    message: string,
    bodyRecord: Record<string, unknown> | undefined,
): void {
    const ids = jsonRpcRequestIds(request?.body);
    const platformCode = normalizeAgentErrorCode(bodyRecord?.code, status);
    if (ids.length === 0) {
        if (shouldEmitStandardNoIdError(request, 'standard')) {
            response.status(status).send({
                jsonrpc: '2.0',
                id: null,
                error: {
                    code: standardMcpErrorCode(platformCode, status),
                    message,
                    data: {
                        code: platformCode,
                        details: bodyRecord && Object.prototype.hasOwnProperty.call(bodyRecord, 'data')
                            ? bodyRecord.data
                            : null,
                    },
                },
            });
            return;
        }
        response.status(202).send();
        return;
    }
    const error = {
        code: standardMcpErrorCode(platformCode, status),
        message,
        data: {
            code: platformCode,
            details: bodyRecord && Object.prototype.hasOwnProperty.call(bodyRecord, 'data')
                ? bodyRecord.data
                : null,
        },
    };
    const errors = ids.map((id) => ({ jsonrpc: '2.0', id, error }));
    response.status(status).send(Array.isArray(request.body) ? errors : errors[0]);
}

function standardMcpErrorCode(platformCode: string, status: number): number {
    switch (platformCode) {
        case 'AUTH_REQUIRED':
            return -32001;
        case 'RATE_LIMITED':
            return -32002;
        case 'BACKEND_UNAVAILABLE':
            return -32003;
        case 'MCP_SERVER_BUSY':
            return -32004;
        case 'MCP_SERVICE_UNAUTHORIZED':
            return -32005;
        default:
            if (status === 401) return -32001;
            if (status === 429) return -32002;
            if (status >= 500) return -32003;
            return -32000;
    }
}

function shouldEmitStandardNoIdError(
    request: Pick<FastifyRequest, 'method'> | undefined,
    surface: McpSurface | undefined,
): boolean {
    return surface === 'standard' && request?.method === 'GET';
}
