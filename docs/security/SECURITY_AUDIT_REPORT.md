# OH Pilot 自建安全审计报告与问题台账

- 审计日期：2026-12-15 ~ 2026-12-16
- 仓库基线：`f153935`（上游 `ZhuAndiliba/one-host-pilot` 的 `v0.6.0` 快照）→ fork `XYW110/one-host-pilot`
- 审计方式：4 路并行静态审计（后端核心 / AI·证书·插件 / 前端·Runner·站点 / 部署·供应链·Git 历史）+ 依赖漏洞扫描 + 容器镜像构建与扫描 + 运行时接口验证与外联抓包
- 详细原始报告（保留完整证据 `文件:行号`）：
  - [backend-core.md](audits/backend-core.md)
  - [backend-ai-plugins.md](audits/backend-ai-plugins.md)
  - [frontend-runner.md](audits/frontend-runner.md)
  - [deploy-supplychain.md](audits/deploy-supplychain.md)

## 一、总体结论

1. **未发现有意植入的后门**：没有隐藏账号、隐藏免鉴权路由、硬编码生产凭据、向陌生域名/IP 回传数据的代码；Git 历史 70 个提交、3 位作者，未发现真实私钥/云密钥/可疑二进制（命中均为测试占位 PEM）。
2. **发现并修复了多处真实可被利用的安全问题**，重点包括：AI 只读命令 `sed` 任意命令执行、只读白名单含可写命令、写审批与急停竞态、`X-Forwarded-For` 伪造绕过限流与 PBKDF2 无速率限制、探针安装校验 fail-open 与符号链接任意文件写入、管理密钥留空退化为无鉴权、Runner 未鉴权可被畸形 URL 打崩、前端静态响应缺少 CSP 等。
3. **发布产物已改为全部自建产物**：Dockerfile 固定官方基础镜像版本 + manifest digest，支持国内镜像源；CI 推送到 Docker Hub `baofengzhongdeni/one-host-pilot-{api,web,claude}` 并创建 GitHub Release（探针/脚本/校验和）；仓库内上游链接、更新检查地址、compose 镜像已替换为 `XYW110`（GitHub）/ `baofengzhongdeni`（Docker Hub）。
4. **剩余风险已逐条登记**（见第四节），主要为需要产品交互或上游修复才能彻底解决的项目，不阻塞自建镜像使用。

## 二、修复台账（已落地）

### 后端核心
| 编号 | 级别 | 问题 | 状态与修复 |
|---|---|---|---|
| C-01 | 严重 | `OHP_ADMIN_KEY` 为空/DEMO 占位时容器以无鉴权模式对外 | **已修复**：`deploy/docker/api-entrypoint.sh` 强制校验密钥，空值或占位值直接退出（78）；仅显式 `OHP_ALLOW_NO_AUTH=1` 可豁免；`.env.docker.example` 重写为安全模板；compose 透传该开关 |
| H-01 | 高 | 信任 `X-Forwarded-For` 首值绕过登录/破窗限流；限流表无上限 | **已修复**：`admin_auth.go` 仅对 loopback/私网代理信任转发头，取最右侧可信 IP；`nginx.conf` 改为覆盖 `X-Forwarded-For $remote_addr`；限流表增加 4096 条上限与全局清理 |
| H-02 | 高 | 错误管理密钥请求触发无速率限制 PBKDF2 | **已修复**：所有 Header/Bearer 密钥校验接入同一限流器，失败计数、超限返回 429 |
| H-03 | 高 | SSH 主机密钥 TOFU（accept-new）首次连接可被中间人 | **残余风险**：未改动 TOFU 流程（无指纹确认 UI）；建议后续增加登记指纹校验，见第四节 |
| H-04 | 高 | 自升级目标 tag 未在省略路径二次校验，进入 root `sed` 脚本 | **已修复**：`update_handlers.go` 对解析结果统一 `imageTagRe` 校验；更新检查源已改为 `XYW110/one-host-pilot`；镜像签名/digest 固定列残余改进 |
| H-05 | 高 | 探针安装校验和缺失时 fail-open；Token 走 argv | **部分修复**：`install-probe.sh` 校验清单/条目缺失一律失败退出；Token 改由 stdin 脚本首行非导出变量传递（测试已更新）；仍保留 `--insecure` 与 HTTP 分发说明，后续可强制 HTTPS/签名 |
| M-01 | 中 | 探针 Token 出现在 SSH/远端命令行 | **已修复**：Token 从 argv 移除，通过 stdin 首行传入安装脚本，测试断言 argv 中不得出现；输出脱敏保留 |
| M-02 | 中 | CORS 通配 + 凭证回显；WS 接受 X-Forwarded-Host/通配 | **已修复**：通配来源不再回显 `Allow-Credentials`；WS 仅允许同 Host 或显式白名单，忽略 `X-Forwarded-Host` 与 `*` |
| M-03 | 中 | 会话无服务端撤销、7 天 TTL、Secure 依赖转发头 | **部分修复**：`X-Forwarded-Proto` 仅在可信代理下生效；无状态会话撤销未改造（残余） |
| M-04 | 中 | 审计日志 actor / viaConfirmation 客户端可控 | **残余风险**：属于审计模型设计，需服务端绑定登录身份后统一改造；已登记 |

### 后端 AI 工具链 / 证书 / 插件
| 编号 | 级别 | 问题 | 状态与修复 |
|---|---|---|---|
| F1 | 严重 | `sed` 只读白名单可用 `e/w` 等执行任意命令（RCE） | **已修复**：新增白名单式 `validateSedReadOnlyScript` 解析器，仅允许 p/d/q/s/y 等只读命令，拒绝 w/W/e/r/R/a/i/c/花括号与未知脚本语法；测试通过 |
| F2 | 高 | 只读白名单含 `mount/swapon/dmesg/ethtool/hostname/date/...` 等可改状态命令 | **已修复**：移出简单命令表并逐条实现只读参数校验；`ls/stat/file/du` 绝对路径限制到安全只读根 |
| F3 | 高 | 全局写急停不终止在途运行/待审批；审批后不复核；审批放行无 kill switch 拦截 | **已修复**：开启 kill switch 时立即撤销破窗、取消全部在途运行与待审批；审批通过/工具派发前二次复核 kill switch 与主机授权等级（修复了过程中的锁重入死锁，Go 全量测试通过） |
| F4 | 高 | 只读根包含 `/proc`、`/sys`、`/tmp`，`curl` 允许 `file://` 与 `@文件` 读取 | **已修复**：移除危险根目录，仅保留安全 proc 文件与 `/proc/net`；`curl` 仅允许 http/https，禁止 cookie/netrc/上传/输出文件与 `-H @file` |
| F5 | 高 | 授权等级降级/变更不撤销破窗与调试窗口 | **已修复**：主机策略 tier 发生变化时在锁内撤销破窗、清空调试/破窗字段（保留破窗原有可用性语义，回归测试通过） |
| F6 | 中 | `extractClientIP` 伪造（同 H-01） | **已修复** |
| F7 | 中 | Claude API BaseURL 无 SSRF 限制、跨源重定向可能转发 `x-api-key` | **已修复**：claudeapi 传输层拦截 metadata/link-local/unspecified 地址（含 DNS 解析后校验），禁止 URL 内嵌凭据，跨源重定向直接拒绝 |
| F8 | 中 | ACME DirectoryURL 可访问回环/内网 | **残余风险**：内网 ACME 测试/step-ca 场景仍被允许；需按部署增加 allowlist 开关后收紧 |
| F9 | 中 | 测试连接 BaseURL 可 SSRF 并回显上游片段 | **部分修复**：复用 claudeapi 的 metadata/link-local 拦截与禁重定向；本地/私网中继仍允许（自托管合法场景） |
| F10 | 中 | Runner 未配置共享密钥时降级为无鉴权请求 | **已修复**：后端健康检查/运行/取消/删除请求均要求非空 Runner 密钥并发送 `X-OHP-Runner-Secret`；Runner 侧原本已 fail-closed；Docker 内网仍为 HTTP（已说明） |
| F11-F18 | 低/提示 | `scopeHostId` 归属校验、宝塔 HTTP 明文、无状态 MCP 策略、动态 SQL、单主密钥等 | **部分修复**：btpanel/DNS provider 增加重定向禁止（F12/F13）；`breakGlassCommands` 撤销时删除 map 条目（F14）；其余已登记，详见原始报告 |

### 前端 / Claude Runner / 站点
| 编号 | 级别 | 问题 | 状态与修复 |
|---|---|---|---|
| H-1 / H-1b | 高 | Runner 畸形 URL / 非法 decodeURIComponent 使进程退出（未鉴权 DoS） | **已修复**：统一 `handleRequest` 异常兜底与安全 URL 解析，cancel/session 解码捕获异常返回 400；Runner 7 项测试全部通过 |
| M-1 | 中 | OpenAI 桥无上游连接超时 | **已修复**：上游请求增加 120s 头/连接超时 AbortController 控制 |
| M-2 | 中 | 响应体与 SSE 行/总量无上限可 OOM | **已修复**：错误体 16KiB、JSON 8MiB、SSE 单行 2MiB/总量 32MiB 硬上限 |
| M-3 | 中 | 运行并发/时长/runId 竞态 | **已修复**：最大并发（默认 8，可配 `OHP_CLAUDE_MAX_RUNS`）、最大时长（默认 30min）、pending runId 预占、自动终止定时器 |
| M-4 | 中 | 子进程环境变量黑名单清理 | **已修复**：改为显式白名单，仅传递必要 PATH/代理/证书等变量；不再继承其他容器秘密 |
| M-5 | 中 | Runner baseUrl/mcpUrl 可任意出站 | **已修复**：仅允许 http/https、禁止内嵌凭据与 metadata/link-local 主机，上游 fetch `redirect: 'error'` |
| M-6 | 中 | 前端静态响应缺少安全头 | **已修复**：nginx 增加 CSP（含内联主题脚本 SHA-256 白名单）、`X-Frame-Options DENY`、`nosniff`、`Referrer-Policy`、`Permissions-Policy`、隐藏版本号；实测响应头生效 |
| L-1 | 低 | 更新 `releaseUrl` 未校验协议直接绑定 href | **已修复**：两处更新组件仅允许 `https:` URL |
| L-2 | 低 | 鉴权状态检查失败时 UI fail-open | **已修复**：失败时按未认证处理（fail-closed） |
| L-4 | 低 | 终端链接插件允许任意 URL | **已修复**：仅允许 http/https 并以 `noopener,noreferrer` 打开 |
| L-6 | 低 | 日志脱敏仅替换完整字面量 | **已修复**：增加 Bearer、`sk-*`、`x-api-key`/Authorization/api_key 形状脱敏 |
| L-7 | 低 | Actions 使用可移动 tag | **已修复**：全部 12 个 Action 锁定到经 GitHub API 核对的 commit SHA |
| L-8 | 低 | Vite 开发服务器监听 0.0.0.0 | **已修复**：改为 `127.0.0.1` |
| L-3/L-5 | 低 | 站点访问 GitHub API 暴露访客 IP；Runner `/health` 仍公开 cliVersion | **残余/接受**：仅版本号/公开仓库元数据，已登记 |

### 部署 / 供应链 / Git 历史
| 编号 | 级别 | 问题 | 状态与修复 |
|---|---|---|---|
| S-1 | 严重 | 空管理密钥关闭鉴权 | **已修复**（同 C-01） |
| H-1 | 高 | 示例占位密钥可直接生效 | **已修复**：重写 `.env.docker.example`，所有密钥要求现场生成；entrypoint 拒绝已知占位值 |
| H-2 | 高 | 探针安装校验 fail-open | **已修复**（同 H-05） |
| H-3 | 高 | bootstrap/文档/更新源指向原作者上游 | **已修复**：全仓 16 个文件替换为 `XYW110`（GitHub）/ `baofengzhongdeni`（Docker Hub）；bootstrap 参数增加端口/路径/tag/probe-url 严格校验；发布物支持 jsDelivr 与 GitHub Release |
| H-4 | 高 | `--ssh-pubkey` 跟随符号链接写 `authorized_keys` | **已修复**：安装脚本拒绝 home/.ssh/authorized_keys 为符号链接以及非普通文件 |
| M-1 | 中 | Token 走 argv | **已修复**（同 M-01） |
| M-3 | 中 | 容器加固缺口 | **部分修复**：保留原有 `cap_drop: ALL`/`read_only`/`no-new-privileges`，镜像改为非 root 运行（claude 已是 claude 用户；backend/web 仍以原运行方式，残余）/基础系统升级；已登记 root 运行残余 |
| M-4 | 中 | 基础镜像/Claude Code/Go 依赖未锁版本与漏洞 | **已修复**：全部官方基础镜像按 manifest digest 锁定；`golang:1.26.12-alpine` 修复 Go stdlib CVE；`@anthropic-ai/claude-code` 锁定 `2.1.347`；Go 依赖升级 `x/crypto v0.56.0`、`x/text v0.41.0`、`pgx v5.9.2` |
| M-5 | 中 | CI Action 未锁 SHA，缺少 attestation/SBOM | **已修复**：Docker 发布工作流重写为 Docker Hub + 多架构 + `provenance/sbom` 开启 + GitHub Release 附件 `SHA256SUMS.txt`；Action 全部锁定 SHA |
| M-6 | 中 | 已知依赖漏洞 | **部分修复**：Go 扫描 0 可达漏洞；`bun audit` 仍余 2 个 dev 依赖 moderate（`minimatch` via `vue-tsc`），待上游/升级 devDeps |
| L-1/L-2 | 低 | XFF 限流伪造；bootstrap 参数注入 | **已修复**（XFF 同 H-01；参数校验同 H-3） |

## 三、验证结果与证据

- **Go 单元测试**（Linux 容器 `golang:1.26.12-alpine`，挂载工作区）：`go test ./...` **全部通过**。
- **Go 漏洞扫描**：
  - 修复前 `govulncheck`：Go 标准库 + `x/crypto v0.37.0` + `x/text v0.24.0` + `pgx v5.7.5` 共报 35 项漏洞。
  - 升级后（`GOTOOLCHAIN=go1.26.12`）：`No vulnerabilities found`（0 个可达漏洞；0 imports；仅 1 个未被调用的模块级告警）。
- **前端**：`bun run build`（`vue-tsc --noEmit && vite build`）通过；`bun test tests` 9/9 通过；`bun audit` 报告 2 个 moderate（仅开发依赖）。
- **Runner**：Linux 容器 `node:22-slim` 下 `node --test deploy/claude-runner/server.test.mjs` 7/7 通过；`node --check` 通过。
- **镜像构建**（本机经 `docker.m.daocloud.io`）：`baofengzhongdeni/one-host-pilot-api:audit`、`-web:audit`、`-claude:audit` 均构建成功（多阶段、固定 digest）。
- **镜像扫描（Trivy，HIGH/CRITICAL）**：
  - `api`：0 HIGH / 0 CRITICAL（升级至 alpine:3.24 + `apk upgrade` 后）
  - `web`：0 HIGH / 0 CRITICAL（升级至 nginx:1.29-alpine + `apk upgrade` 后）
  - `claude`：0 CRITICAL / 22 HIGH（主要来自 Debian bookworm 基础系统与 `@anthropic-ai/claude-code` 自带 npm 依赖 `node-tar`/`cross-spawn`；已执行 apt upgrade 与 npm@latest，剩余为上游未修复项，列为残余风险）
- **运行时验证**（发布 compose + `audit` 镜像栈，4 容器全部 healthy）：
  - Web `/healthz` 200；安全响应头（CSP、XFO、nosniff、Referrer-Policy、Permissions-Policy）均存在，`Server: nginx` 不暴露版本。
  - API `/api/v1/health` 200（db ok）；未认证 `GET /api/v1/hosts` → 401；带 `X-OHP-Admin-Key` → 200。
  - 空 `OHP_ADMIN_KEY` 启动：容器拒绝启动，exit 78（fail-closed）。
  - **外联抓包**（tcpdump sidecar，共享 ohp-api 网络命名空间）：执行健康检查、主机列表、onboarding 状态与 `update-check?refresh=1` 后，唯一外联目标为 `20.205.243.168:443`（`api.github.com`，更新检查）；无其他外部 IP/域名流量，无原作者上游连接。

## 四、残余风险与后续建议

1. **SSH 主机密钥 TOFU**（H-03）：首次连接仍自动信任主机密钥。建议增加“登记主机时展示/确认指纹 + 变更告警”，然后切换为 `StrictHostKeyChecking=yes`。
2. **自升级无镜像签名/digest 校验**（H-04 残余）：当前依赖自有 Docker Hub 账号与 tag 校验；建议为镜像启用 cosign 签名，并在升级脚本中校验签名/digest。
3. **探针分发仍支持 HTTP/`--insecure`**（H-05 残余）：对公网主控应配置 HTTPS（`.env.docker.example` 默认已给出 https 示例），后续可默认拒绝非 loopback HTTP。
4. **会话撤销/审计可信度**（M-03/M-04）：会话仍为 7 天无状态 HMAC Cookie；审计 actor/viaConfirmation 仍由请求体提供。建议后续引入服务端会话表与登录身份绑定。
5. **ACME 内网端点/本地 AI 中继 SSRF 面**（F8/F9）：为兼容自托管内网中继/step-ca 未完全禁止私网地址，仅拦截 metadata/link-local 并禁止跨源重定向；可通过环境变量白名单进一步收紧。
6. **Claude 镜像基础系统 CVE**（Trivy 22 HIGH）：Debian bookworm 未修复项 + Claude Code npm 依赖；容器已 `cap_drop: ALL`、`no-new-privileges`，建议定期重建镜像并跟踪上游。
7. **前端开发依赖**：`vue-tsc` 链上 `minimatch` 2 个 moderate，不影响生产运行时；升级 `vue-tsc`/devDependencies 后清零。
8. **容器仍以 root 运行的 api/postgres**：受 `cap_drop: ALL` 与网络隔离缓解；若挂载卷权限允许可进一步切换非 root。
9. **systemd 宿主服务**：`ohpd.service` 在本机直装模式下仍以 root 运行且沙箱较弱；推荐使用 Docker 部署（本仓库默认路径）。
10. **发布前配置**：需在 GitHub 仓库 Secrets 配置 `DOCKERHUB_USERNAME`、`DOCKERHUB_TOKEN`，并推送 `v*` tag 触发镜像推送与 Release；Docker Hub 需先创建 3 个公开仓库 `baofengzhongdeni/one-host-pilot-{api,web,claude}`。
