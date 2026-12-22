FROM nexus-dev-image.fulltrust.link/base-images/node:20.17.0-alpine-base AS build

# 前端镜像约定从仓库根目录作为 build context 构建
WORKDIR /src

# 复制项目文件
COPY . .

# 外部构建参数：pre / prod 使用 env-buildNumber 目录；test 仍保留 lane-env-buildNumber。
# buildNumber 为流水线构建号（Jenkins BUILD_NUMBER），用于 CDN 版本目录。
ARG env=
ARG lane=
ARG buildNumber=

# 助手隔离 hotfix：limen 助手 id 不再是构建参数，改由后端 GET /api/abee/config 从 Nacos
# Limen.AssistantID 运行时下发（三个环境切助手只需改 Nacos 重启 api，不必重建前端镜像）。
ARG VITE_CODRIVE_AGENT_LIMEN_EXPERT_KEY
ARG VITE_CODRIVE_AGENT_LIMEN_MODEL_NAME
ENV VITE_CODRIVE_AGENT_LIMEN_EXPERT_KEY=$VITE_CODRIVE_AGENT_LIMEN_EXPERT_KEY
ENV VITE_CODRIVE_AGENT_LIMEN_MODEL_NAME=$VITE_CODRIVE_AGENT_LIMEN_MODEL_NAME

# 前端项目位于 apps/frontend
WORKDIR /src/apps/frontend

# 优先使用流水线版本号。构建上下文没有 Git 元数据时，生成独立的 CDN 版本号。

RUN apk add --no-cache git \
  && corepack enable \
  && corepack prepare pnpm@10.12.4 --activate \
  && rm -rf node_modules package-lock.json \
  && pnpm install --no-frozen-lockfile --reporter=append-only \
  && BUILD_NUMBER="${buildNumber:-$(git -C /src rev-parse --short=8 HEAD 2>/dev/null || node -p "require('node:crypto').randomBytes(8).toString('hex')")}" \
  && if [ -n "$env" ]; then \
       if [ "$env" = "pre" ] || [ "$env" = "prod" ] || [ "$env" = "production" ]; then \
         env="$env" BUILD_NUMBER="$BUILD_NUMBER" pnpm run "build:${env}"; \
       else \
         test -n "$lane"; \
         env="$env" lane="$lane" BUILD_NUMBER="$BUILD_NUMBER" pnpm run "build:${env}"; \
       fi; \
     else \
       pnpm run build; \
     fi \
  && node ./scripts/copy-dist.mjs --env="$env" --lane="$lane" --buildNumber="$BUILD_NUMBER" \
  && export USE_INNER_CDN=true && pnpm exec gate-ci-toolkit upload ./build --provider=cos \
  && rm -rf build

# Independent console assets stay on the same origin under /console/.
RUN pnpm --dir /src/apps/console build

# 使用 Nginx 作为基础镜像
FROM nexus-dev-image.fulltrust.link/base-images/nginx:1.28.0-alpine

# 将构建好的静态文件复制到 Nginx 的默认目录
COPY --from=build /src/apps/frontend/dist /usr/share/nginx/html
COPY --from=build /src/apps/console/dist /usr/share/nginx/html/console

# 拷贝自定义 Nginx 配置
COPY apps/frontend/nginx.conf /etc/nginx/conf.d/default.conf

# 暴露 Nginx 监听的端口
EXPOSE 80

# 启动 Nginx
CMD ["nginx", "-g", "daemon off;"]
