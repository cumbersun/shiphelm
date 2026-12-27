# Instabox 开发环境搭建手册（Free 计划）

本手册面向使用 **Instabox Free 计划**（`agent-browser` 标准模板）搭建 ShipHelm v0.1 核心开发环境的开发者，明确单机资源边界、Free 计划硬限制、Docker 中间件与宿主机应用的分工，以及可重复执行的配置与运维规程。

通用工具版本与各模块检查命令见 [开发指南](development.md)；仓库级安全边界与模块规则见 [AGENTS.md](../AGENTS.md) 与 [安全与信任边界](security.md)；MultiCA 自动化派单与验收流程见 [MultiCA 自动化工作流](automation/multica-workflow.md)。

---

## 1. 机器规格与资源基线

Instabox Free 计划 `agent-browser` 模板（Debian 13 / x86_64）的固定规格如下：

| 维度 | 规格 / 基线 | 关键说明 |
| --- | --- | --- |
| **CPU / 内存** | 4 vCPU / 8 GiB RAM（可用 ~7.8 GiB）+ 4 GiB Swap | 满足核心开发，但禁止并发执行重型构建与多套全量测试 |
| **系统盘 `/`** | 16 GiB（开箱可用约 **9.6 GiB**，**不可扩容**） | Docker 默认 `data-root`（`/var/lib/docker`）位于此处，**必须迁移** |
| **持久盘 `/data`** | 20 GiB（`/data/swapfile` 占 4 GiB，可用约 **14 GiB**，**不可扩容**） | `HOME=/data/home`，代码、Go 缓存、pnpm store、Docker 数据统一放这里 |
| **内存盘 `/tmp`** | tmpfs ~985 MiB | 写满会报 `No space left on device`；登录 shell 默认 `TMPDIR=/data/tmp`（10 天清理未用文件） |
| **预装工具链** | Docker Engine + Compose v2、Go、Node 22、pnpm、Git、`gh`、Make | 当前用户默认在 `docker` 与 `sudo` 组，无需重复安装基础运行时 |
| **默认缺失工具** | `zsh`、`air`、`psql`、`redis-cli` | 根 [Makefile](../Makefile) 当前硬编码 `/bin/zsh`（见 [TD-10](technical-debt.md)）；DB CLI 可直接用 `docker exec` 调用容器内工具 |

---

## 2. Instabox Free 计划限制与避坑规则

> [!IMPORTANT]
> 本机面向**分时段日常开发**，不适合承载 7×24 小时无人值守常驻服务、大体积多镜像频繁构建或直连内网私网服务。

### 2.1 运行时长、自动暂停与冷却惩罚

| 机制 | Free 计划规则 | 日常开发应对策略 |
| --- | --- | --- |
| **空闲自动暂停** | 固定 **30 分钟**无操作自动暂停，**不可修改、不可关闭** | 暂停会保留内存与运行中进程（含 Docker 容器与开发服务），下次 SSH / `exec` / 访问端口自动唤醒且**无冷却**。注意：纯等待远端响应（如模型 API）且无终端/CPU 活动会被判定为空闲 |
| **单次连续运行上限（最高 8 小时）** | 每次启动/恢复初始上限 **120 分钟**；到期前 5 分钟若过去 30 分钟有活跃使用（命令、文件、端口、SSH/桌面流量或 ≥0.25 vCPU 负载）则自动续期，单次最长 **480 分钟（8 小时）** | `activity-leases` 与 `wake` 只能防空闲暂停，**不能**延长 max-run 上限 |
| **触顶冷却惩罚（Cooldown）** | 跑满 max-run 强制暂停后会触发不可跳过冷却（`409 machine_cooldown`），期间 SSH、`exec`、文件、公网端口、`start`/`resume` 全部被拒：<br>• 连续第 1 次：**5 ~ 20 分钟**<br>• 连续第 2 次：**60 ~ 75 分钟**<br>• 连续第 3 次及以上：**120 ~ 135 分钟** | **核心避坑法**：自然**空闲暂停**、手动 `instabox suspend` / `stop`，或两次运行间隔 ≥2 小时，均**无冷却且清零连续计数**。建议连续工作 5~6 小时（如午休或切任务时）主动 `instabox suspend <box>` 再恢复，即可永远绕开冷却 |

### 2.2 配额、存储与网络限制

- **实例与规格**：最多 **1 台**机器（同时运行 1 台），CPU/内存/磁盘均不可 `resize`；**无共享卷 `/insta_volume`**（付费计划专属）。
- **快照与数据保留**：最多 **5 个快照**（总存储上限 200 GiB）；暂停或停止的机器**不会**按 7/14 天自动清理，磁盘（`/` 与 `/data`）一直保留直至手动 `instabox rm`。但仍应保持代码随时 `git push`。
- **网络访问**：
  - 无直接公网入站，仅通过 `instabox port-forward` 或 `instabox-port publish`（每机最多 16 个公网端口）访问。
  - **禁止访问私有网段**（`10.0.0.0/8`、`192.168.0.0/16` 等），本地配置中残留的内网地址不可达。
  - 月出站流量上限 **100 GiB**（入站拉镜像/依赖不计入、不限速）；单机出站突发 512 MiB~1 GiB 后限速 **50 Mbit/s（约 6 MB/s）**。
- **启动频次**：每分钟 3 次 / 每小时 50 次 / 每天 100 次（新建/fork/CI；唤醒已有机器计入每分钟 3 次限制）。

### 2.3 机内操作红线

1. **严禁修改系统关键目录权限或用户属性**：不得对 `/`、`/etc`、`/etc/ssh`、`/etc/instabox`、`/usr` 执行 `chmod -R` / `chown -R`，不得修改 `user` 用户名或 UID，否则 `sshd` 会拒绝 Instabox 密钥导致机器彻底失联。
2. **不要用 `sudo npm install -g`**：`/opt/npm` 默认归 `user` 所有，直接执行 `npm install -g` 即可，使用 `sudo` 会留下 root 文件导致后续安装失败。
3. **`apt-get install` 前先 `sudo apt-get update`**：镜像默认不含 apt 索引缓存。
4. **不要把大临时文件写入 `/tmp`**：优先使用 `/data/tmp` 或 `/data/home` 下的目录。

---

## 3. 组件部署方案：Docker 中间件 + 宿主机应用

采用 **“基础中间件 Docker 化 + 业务应用宿主机直跑”** 的混合架构：
- **避免全量容器化**：当前 [apps/backend/Dockerfile](../apps/backend/Dockerfile) 与 [apps/frontend/Dockerfile](../apps/frontend/Dockerfile) 仍使用私有基础镜像（[TD-01](technical-debt.md)），且前端仍存在私有包依赖（[TD-02](technical-debt.md)）；此外在 16G+20G 磁盘下反复构建应用镜像极易撑满磁盘。
- **单机稳态内存预算**：`PostgreSQL + Redis + Backend + Frontend(Vite) + Gateway/MCP` 常驻合计约 **1.0 ~ 1.5 GiB**，叠加系统与浏览器基础占用约 **2.5 ~ 3.5 GiB**，在 7.8 GiB RAM + 4 GiB Swap 上可稳定运行。

| 组件 | 运行方式 | 镜像 / 端口 | 建议资源限额 | 说明 |
| --- | --- | --- | --- | --- |
| **PostgreSQL 16** | **Docker（必选）** | `postgres:16-alpine` (`5432`) | 内存 `512m` | 复用 [docker-compose.yml](../docker-compose.yml) 公开官方镜像，配置 `restart: unless-stopped` |
| **Redis 7** | **Docker（必选）** | `redis:7-alpine` (`6379`) | 内存 `128m` | 支撑内置 `AuthCenter` 会话与缓存，配置 `restart: unless-stopped` |
| **MongoDB 7** | **Docker（按需）** | `mongo:7` (`27017`) | 内存 `512m` | 仅开发 Topic / 协作模块时按需拉起；默认建议在本地配置关闭 |
| **MinIO（S3 兼容）** | **Docker（按需）** | `minio/minio` (`9000` / `9001`) | 内存 `256m` | 仅本地联调对象存储 / 图床上传且不连外部 S3 时按需拉起 |
| **Backend (`apps/backend`)** | **宿主机直跑** | Outer `:3460` / Inner `:9580` | 宿主机 Go 运行 | 迭代快、省磁盘，本地配置关闭 Nacos 与非必要外部集成 |
| **Frontend (`apps/frontend`)** | **宿主机直跑** | Vite `:5173` | 宿主机 Node 运行 | 当前公开安装受 [TD-02](technical-debt.md) 阻塞，脱敏完成后直接 `pnpm dev` |
| **Local Gateway (`apps/local-gateway`)** | **宿主机直跑** | `127.0.0.1:18082` | 宿主机 Go 运行 | 本机 loopback 守护进程（Linux 绑定支持跟踪 [TD-04](technical-debt.md)） |
| **MCP Server (`apps/mcp-server`)** | **宿主机直跑** | stdio（无端口） | 宿主机 Node 运行 | 由本地 IDE / AI 客户端按需通过 stdio 拉起 |
| **可选应用与重型依赖** | **暂不启用** | — | — | `desktop`、`console`、`agent-mcp`、`data-platform`、`event-consumer` 及 Kafka / Nacos 不在 v0.1 首发范围，不在 8 GiB Free 机器拉起 |

---

## 4. 完整搭建步骤

以下除明确标注“在个人电脑执行”的命令外，均在 Instabox 机器内执行。

### 步骤 1：核对环境、磁盘与端口

```bash
go version && node --version && pnpm --version
docker --version && docker compose version
df -h / /data /tmp
free -h
ss -tlnp | grep -E ':(5432|6379|3460|9580|5173|18082)\b' || echo "所需端口均空闲"
```

### 步骤 2：将 Docker 与 containerd 存储目录迁移到 `/data`

> [!IMPORTANT]
> Docker 29 默认启用 `io.containerd.snapshotter.v1` 存储驱动，镜像层与 overlayfs 快照由 `containerd` 存放在 `/var/lib/containerd`。**必须同时迁移 Docker `data-root` 与 containerd `root`**，否则镜像仍会占用仅剩 9.6 GiB 的系统盘 `/`。

在拉取镜像前执行：

```bash
sudo mkdir -p /data/docker /data/containerd /etc/docker

# 1. 配置 Docker data-root 与日志轮转（防止容器日志撑爆磁盘）
sudo tee /etc/docker/daemon.json >/dev/null <<'EOF'
{
  "data-root": "/data/docker",
  "log-driver": "json-file",
  "log-opts": {
    "max-size": "10m",
    "max-file": "3"
  }
}
EOF

# 2. 配置 containerd root 到 /data/containerd
sudo systemctl stop docker docker.socket containerd
sudo cp -a /var/lib/containerd/. /data/containerd/ 2>/dev/null || true
sudo find /var/lib/containerd -mindepth 1 -delete
sudo sed -i 's|^#root = "/var/lib/containerd"|root = "/data/containerd"|' /etc/containerd/config.toml

# 3. 重启并验证
sudo systemctl start containerd docker
docker info --format 'DockerRootDir={{.DockerRootDir}} StorageDriver={{.Driver}} LoggingDriver={{.LoggingDriver}}'
grep -n '^root =' /etc/containerd/config.toml
```

预期输出 `DockerRootDir=/data/docker` 且 `/etc/containerd/config.toml` 包含 `root = "/data/containerd"`。若已拉过镜像后补迁移，清理 `/var/lib/containerd` 时请使用 `sudo find /var/lib/containerd -mindepth 1 -delete`（避免普通 shell 下通配符展开失败）。

### 步骤 3：持久化调优 `inotify` 与打开文件数上限

避免 Vite、Vitest、Go 测试或热更新触发 `ENOSPC` / `EMFILE`：

```bash
# 1. 提高 inotify 监听上限（重启持久生效）
sudo tee /etc/sysctl.d/99-shiphelm-dev.conf >/dev/null <<'EOF'
fs.inotify.max_user_watches=524288
fs.inotify.max_user_instances=512
EOF
sudo sysctl --system

# 2. 提高登录 shell 与 PAM 的 nofile 软限制
sudo tee /etc/security/limits.d/99-nofile.conf >/dev/null <<'EOF'
* soft nofile 65536
* hard nofile 524288
EOF
sudo tee /etc/profile.d/99-nofile.sh >/dev/null <<'EOF'
ulimit -n 65536 2>/dev/null || true
EOF

# 验证当前配置（Debian 13 普通用户 PATH 不含 /usr/sbin，需使用完整路径或 sudo）
/usr/sbin/sysctl fs.inotify.max_user_watches fs.inotify.max_user_instances
bash -lc 'ulimit -n'
```

### 步骤 4：使用 Docker 启动基础中间件（PostgreSQL 16 + Redis 7）

#### 4.1 为基础容器添加重启策略与内存限额

在仓库根目录创建本地专用覆盖文件（建议放在仓库外，如 `/data/home/.shiphelm-compose.override.yml`，避免污染 Git 工作区）：

```bash
cat >/data/home/.shiphelm-compose.override.yml <<'EOF'
services:
  postgres:
    restart: unless-stopped
    mem_limit: 512m
    ports: !override
      - "127.0.0.1:5432:5432"
  redis:
    restart: unless-stopped
    mem_limit: 128m
    ports: !override
      - "127.0.0.1:6379:6379"
EOF
```

#### 4.2 仅启动 PostgreSQL 与 Redis（不构建 `api` / `web`）

```bash
cd /data/home/shiphelm
docker compose \
  -f docker-compose.yml \
  -f /data/home/.shiphelm-compose.override.yml \
  up -d --wait postgres redis
```

#### 4.3 验证容器健康与连通性

无需在宿主机安装 `psql` / `redis-cli`，直接通过容器内客户端验证：

```bash
docker compose -f docker-compose.yml -f /data/home/.shiphelm-compose.override.yml ps postgres redis
docker compose -f docker-compose.yml -f /data/home/.shiphelm-compose.override.yml exec -T postgres pg_isready -U postgres -d gateai_aicp
docker compose -f docker-compose.yml -f /data/home/.shiphelm-compose.override.yml exec -T redis redis-cli ping
```

预期：`postgres` 返回 `accepting connections`，`redis` 返回 `PONG`。

#### 4.4 按需拉起可选容器（仅联调对应模块时）

- **MongoDB 7**（仅开发 Topic/协作模块且启用 `MONGO_ENABLED=true` 时）：
  ```bash
  docker run -d --name shiphelm-mongo \
    --restart unless-stopped \
    --memory 512m \
    -p 127.0.0.1:27017:27017 \
    -v shiphelm_mongo_data:/data/db \
    mongo:7
  ```
- **MinIO**（仅本地联调对象存储 / 图床时；注意本地测试凭据严禁提交进仓库）：
  ```bash
  docker run -d --name shiphelm-minio \
    --restart unless-stopped \
    --memory 256m \
    -p 127.0.0.1:9000:9000 -p 127.0.0.1:9001:9001 \
    -e MINIO_ROOT_USER=minioadmin \
    -e MINIO_ROOT_PASSWORD=minioadmin \
    -v shiphelm_minio_data:/data \
    minio/minio server /data --console-address ":9001"
  ```

### 步骤 5：配置真实浏览器自动化验证（`playwright-core` 复用系统 Chromium）

[apps/frontend/AGENTS.md](../apps/frontend/AGENTS.md) 要求可见交互、布局、弹窗、登录流变更必须通过**真实浏览器**验证（禁止以 JSDOM 冒充验收）。由于 `ego-lite` 目前暂不支持 Linux，本机采用 Instabox 官方推荐的 **Playwright 复用系统 `/usr/bin/chromium`** 方案：
- **省磁盘**：仅安装约 14 MB 的 `playwright-core`，不额外下载 400 MB+ 浏览器二进制。
- **省 Token、零脚本维护**：日常开发让 Agent 现写一次性临时脚本（`node -e` 或 `/data/tmp`），1 次执行完成多步点击/填表/断言并自动捕获 `console.error`、`pageerror` 与失败请求，验完即扔，无需把验证脚本入库长期维护（远比纯视觉截屏循环的 `instabox-computer-use` 省 Token）。
- **有头/无头一键切换**：默认加 `INSTABOX_HEADLESS=1` 走无头模式最省内存；需要实时围观或人工接管登录时去掉该变量，即可借由模板内置的 `/usr/local/lib/instabox/headed-browser.cjs` 自动显示在 Dashboard **Computer** 桌面。

> [!NOTE]
> **浏览器自动化选型 FAQ**：
> - **为何本机不装 `ego-lite`**：`citrolabs/ego-lite` 目前仅提供 macOS / Windows 安装包，Linux 仍在路线图中；如仍偏好 `ego-lite`，可通过 [步骤 7](#步骤-7本机联调与端口安全转发) 的 `instabox port-forward` 把页面转回本地电脑验收。
> - **为何优先 `playwright-core` 而非 `instabox-computer-use`**：`instabox-computer-use` 每步截整屏 PNG 喂视觉模型，单次 10 步验证往往消耗数倍至十倍 Token 且较慢；`playwright-core` 走 DOM/语义与一次性脚本驱动，最省 Token、最快，仅在需视觉检查复杂 Canvas/桌面弹窗时再用 `instabox-computer-use`。
> - **是否需要长期维护 Playwright 脚本**：不需要。日常 90% 的功能与 UI 验收由 Agent 当场用 `node -e`（或在 `/data/tmp`）跑一次性临时脚本、验完即弃，零仓库维护成本；仅极少数发布级主链路值得沉淀入 CI。

#### 5.1 安装到与 Node 版本解耦的 `/data` 目录

由于本机同时存在系统 Node（`/usr/local/bin/node`）与 nvm Node（`/data/home/.nvm/...`），建议将 `playwright-core` 安装到 `/data/home/.local/lib/playwright` 并写入 `NODE_PATH`，使登录 shell（SSH / `bash -lc` / `instabox exec`）、交互式 bash 以及 `multica-daemon.service` 托管进程均可直接 `require('playwright-core')`（非登录非交互 `bash -c` 命令需改用 `bash -lc` 或显式传入 `NODE_PATH`）：

```bash
mkdir -p /data/home/.local/lib/playwright
PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix /data/home/.local/lib/playwright install --no-audit --no-fund playwright-core

# 为登录 shell（SSH / instabox exec）持久化 NODE_PATH
sudo tee /etc/profile.d/99-playwright-node-path.sh >/dev/null <<'EOF'
_pw_modules="/data/home/.local/lib/playwright/node_modules"
if [ -d "$_pw_modules" ]; then
  case ":${NODE_PATH:-}:" in
    *":$_pw_modules:"*) ;;
    *) export NODE_PATH="${NODE_PATH:+$NODE_PATH:}$_pw_modules" ;;
  esac
fi
unset _pw_modules
EOF
sudo chmod 644 /etc/profile.d/99-playwright-node-path.sh

# 为交互式 bash 同步追加 NODE_PATH
grep -q '/data/home/.local/lib/playwright/node_modules' /data/home/.bashrc || cat >>/data/home/.bashrc <<'EOF'

# ShipHelm Playwright (system Chromium, version-independent)
export NODE_PATH="${NODE_PATH:+$NODE_PATH:}/data/home/.local/lib/playwright/node_modules"
EOF
```

#### 5.2 一次性真实浏览器冒烟与日常验证模板

```bash
# 无头冒烟（如需在 Computer 桌面实时观看，去掉 INSTABOX_HEADLESS=1 且设 headless: false）
bash -lc '
INSTABOX_HEADLESS=1 node -e "
(async () => {
  const { chromium } = require(\"playwright-core\");
  const browser = await chromium.launch({
    executablePath: \"/usr/bin/chromium\",
    headless: true,
    args: [\"--no-sandbox\", \"--disable-dev-shm-usage\"]
  });
  const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
  const errors = [];
  page.on(\"console\", m => { if (m.type() === \"error\") errors.push(m.text()); });
  page.on(\"pageerror\", e => errors.push(String(e)));

  await page.goto(\"http://127.0.0.1:5173\", { waitUntil: \"networkidle\" });
  console.log({ title: await page.title(), errors });
  // 仅在需要视觉确认时截图到 /data/tmp，避免占用内存盘 /tmp
  // await page.screenshot({ path: \"/data/tmp/verify.png\" });
  await browser.close();
  if (errors.length) process.exit(1);
})();
"
'
```

### 步骤 6：宿主机应用配置与运行

1. **准备本地环境变量**：参考 [.env.example](../.env.example) 在本地维护 `.env`（已由 `.gitignore` 忽略，**严禁提交**），关键基础项：
   ```dotenv
   APP_ENV=dev
   OUTER_PORT=3460
   INNER_PORT=9580
   NACOS_ENABLED=false
   POSTGRES_HOST=127.0.0.1
   POSTGRES_PORT=5432
   POSTGRES_USER=postgres
   POSTGRES_PASSWORD=postgres
   POSTGRES_DB=gateai_aicp
   REDIS_HOST=127.0.0.1
   REDIS_PORT=6379
   REDIS_KEY=aicp
   REDIS_PASS=
   AICP_JWT_SECRET=local-dev-only-change-me-at-least-16-bytes
   MONGO_ENABLED=false
   OBJECT_STORAGE_ENABLED=false
   ```
   > [!NOTE]
   > 当前 [apps/backend/etc/aicp-local.yaml](../apps/backend/etc/aicp-local.yaml) 仍残留部分默认开启的企业/内部集成开关（如 `Mongo`、`ObjectStorage`、`ImageBed`、`Nexus`、`Lark*`、`Telemetry`），且根 Compose 当前仅自动执行 `V001__init_schema.sql`（见 [TD-06](technical-debt.md)）。在开源改造完成前，本地全量启动 Backend 需按需关闭无关开关并补齐所需 SQL 迁移。

2. **规避 `Makefile` 的 `zsh` 硬编码**（见 [TD-10](technical-debt.md)）：
   - 方式 A：调用 `make` 时显式指定 Bash：`make SHELL=/bin/bash run-local`
   - 方式 B：按需安装 `zsh`：`sudo apt-get update && sudo apt-get install -y zsh`
   - 方式 C：直接执行模块原生命令（如 `cd apps/backend && NACOS_ENABLED=false go run ./gateai_aicp.go -f etc/aicp-local.yaml`）。

3. **遵循资源纪律执行检查与测试**：
   - Go 测试必须限核串行，严禁并发跑多套全量测试：
     ```bash
     cd /data/home/shiphelm/apps/backend
     GOMAXPROCS=2 go test -p 1 -count=1 ./internal/<pkg>
     ```
   - 各模块完整构建与检查命令见 [开发指南](development.md#检查命令)。
   - 8 GiB 内存下，**避免同时运行** `apps/backend` 全量 `go test ./...` 与 `apps/frontend` 全量 `tsc`/构建；如不使用桌面 Chromium，关闭多余标签页可释放约 1 GiB 内存。

### 步骤 7：本机联调与端口安全转发

**在个人电脑执行**（将 `<box>` 替换为你的机器名，如 `mydev`）：

```bash
# 转发 Frontend (:5173) 与 Backend Outer (:3460) 到本机 loopback
instabox port-forward <box> 5173 3460

# 如需用本机数据库 GUI 工具连容器内 PostgreSQL，再按需转发 5432
instabox port-forward <box> 5432
```

> [!WARNING]
> **切勿使用 `instabox-port publish` 将 Backend Inner（`:9580`）、PostgreSQL（`:5432`）或 Redis（`:6379`）暴露为公网 URL。** 如确需临时对外分享前端预览，优先加 `--private` 令牌保护并在用完后立即 `unpublish`。

---

## 5. 日常运维、基线快照与故障排查

### 5.1 搭好环境后保留基线快照

在确认步骤 2~5 均正常、且未写入生产/真实个人密钥的前提下，**在个人电脑执行**：

```bash
instabox snapshot save <box> --name shiphelm-dev-base --description "docker+containerd on /data, sysctl/nofile tuned, pg16+redis7+playwright-core ready"
```

- Free 计划共 **5 个快照配额**，保留 1 个干净基线快照，后续误操作或实验失败可快速恢复。
- 快照会包含磁盘上的登录凭据及 `/data/swapfile`，仅限个人私有留存，切勿直接共享。

### 5.2 日常防冷却与重启恢复习惯

- **防 8 小时冷却**：连续高强度使用满 5~6 小时（如午饭、离开工位前），在个人电脑执行 `instabox suspend <box>`（或自然静置 30 分钟触发空闲暂停），即可清零 max-run 计时与连续计数。
- **冷重启（`stop` / `start` 或 `restart`）后**：`docker` 服务默认随系统自启，已配置 `restart: unless-stopped` 的 `postgres` 与 `redis` 容器会自动拉起；`multica-daemon.service`（已启用 `autostart` 且 `Linger=yes`）也会自动恢复运行，只需按需重启宿主机上的 Backend / Frontend 进程即可。

### 5.3 磁盘与内存维护常用命令

项目构建入口会在空间不足时自动尝试回收构建缓存。适用命令、磁盘阈值、清理范围和并发行为见 [开发指南 · 构建磁盘保护](development.md#构建磁盘保护)。

```bash
# 查看磁盘与 Docker 空间占用
df -h / /data /tmp
docker system df

# 手动清理 Docker 构建缓存
docker builder prune -f

# 按需清理 Go 构建缓存与 pnpm 冗余存储
go clean -cache
pnpm store prune

# 排查是否发生过 OOM Kill
dmesg -T | grep -i oom | tail -n 20
```

---

## 6. 当前仓库状态说明

本手册解决的是 **Instabox Free 开发机环境就绪** 问题；以下属于仓库开源改造前期的代码/配置阻断项（非机器配置问题），最新进展与退出条件统一跟踪于 [技术债务与发布阻断](technical-debt.md)：

- **TD-01 / TD-02**：应用 Dockerfile 私有基础镜像与 Frontend `@gate/*` 私有包依赖。
- **TD-04**：Local Gateway 绑定链路当前仍存在 Darwin 限制。
- **TD-06**：根 Compose 当前仅初始化 V001，完整首发迁移脚本尚未冻结。
- **TD-10**：根 `Makefile` 硬编码 `/bin/zsh` 与部分失效脚本入口待清理。

---

## 7. 本机底座落地验证摘要

以下为当前 Instabox Free（`agent-browser` / Debian 13）开发机的已落地基线（实时磁盘与运行状态以 `df -h`、`docker ps` 与 `multica daemon status` 为准）：

| 项目 | 落地配置与验证结论 |
| --- | --- |
| **Docker + containerd 存储** | Docker `data-root=/data/docker`（`json-file` 日志轮转 `10m × 3`）+ containerd `root="/data/containerd"`；系统盘 `/` 不承载容器镜像与快照 |
| **系统内核与文件句柄** | `/etc/sysctl.d/99-shiphelm-dev.conf`（`max_user_watches=524288`、`max_user_instances=512`）；登录 shell `ulimit -n=65536`；systemd 托管 daemon `LimitNOFILE=524288` |
| **PostgreSQL 16 + Redis 7** | 通过 `/data/home/.shiphelm-compose.override.yml` 启动，`restart: unless-stopped`，内存上限 `512m` / `128m`，端口收口至 `127.0.0.1:5432` 与 `127.0.0.1:6379`，均 `healthy` |
| **真实浏览器验证底座** | `playwright-core` 安装于 `/data/home/.local/lib/playwright`（跳过浏览器下载），驱动系统 `/usr/bin/chromium`；登录 shell、交互 bash 与 `multica-daemon.service` 均已验证可用 |
| **MultiCA Daemon 与守护定时器** | `multica-daemon.service`（`enabled` + `Linger=yes`），drop-in 注入 `NODE_PATH`、`TMPDIR=/data/tmp`、`INSTABOX_HEADLESS=1`、`SSH_CONNECTION`（使无头 systemd 下 `agy` 读取文件凭据）；`max_concurrent_tasks=3`，看门狗 `45m/15m/15m`，日志轮转 `10MB × 3 / 7d`；配套 `multica-gc.timer`（每 6h `--max-bytes 4GiB`）与 `multica-quota-recover.timer`（每 5m 0-Token 5h 额度耗尽断点续跑） |

**实操纠偏备忘**（已回写正文步骤）：
1. Docker 29 默认启用 `io.containerd.snapshotter.v1`，必须同时迁移 `containerd` `root` 才不会占用系统盘 `/`。
2. Debian 13 普通用户 `PATH` 不含 `/usr/sbin`，检查 `sysctl` 须用 `/usr/sbin/sysctl` 或 `sudo sysctl`。
3. 本机并存系统 Node 与 nvm Node，且非登录非交互 `bash -c` 不加载 `/etc/profile.d` 与 `.bashrc`；统一将 `playwright-core` 固定在 `/data/home/.local/lib/playwright` 并由 systemd drop-in / `bash -lc` 加载。
