# OH Pilot 部署 / 容器 / CI / 供应链 / Git 历史安全审计

- 审计对象：`D:\Work\Project\ToolProject\one-host-pilot`，HEAD `f153935`（与上游 main 最新提交一致）。
- 方式：只读检查工作树、`.github`、锁文件、`git log/show/grep/ls-tree`；未修改仓库、未执行 git 写操作、未安装依赖/生成 lock。行号以 **HEAD `f153935`** 为准。
- 说明：审计期间检测到工作树有 4 个**非本审计产生**的并发修改（`admin_auth.go` 等，见附录 A）；本报告结论基于 HEAD，未审计这些未提交改动。
- 结论：**1 个严重、4 个高危**、若干中/低危；未发现有意后门、硬编码生产凭据或历史泄漏的真实私钥。

## 1. 高危 / 严重问题

### S-1（严重，条件触发）`OHP_ADMIN_KEY` 为空即关闭管理鉴权，compose 默认值为空

- 证据：
  - `backend/cmd/ohpd/main.go:73`：`OHP_ADMIN_KEY ... (empty disables auth)`。
  - `backend/internal/ohpd/admin_auth.go:171-173`：`adminAuthEnabled()` 仅在 `source != "none"` 时为真；`:361` 若未启用鉴权，直接放行所有 `/api/v1/*`（`/install/*` 也公开）。
  - `docker-compose.yml:46`、`deploy/docker/docker-compose.ghcr.yml:43`：`OHP_ADMIN_KEY: ${OHP_ADMIN_KEY:-}`，缺省为空。
  - `.env.docker.example:15` 注释明确说明“留空将关闭登录鉴权”。
- 触发条件：手动 compose 部署时 `.env` 缺少 `OHP_ADMIN_KEY`、写成空值，或沿用了旧版 `.env`；同时 `OHP_WEB_PORT` 默认绑定 `0.0.0.0:19113`（`docker-compose.yml:92`）。
- 影响：任何能访问 19113 的人可无认证调用主机、SSH、Docker、证书、Claude 等管理 API；若 onboarding 接口也开放，可进一步接管实例。
- 修复：compose 改为 `${OHP_ADMIN_KEY:?OHP_ADMIN_KEY is required}`，服务端对空密钥 fail-closed（除非显式 `OHP_ALLOW_UNAUTHENTICATED=1`）；bootstrap 对已有 `.env` 也校验；启动日志明确告警。

### H-1（高）示例文件中的“已知占位密钥”可直接生效，启动不拒绝

- 证据：`.env.docker.example:16`（`OHP_ADMIN_KEY=ohp_replace_with_strong_admin_key`）、`:12`（`OHP_SECRET_KEY=replace_with_64_hex_chars_secret_key`）、`:7`（PostgreSQL 占位密码）；`deploy/docker/README.md:80` 指导 `cp .env.docker.example .env`；`config.go:124` 只做 `TrimSpace`，没有长度/占位值校验。
- 触发条件：复制示例后只改数据库密码或直接 `docker compose up`。
- 影响：管理密钥公开可知，攻击者可直接登录；AES 密钥为占位值/长度非法，凭据加密不可用或可预测；DB 密码为占位值。
- 修复：启动时拒绝 `ohp_replace_*` / `replace_with_*` / 长度不合法的值；示例改为生成命令注释而非可直接使用的值；compose 强制非空。

### H-2（高）探针安装器校验失败开放 + root 安装 + 默认允许明文 HTTP

- 证据：
  - `deploy/install-probe.sh:305-306`：`HAS_SUMS != 1` 时 `return 0`（跳过校验）。
  - `:313-315`：清单中没有对应条目时只告警，继续安装。
  - `:496-512`：`CURL_ARGS=(-fsSL ...)`，清单下载失败仅告警“proceeding without checksum verification”；`:517` 安装到 `/usr/local/bin/ohp-probe`。
  - `:471` 允许 `http://`；`:497-498` 的 `--insecure` 会加 `curl -k`；`:5` 文档示例为 `curl | sudo bash`。
  - `deploy/bootstrap.sh:410-422` 从 `http://127.0.0.1:19114/install/probe.sh` 下载后 `sudo bash`，无校验；`backend/internal/ohpd/update_handlers.go:149` 的远程升级同样是 `curl ... | sudo bash -s -- --upgrade-only`。
- 触发条件：远端节点按默认 `http://<master>:19114` 安装，或使用 `--insecure`；链路上存在 MITM、控制面/下载服务被篡改，或服务端清单缺失/条目缺失。
- 影响：攻击者可提供篡改的探针二进制/安装脚本，以 root 安装并常驻；探针 token 可被截获。校验清单与二进制来自同一服务器，本身也不能抵御服务器被攻陷。
- 修复：校验必须 fail-closed；清单缺失/条目缺失即退出；使用签名清单（cosign/minisign）或脚本内置哈希；除 loopback 外强制 HTTPS（`--proto '=https' --proto-redir '=https'`）并禁止 `-k`；远程升级不要 `curl|sudo bash`。

### H-3（高）bootstrap 从上游 raw 下载 compose 并直接部署，无校验

- 证据：`deploy/bootstrap.sh:17` 的 `COMPOSE_RAW_URL` 指向 `raw.githubusercontent.com/ZhuAndiliba/...`；`:237-238` 直接 `curl -fsSL "$COMPOSE_RAW_URL" -o "$COMPOSE_DST"`，随后执行 `docker compose pull/up`；`deploy/docker/README.md:62`、`README.md:78` 同样给出该路径。
- 触发条件：上游账号/仓库被接管、GitHub/TLS/DNS 链路被攻击，或 fork 后仍运行旧脚本（会部署上游镜像而非 fork 镜像）。
- 影响：compose 文件决定镜像、卷、端口与环境变量，攻击者可借此获得宿主机 Docker 级权限；fork 场景还会造成“代码是 fork、部署的是上游”的供应链错配。
- 修复：bootstrap 固定到 fork 的 commit/标签并校验 SHA-256 或签名；优先使用随仓库分发的 compose；发布流程生成 checksums 并在下载后校验；替换全部上游 URL（见第 4 节）。

### H-4（高）`--ssh-pubkey` 写入 `authorized_keys` 跟随符号链接，root 任意文件写入/本地提权

- 证据：`deploy/install-probe.sh:210-236` 对目标用户 home 下 `.ssh`、`authorized_keys` 执行 `mkdir -p`、`touch`、`chmod`、`chown`、追加写入；`validate_ssh_user`（`:147-171`）只校验 home 为绝对路径，未检查 `.ssh`/`authorized_keys` 是否为符号链接，也未校验属主。
- 触发条件：管理员执行 `--ssh-pubkey ... --ssh-user <非 root 用户>`，该用户已在本机预置 `.ssh` 或 `authorized_keys` 指向 `/etc/...` 等敏感文件的符号链接。
- 影响：以 root 追加内容、修改权限/属主，造成任意文件写入/local privilege escalation，甚至写入 root 的 `authorized_keys` 获得 root SSH。
- 修复：`lstat` 拒绝符号链接；用 `install -d -o user -g gid -m 700` 创建目录，`O_NOFOLLOW` 打开文件；校验 home/`.ssh` 属主与权限；或改用目标用户身份执行 `ssh-copy-id`；写入前 `flock`。

## 2. 中危 / 低危问题

### M-1（中）管理密钥与探针 token 通过 argv 传递，暴露在 `ps`、sudo 日志、shell history

- 证据：`deploy/bootstrap.sh:365-366` 将 `X-OHP-Admin-Key` 放入 curl 参数；`:394-402` 注册请求同样使用该参数；`:418-422` 将 `--token` 作为 sudo bash 参数；`deploy/install-probe.sh:9` 文档要求 `--token <TOKEN>`，`:374-376` 从 argv 读取。
- 影响：多用户主机上其他用户可读 `/proc/<pid>/cmdline`；sudo/审计日志可能记录完整命令；管理员 shell history 可能保留密钥/token。获取管理密钥即可接管面板，获取探针 token 可伪造上报。
- 修复：改用 stdin/临时文件/FD 传参（`curl -H @file`、`--token-file`），环境文件 0600；避免 sudo 命令行携带秘密；安装完成后清理临时文件。

### M-2（中）bootstrap 本机探针脚本经 loopback HTTP 下载后 root 执行，无完整性校验

- 证据：`deploy/bootstrap.sh:410-422`；下载地址 `http://127.0.0.1:19114/install/probe.sh`，执行 `sudo bash`。若控制面容器被攻陷或本机有可影响 19114 响应的进程，脚本可被替换。
- 影响：root 代码执行；与 H-2 的校验失败开放叠加。
- 修复：把脚本纳入 bootstrap 本地文件/镜像并校验哈希；不要通过 HTTP 下发后直接 root 执行；使用 `docker cp` + 校验。

### M-3（中）容器 root 运行与加固缺口

- 证据：
  - `Dockerfile.backend:39-59` 最终镜像基于 `alpine:3.21`，未设置 `USER`，API 以 root 运行；`Dockerfile.frontend:15,29` nginx master 默认 root；`Dockerfile.claude:16` 已切换到 `claude` 用户（较好）。
  - `docker-compose.yml` 仅 `ohp-api`/`ohp-claude` 有 `cap_drop`/`security_opt`（约 `:67-72`、`:129-132`），`ohp-postgres`、`ohp-web` 未 `cap_drop`；`ohp-api`/`ohp-claude` 未 `read_only`，`ohp-web` 虽 `read_only` 但无 `cap_drop`。
  - `ohp-api` 挂载 `./data/ssh`（生成主控 SSH 私钥），root 运行会扩大私钥被应用 RCE 读取的风险。
- 修复：API 使用专用非 root 用户、启动时仅对密钥目录最小授权；所有服务 `cap_drop: ALL`、`no-new-privileges:true`；能只读的根文件系统 `read_only`；增加 `pids_limit`；postgres 用官方镜像非 root 默认并限制 capabilities。

### M-4（中）基础镜像与 Claude Code npm 包未锁 digest/版本

- 证据：`Dockerfile.backend:3` `golang:1.24-alpine`、`:39` `alpine:3.21`；`Dockerfile.frontend:3` `oven/bun:1-alpine`、`:15` `nginx:1.27-alpine`；`Dockerfile.claude:1` `node:22-slim`、`:6` `npm install -g @anthropic-ai/claude-code`（无版本）；`docker-compose.yml:11` `postgres:18-alpine`；`deploy/docker/docker-compose.ghcr.yml:34,82,108` 使用 `${OHP_IMAGE_TAG:-latest}`。
- 影响：构建不可复现；上游 tag 被移动/镜像被替换、npm latest 被投毒时，CI 会构建出带后门的镜像；`latest` 运行时拉取可静默变更。
- 修复：基础镜像与发布镜像固定 `@sha256:` digest；npm 包固定版本并校验 integrity；发布同时生成 digest；Renovate/Dependabot 管理升级。

### M-5（中）CI 第三方 Action 未锁 SHA，缺少签名/attestation/SBOM，pages 安装未冻结

- 证据：
  - `.github/workflows/docker-publish.yml:32,39,42,45,53,66` 使用 `actions/checkout@v4`、`docker/*@v3/v5/v6` 等 tag，非 commit SHA；无 `attestations: write`/cosign/SBOM 步骤。
  - `.github/workflows/pages.yml:35,38,43,69,83` 同样 tag 固定；`:50` `run: bun install` 无 `--frozen-lockfile`；`:63` `bunx vite build`（若本地未安装会解析远程最新包）。
  - `checkout` 未设置 `persist-credentials: false`，后续依赖安装脚本可读取 git 凭据（虽然 token 权限有限）。
- 触发条件：Action 仓库 tag 被劫持、lockfile 漂移、依赖安装脚本执行。
- 影响：恶意构建产物被推送到 GHCR/Pages；镜像没有可验证的来源证明。
- 修复：Action 全部固定 commit SHA；site 使用 `bun install --frozen-lockfile`；`persist-credentials:false`；启用 build provenance/attestation、cosign 或 SBOM；保护 release tag/Environment。

### M-6（中，开发/构建依赖）已知漏洞与单一 npm 镜像

- 证据：`bun audit --json --production` 在临时副本（根目录与 site）均返回 `{}`；全量 `bun audit --json` 报告根目录 `minimatch@9.0.9` 有 2 个 moderate（dev，来自 `vue-tsc`/`@vue/language-core`）；site 报告 `esbuild@0.21.5`、`vite@5.4.21`、`launch-editor` 等 dev/build 漏洞（含 high/moderate）。
- 依赖源：`bun.lock` 176 条、`site/bun.lock` 175 条，所有 351 个 tarball 均指向 `registry.npmmirror.com`；每条均有 `sha512-` 完整性哈希；无 git/file/http 依赖；项目自身无 `preinstall/postinstall/prepare` 脚本（仅 `esbuild`/`fsevents` 等上游 `hasInstallScript`）。
- 影响：生产运行时依赖当前未见已知漏洞；风险集中在开发机/CI 的 Vite 开发服务器、编辑器启动参数和构建链；单一第三方镜像存在可用性与信任集中风险（完整性哈希可防篡改，不能防锁文件本身被改）。
- 修复：升级 vite/vitepress/minimatch；CI 增加 `bun audit`；评估使用官方 registry 或内部镜像并保留 integrity；审阅 lockfile 变更。

### M-7（中/低）默认探针地址为明文 HTTP，token 可被窃听

- 证据：`.env.docker.example:22` 默认 `OHP_DEFAULT_PROBE_SERVER_URL=http://...:19114`；`deploy/bootstrap.sh:259-263` 自动生成 `http://<IP>:19114`；`deploy/install-probe.sh:471` 只要求 `http(s)://`。探针 token 作为 bearer 凭据上报。
- 影响：同网段攻击者可截获 token、伪造探针数据；结合 H-2，可进一步替换安装流量。
- 修复：默认 HTTPS；非 loopback 的 `http://` 直接拒绝或强告警；提供反向代理/TLS 文档；token 限权、轮换、绑定 host。

### M-8（中）systemd `ohpd.service` 以 root 运行且沙箱弱于探针

- 证据：`deploy/systemd/ohpd.service:9-11` 无 `User=`，`WorkingDirectory=/programs/one-host-pilot/backend` 硬编码；`:17-25` 只有部分 hardening，缺 `ProtectSystem=strict`、`ReadOnlyPaths=/`、`ProtectHome`、`CapabilityBoundingSet=`；`EnvironmentFile=/etc/ohp/ohpd.env` 的 0600 权限未由安装器强制。
- 影响：控制面进程若被 RCE，直接拥有宿主机 root 文件系统权限；环境文件权限错误会泄漏管理密钥。
- 修复：专用用户运行；`ProtectSystem=strict`、`ProtectHome=read-only`、`ReadOnlyPaths=/` + 必要 `ReadWritePaths`；`CapabilityBoundingSet=`；安装器 `install -m 600` 环境文件。

### L-1（低）管理登录限流信任可伪造的 `X-Forwarded-For`

- 证据：`deploy/docker/nginx.conf:50` 使用 `$proxy_add_x_forwarded_for`（保留客户端自带值）；`backend/internal/ohpd/admin_auth.go:337-345` 直接取首个 `X-Forwarded-For`，再取 `X-Real-IP`；限流在 `:418,506` 使用该 IP。
- 影响：攻击者可轮换伪造 XFF 绕过登录失败限流/污染审计日志；`X-Real-IP` 由 nginx 覆盖，影响较小。
- 修复：只信任已知代理并覆盖 XFF（`proxy_set_header X-Forwarded-For $remote_addr`），或只使用 `X-Real-IP`；对直连请求禁用代理头。

### L-2（低）bootstrap 参数未严格校验，可向 `.env` 注入额外行

- 证据：`deploy/bootstrap.sh:42-59` 对 `--dir/--probe-url/--tag` 只取 `$2`；`:268-299` 用未引号的 heredoc 写 `.env`，`:294` 写入 `OHP_IMAGE_TAG=${IMAGE_TAG}`。
- 触发条件：自动化调用时传入含换行的不可信参数（本机管理员权限场景）。
- 影响：可注入额外环境变量（例如覆盖镜像/探针地址），属低危配置注入。
- 修复：对 tag 使用 `^[A-Za-z0-9._-]+$`，URL 校验 scheme/host，目录拒绝换行；`.env` 值做白名单/转义。

### L-3（低）外部 IP 探测服务与 Nginx 信息暴露

- 证据：`deploy/bootstrap.sh:126-130` 调用 `api.ipify.org` / `ifconfig.me` 获取公网 IP；`deploy/docker/nginx.conf` 未设置 `server_tokens off`、HSTS/CSP 等安全头，`/install/` 在 Web 端口公开（`:91`）。
- 影响：安装阶段外联第三方（隐私/可用性）；Nginx 版本与错误页信息暴露；安装脚本公开本身可接受，但应明确边界。
- 修复：提供 `--public-ip` 参数或本地路由探测；`server_tokens off`；按需限制 `/install/` 来源；补充安全头。

## 3. 更新 / 发布链路补充

- `backend/internal/ohpd/config.go:33` 的 `DefaultUpdateCheckURL` 指向上游 GitHub Releases；`backend/internal/ohpd/update_handlers.go` 从 release JSON 取 tag，使用 `imageTagRe` 校验并 `ShellQuote` 拼脚本，未发现命令注入；但 `docker compose pull` 拉取的是可变的 `${OHP_IMAGE_TAG:-latest}` 镜像，未验证签名/digest（与 M-4 相关）。
- `update_handlers.go:149` 远程探针升级命令 `curl -fsSL "<url>/install/probe.sh" | sudo bash -s -- --upgrade-only`，继承 H-2 的校验失败开放/明文传输问题。
- 修复建议：更新检查与发布改用 fork 的仓库；发布镜像固定 digest 并附 cosign 签名/SBOM；远程升级使用签名脚本与校验。

## 4. 上游引用替换清单（共 67 处，20 个文件）

约定：`NEW_OWNER` = 你的 GitHub 用户/组织（例如 `XYW110`）；`NEW_DOCS` = `NEW_OWNER.github.io` 或自定义域名。**版权/许可证归属行不要盲目替换**，保留上游版权声明并另加 fork 说明，涉及双许可的条款请法务确认。

| 文件:行 | 原值 / 位置 | 建议 |
| :--- | :--- | :--- |
| `.github/ISSUE_TEMPLATE/config.yml:4,7` | `https://zhuandiliba.github.io/one-host-pilot/...` | 改为 `https://NEW_DOCS/one-host-pilot/...` |
| `.github/ISSUE_TEMPLATE/config.yml:10` | `https://github.com/ZhuAndiliba/one-host-pilot/blob/main/CONTRIBUTING_PLUGIN.md` | `https://github.com/NEW_OWNER/one-host-pilot/blob/main/CONTRIBUTING_PLUGIN.md` |
| `.github/ISSUE_TEMPLATE/plugin_proposal.yml:9` | 同上插件指南链接 | 同上 |
| `README.md:15,16,17,146,219,220,221,222` | 文档站域名（8 处） | `NEW_DOCS` |
| `README.md:54` | `raw.githubusercontent.com/ZhuAndiliba/.../bootstrap.sh` | `raw.githubusercontent.com/NEW_OWNER/...` |
| `README.md:78,79` | 上游 compose / `.env` raw 下载 | `NEW_OWNER` |
| `README.md:116` | `git clone https://github.com/ZhuAndiliba/one-host-pilot.git` | `NEW_OWNER` |
| `README.md:183,184,185` | `ghcr.io/zhuandiliba/one-host-pilot-*` | `ghcr.io/NEW_OWNER/one-host-pilot-*` |
| `README.md:206` | 上游 Issues 链接 | `NEW_OWNER` |
| `README.md:238` | 版权/项目归属 URL | 仅更新链接；保留原始版权声明 |
| `CONTRIBUTING.md:21` | 文档站域名 | `NEW_DOCS` |
| `CONTRIBUTING.md:110` | 双许可/版权归属中的 `ZhuAndiliba` | **保留原始归属**，新增 fork 说明；法务复核 |
| `backend/internal/ohpd/config.go:33` | `api.github.com/repos/ZhuAndiliba/one-host-pilot/releases/latest` | `repos/NEW_OWNER/one-host-pilot` |
| `backend/internal/ohpd/update_handlers_test.go:52,76,77,78,156,157` | 测试中的上游 repo/tag/镜像 | 改为 fork 后测试数据，保持测试与实现一致 |
| `deploy/bootstrap.sh:6` | 注释中的 `raw.githubusercontent.com/ZhuAndiliba/...` | `NEW_OWNER` |
| `deploy/bootstrap.sh:17` | `COMPOSE_RAW_URL` 上游 raw | `NEW_OWNER` + commit/校验 |
| `deploy/docker/README.md:34,62,63` | 上游 bootstrap / compose / env raw | `NEW_OWNER` |
| `deploy/docker/docker-compose.ghcr.yml:34,82,108` | `ghcr.io/zhuandiliba/one-host-pilot-{api,web,claude}` | `ghcr.io/NEW_OWNER/...` |
| `deploy/install-probe.sh:563,620` | `Documentation=https://github.com/one-host-pilot/one-host-pilot` | `https://github.com/NEW_OWNER/one-host-pilot` |
| `deploy/systemd/ohpd.service:3` | 同上错误 org | 同上 |
| `deploy/systemd/ohp-probe.service:3` | 同上错误 org | 同上 |
| `deploy/systemd/ohp-docker-ro-proxy.service:3` | 同上错误 org | 同上 |
| `site/.vitepress/config.mts:52,94` | GitHub 链接 | `NEW_OWNER` |
| `site/.vitepress/config.mts:143` | `Copyright © 2026 ZhuAndiliba/one-host-pilot` | 保留上游版权，追加 fork 版权/说明 |
| `site/.vitepress/theme/components/HomeLanding.vue:25,43,49,55,342,394,406` | GitHub repo / raw / issues / releases | `NEW_OWNER`（`GH_REPO` 常量优先） |
| `site/guide/quick-start.md:23,29,151,248,249,251` | 文档站 / 上游 raw / release tag | `NEW_DOCS` / `NEW_OWNER` |
| `site/guide/introduction.md:74,75,76` | 文档站 / GitHub / GHCR | `NEW_DOCS` / `NEW_OWNER` |
| `site/guide/development-and-mcp.md:22` | `ghcr.io/zhuandiliba/...` | `NEW_OWNER` |
| `src/components/layout/DemoToolbar.vue:44` | `github.com/ZhuAndiliba/.../releases/tag/...` | `NEW_OWNER` |
| `src/lib/demoMock.ts:4044` | `api.github.com/repos/ZhuAndiliba/.../releases/tag/...` | `NEW_OWNER` |
| `src/lib/demoMock.ts:4103,4104` | `ghcr.io/zhuandiliba/one-host-pilot-{api,web}` | `NEW_OWNER` |

补充：
- `.github/workflows/docker-publish.yml` 使用 `${GITHUB_REPOSITORY_OWNER,,}` 动态推送，无硬编码上游；fork 后会自动推到 `ghcr.io/NEW_OWNER/...`，但必须与 `docker-compose.ghcr.yml` 的镜像名同步。
- `bug_report.yml:34` 的 “ghcr.io latest” 是通用占位描述，无需替换；`src/lib/demoMock.ts` 中 `ghcr.io/ops-demo/*`、`ghcr.io/example/*`、`ghcr.io/nezhahq/*` 为演示/测试数据（共 6 处），不属于上游引用。
- 未发现 README 的 shields/badge 图片链接；现有均为文本链接。
- 若仓库改名（不再叫 `one-host-pilot`），还需同步 `site/.vitepress/config.mts:9` 的 `base`、`package.json:11` 的 `VITE_BASE` 与 Pages 路径。

## 5. 依赖供应链扫描结果

| 项目 | 结果 |
| :--- | :--- |
| 根目录 `bun audit --production`（临时副本） | `{}`，生产依赖无已知漏洞 |
| site `bun audit --production`（临时副本） | `{}`，生产依赖无已知漏洞 |
| 根目录全量 `bun audit` | `minimatch@9.0.9` 2 个 moderate（dev，经 `vue-tsc/@vue/language-core`） |
| site 全量 `bun audit` | `esbuild@0.21.5`、`vite@5.4.21`、`launch-editor` 等 dev/build 漏洞（含 high/moderate） |
| 锁文件完整性 | `bun.lock` 176 条、`site/bun.lock` 175 条，全部 `sha512-`；无缺失 |
| 依赖来源 | 351 个 tarball 全部 `registry.npmmirror.com`；无 git/file/http、无项目自身安装脚本 |
| Go | `go.mod` 直接依赖仅 `gorilla/websocket`、`jackc/pgx/v5`、`golang.org/x/crypto`；`go.sum` 17 个模块；无 `replace`/可疑模块 |
| Go 动态解析 | `GOPROXY=off go list -m all` 因模块缓存为空未能完成（未安装依赖）；结论仅基于 `go.mod/go.sum` 静态检查 |
| npm audit | 仓库只有 `bun.lock`、无 `package-lock.json`；未运行 npm audit，未生成 lock/未安装依赖 |

## 6. Git 历史审计

- HEAD `f153935`；70 个提交；作者：andiliba（63）、miyling（6）、Bingnan Wang（1）；仅 `main`/`origin` refs，无本地 tag、无 submodule、无 LFS、无 `.gitattributes`。
- 历史秘密扫描：`BEGIN ... PRIVATE KEY`、base64 PEM、`AKIA`、`ghp_`、`github_pat_`、`xox[baprs]-`、`AIza`、`sk-`、JWT/URL 凭据模式均未发现**生产**密钥；命中仅出现在测试/演示文件（`backend/internal/btpanel/*_test.go`、`backend/internal/ohpd/settings_test.go`、`src/lib/demoMock.ts` 等），为占位/脱敏用的假 PEM。
- 当前树没有 `*.pem/*.key/*.p12/*.env` 等敏感文件；`.env.docker.example` 仅为模板；`.gitignore` 已排除 `.env*`、`data/`、私钥。
- 当前树仅 3 个可执行文件：`deploy/bootstrap.sh`、`deploy/docker/api-entrypoint.sh`、`deploy/install-probe.sh`；无 ELF/PE/ZIP/GZIP 文件头；历史最大 blob 均约 340–417 KB（截图与 `src/lib/demoMock.ts`），未发现可疑二进制。
- 已删除文件仅为 Vue/TS 源文件与样式；无删除的 `.env`/私钥/数据库转储。提交信息/作者/时间未见异常；无后门类提交。
- 唯一“名字混淆”的 runner 共享密钥变量（compose 中的 `OHP_...`）仅用于 `ohp-api` ↔ `ohp-claude` 内部鉴权，代码未发现外传、生成或后门逻辑；**不是后门**。

## 7. 已检查无问题清单

- [x] `deploy/docker/api-entrypoint.sh`：`exec "$@"` 无命令注入；`ssh-keygen -N ""` 为设计所需；密钥目录 700、私钥 600、公钥 644、known_hosts 600；未发现外传。
- [x] `deploy/docker/nginx.conf`：`/api/` 与 `/install/` 路由明确；探针端口 `probeMux` 仅注册 health/report/install（`backend/internal/ohpd/server.go:293-297`），管理 API 未暴露在 19114；WebSocket/SSE 关闭 buffering；未发现认证绕过/路径穿越。
- [x] `deploy/install-probe.sh`：token 仅写入 `/etc/ohp/probe.env` 0640，临时目录 `mktemp` + trap 清理；未 `source` 不可信文件；未发现 `eval`/`base64 -d`/`/dev/tcp`/`nc`；systemd 探针单元有 `ProtectSystem=strict`、`ReadOnlyPaths=/`、`NoNewPrivileges`、`CapabilityBoundingSet=`。
- [x] compose：PostgreSQL 未发布宿主机 5432；`ohp-web` `read_only`；`ohp-api`/`ohp-claude` `cap_drop: ALL` + `no-new-privileges`；数据卷仅挂载 `data/`；`env_file` 可缺省（已列 S-1 风险）。
- [x] `.dockerignore` 排除 `.git`、`.env*`、`data/`、私钥与日志；`.gitignore` 排除 `.env*`、`data/`、`*.pem/*.key`；未发现 `.env` 被提交。
- [x] 项目自身 `package.json` 无 `preinstall/postinstall/prepare`；无 git/file/http 依赖；Dockerfile 前端使用 `bun install --frozen-lockfile`。
- [x] Go 依赖数量小、来源集中、无 replace；`go.sum` 完整。
- [x] CI 未使用 `pull_request_target`；`docker-publish` 仅 `contents: read` + `packages: write`；`pages` 仅 `pages/id-token`；未发现把 `GITHUB_TOKEN` 回显/写入日志。
- [x] `update_handlers.go` 的 release tag 经 `imageTagRe` 校验且拼 shell 时使用 `ShellQuote`；未发现命令注入（镜像签名缺失另见 M-4）。
- [x] 当前树无 ELF/PE/ZIP/GZIP；`site/public` 图片文件头均为合法 JPEG；无隐藏可执行载荷。
- [x] 无 `.gitmodules`、无 LFS、无 submodule、无 Git notes/stash；审计开始时工作树无已跟踪改动（仅未跟踪 `.codegraph/`）。

## 附录 A. 审计期间工作树并发修改（非本审计产生）

- `git status` 在审计后段显示 4 个已跟踪文件被修改：`backend/internal/ohpd/admin_auth.go`（+41/-14）、`claude_break_glass.go`（+2/-1）、`claude_handlers.go`（+5/-1）、`claude_tools.go`（+11/-3）；文件 mtime 为 `2026-12-15 23:00:42–23:01:04`。
- 本审计全程只读，未执行任何编辑/恢复操作；这些修改应为并发的主会话或其他进程产生。
- 其中 `admin_auth.go` 的改动新增 `isTrustedProxyRequest`、改为取 XFF 最右侧并限制私有/环回代理，**若提交将修复本报告 L-1**；其余为 Claude 急停/权限与只读路径加固。它们不在本次部署/供应链审计范围内，未做完整复审。
- 建议：提交前单独审查这批改动并运行后端测试，避免与审计基线 HEAD 混淆。

## 8. 建议优先级

1. 立即修复 S-1/H-1：管理密钥 fail-closed + 拒绝示例占位值；重新生成所有已部署实例的密钥。
2. 立即修复 H-2：探针安装校验改为 fail-closed，强制 HTTPS 并签名清单；审计已安装节点。
3. 替换 H-3 的全部上游 URL，固定 fork commit/校验；重新生成 compose。
4. 修复 H-4 的 symlink 写入；检查已有 `authorized_keys` 是否被异常写入。
5. 处理 M-1/M-3/M-4/M-5：密钥传递、容器加固、镜像 digest、CI SHA/attestation。
6. 升级 dev 依赖并建立 `bun audit` + Dependabot/Renovate 流程。
