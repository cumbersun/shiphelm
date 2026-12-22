import { Injectable } from '@nestjs/common';
import type { FastifyRequest } from 'fastify';
import type { RequestContext } from './user-context';

@Injectable()
export class ApiCredentialAuth {
    extract(req: FastifyRequest['raw']): RequestContext['backendCredential'] | undefined {
        const auth = header(req, 'authorization');
        if (!auth?.toLowerCase().startsWith('bearer ')) {
            return undefined;
        }
        const token = auth.slice(7).trim();
        if (!isApiCredentialToken(token)) {
            return undefined;
        }
        return {
            type: 'api_credential',
            token,
            source: 'authorization_bearer',
        };
    }
}

function isApiCredentialToken(token: string): boolean {
    return /^amcp(?:_|-)[a-z0-9_-]+$/i.test(token.trim());
}

function header(req: FastifyRequest['raw'], name: string): string | undefined {
    const value = req.headers[name];
    if (Array.isArray(value)) return value[0];
    return typeof value === 'string' ? value.trim() || undefined : undefined;
}
