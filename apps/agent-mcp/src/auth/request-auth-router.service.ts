import { Injectable } from '@nestjs/common';
import type { FastifyRequest } from 'fastify';
import type { RequestContext } from './user-context';
import { ApiCredentialAuth } from './api-credential-auth.service';
import { PlatformSessionAuth } from './platform-session-auth.service';

@Injectable()
export class RequestAuthRouter {
    constructor(
        private readonly platformSessionAuth: PlatformSessionAuth,
        private readonly apiCredentialAuth: ApiCredentialAuth,
    ) {}

    createContext(req: FastifyRequest['raw']): RequestContext {
        const context = this.platformSessionAuth.createContext(req);
        const apiCredential = this.apiCredentialAuth.extract(req);
        if (apiCredential) {
            context.token = apiCredential.token;
            context.backendCredential = apiCredential;
            return context;
        }
        if (context.backendCredential) {
            context.backendCredential.type = 'platform_session';
        }
        return context;
    }
}
