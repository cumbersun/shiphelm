# 构建上下文必须为仓库根目录：docker build -f apps/frontend/Dockerfile .
FROM node:22-alpine AS build

WORKDIR /src

RUN corepack enable && corepack prepare pnpm@10.12.4 --activate

# 仅复制 workspace 锁文件、补丁与包清单，利用构建缓存
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY patches/ ./patches/
COPY apps/frontend/package.json ./apps/frontend/package.json
COPY apps/mcp-server/package.json ./apps/mcp-server/package.json

RUN pnpm install --frozen-lockfile --reporter=append-only

COPY apps/frontend/ ./apps/frontend/
COPY apps/backend/internal/workflowoutput/profiles.json ./apps/backend/internal/workflowoutput/profiles.json

# 清除遗留企业 .env.* 并在开源自托管模式（env=oss）下构建：
# 1) 避免 Vite 加载 .env.production 中的企业 API 域名（保持同源相对路径 /api/*）；
# 2) 避免生产模式自动注入企业 WebPro 监控脚本与私有 CDN base。
# TypeScript 全量检查（tsc）堆内存建议 >= 4 GB。
RUN rm -f apps/frontend/.env.* \
    && env=oss NODE_OPTIONS="--max-old-space-size=4096" pnpm --filter frontend build

FROM nginx:1.28-alpine

COPY --from=build /src/apps/frontend/dist /usr/share/nginx/html
COPY apps/frontend/nginx.conf /etc/nginx/conf.d/default.conf

EXPOSE 80

CMD ["nginx", "-g", "daemon off;"]
