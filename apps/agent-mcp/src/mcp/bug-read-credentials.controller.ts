import { Controller, Delete, Get, Post, Req, Res } from '@nestjs/common';
import type { FastifyReply, FastifyRequest } from 'fastify';
import { randomUUID } from 'node:crypto';
import { AppConfigService } from '../config/config.service';
import { readResponseText } from '../backend/agent-api-client.service';

/** Fixed management proxy. The backend checks its current Nacos key; no user
 * session, MCP tool invocation, response logging or automatic retry is involved. */
@Controller('bug-read-credentials')
export class BugReadCredentialsController {
    constructor(private readonly config: AppConfigService) {}

    @Post()
    create(@Req() req: FastifyRequest, @Res() reply: FastifyReply) {
        return this.forward('POST', req, reply);
    }

    @Get()
    list(@Req() req: FastifyRequest, @Res() reply: FastifyReply) {
        return this.forward('GET', req, reply);
    }

    @Delete(':id')
    revoke(@Req() req: FastifyRequest, @Res() reply: FastifyReply) {
        return this.forward('DELETE', req, reply);
    }

    private async forward(method: 'POST' | 'GET' | 'DELETE', req: FastifyRequest, reply: FastifyReply) {
        reply.header('Cache-Control', 'no-store');
        const key = req.headers['x-bug-read-token'];
        if (typeof key !== 'string' || !key.trim()) {
            return reply.code(401).send({ code: 'BUG_READ_MANAGEMENT_UNAUTHORIZED', message: 'management key is required' });
        }
        let path = '/api/agent/bug-read-credentials';
        if (method === 'DELETE') {
            const id = (req.params as { id: string }).id;
            if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(id)) {
                return reply.code(400).send({ code: 'VALIDATION_FAILED', message: 'invalid credential id' });
            }
            path += `/${id}`;
        }
        if (method === 'GET') {
            const query = req.query as Record<string, unknown>;
            const params = new URLSearchParams();
            for (const [name, value] of Object.entries(query)) {
                if (!['user_id', 'page', 'page_size'].includes(name) || typeof value !== 'string') {
                    return reply.code(400).send({ code: 'VALIDATION_FAILED', message: 'invalid query parameters' });
                }
                params.set(name, value);
            }
            if (params.size) path += `?${params}`;
        }
        const body = method === 'POST' ? JSON.stringify(req.body ?? {}) : undefined;
        if (body && Buffer.byteLength(body) > 16 * 1024) {
            return reply.code(413).send({ code: 'REQUEST_TOO_LARGE', message: 'credential request too large' });
        }
        try {
            const response = await fetch(new URL(path, this.config.backendApiUrl).toString(), {
                method,
                headers: {
                    'X-Bug-Read-Token': key.trim(),
                    'X-Request-ID': randomUUID(),
                    Accept: 'application/json',
                    'Content-Type': 'application/json',
                },
                body,
                redirect: 'error',
                signal: AbortSignal.timeout(this.config.backendTimeoutMs),
            });
            if (!response.body) throw new Error('missing response');
            const payload: unknown = JSON.parse(await readResponseText(response.body, this.config.backendMaxResponseBytes));
            return reply.code(response.status).send(payload);
        } catch {
            // Do not echo transport/header details or retry a possibly committed creation.
            return reply.code(503).send({ code: 'BACKEND_UNAVAILABLE', message: 'credential management outcome unavailable; query before retrying creation' });
        }
    }
}
