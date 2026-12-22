ARG NODE_IMAGE=nexus-dev-image.fulltrust.link/base-images/node:20.17.0-alpine-base

FROM ${NODE_IMAGE} AS build

WORKDIR /workspace

# The Corepack bundled in this base image has stale signing keys.
RUN npm install --global pnpm@10.12.4

# Agent MCP uses the repository-level pnpm workspace and lockfile.
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY patches/ ./patches/
COPY apps/agent-mcp/package.json ./apps/agent-mcp/package.json

RUN pnpm install \
    --filter @gateio/aicp-agent-mcp... \
    --frozen-lockfile \
    --reporter=append-only

COPY apps/agent-mcp/nest-cli.json ./apps/agent-mcp/nest-cli.json
COPY apps/agent-mcp/tsconfig.json ./apps/agent-mcp/tsconfig.json
COPY apps/agent-mcp/tsconfig.build.json ./apps/agent-mcp/tsconfig.build.json
COPY apps/agent-mcp/src ./apps/agent-mcp/src

# Frontend-only workspace patches are unused when deploying this service alone.
RUN pnpm --filter @gateio/aicp-agent-mcp build && \
    pnpm --config.allow-unused-patches=true --filter @gateio/aicp-agent-mcp deploy --legacy --prod /app

FROM ${NODE_IMAGE} AS runtime

ENV NODE_ENV=production
ENV PORT=3200

WORKDIR /app

COPY --from=build /app/package.json ./package.json
COPY --from=build /app/node_modules ./node_modules
COPY --from=build /app/dist ./dist

USER node

EXPOSE 3200

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD wget -qO- "http://127.0.0.1:${PORT}/agent-mcp/health" >/dev/null || exit 1

CMD ["node", "dist/main.js"]
