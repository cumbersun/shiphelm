import { Injectable, NestMiddleware } from '@nestjs/common';
import type { FastifyReply, FastifyRequest } from 'fastify';
import { userContext } from './user-context';
import { RequestAuthRouter } from './request-auth-router.service';

/**
 * 从请求头提取平台用户 token，并在 AsyncLocalStorage 作用域内继续后续管线，
 * 使 MCP 工具与 outer client 可隐式取到当前用户身份。
 * 中间件先于 Guard 执行，Guard 负责强制校验 token 是否存在。
 */
@Injectable()
export class UserContextMiddleware implements NestMiddleware {
    constructor(private readonly authRouter: RequestAuthRouter) {}

    use(req: FastifyRequest['raw'], _res: FastifyReply['raw'], next: () => void): void {
        userContext.run(this.authRouter.createContext(req), () => next());
    }
}
