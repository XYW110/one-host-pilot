# OH Pilot 后端核心安全审计报告

- 项目：One-Host Pilot（OH Pilot）0.6.0
- 审计对象：`backend/cmd/ohpd/main.go`、`backend/cmd/ohp-probe/main.go`、`backend/cmd/ohp-docker-ro-proxy/main.go`、`backend/internal/ohpd/` 核心文件、`backend/internal/db/`、`backend/internal/probe/`、`backend/internal/protocol/`
- 方式：只读代码审计（codegraph + 源码逐行核对），未修改源码、未构建、未运行动态测试
- 说明：本报告基于静态代码证据；标记“待验证”的项目需要动态或部署配置确认

## 一、结论摘要

未发现明确的“硬编码后门账号/隐藏免鉴权路由/回传外网数据”类故意后门。主要风险集中在：

1. 管理员鉴权可退化为 `none`（未配置密钥/invalid onboarding），以及 DB 读取失败时的 fail-open；
2. 登录限流/IP 判定信任 `X-Forwarded-For`，可绕过限流并造成内存增长；错误密钥请求触发无速率限制的 210k 次 PBKDF2，可 CPU DoS；
3. SSH 首次连接 TOFU（`accept-new`），自升级与探针安装/升级链路缺少固定信任根与强制校验；
4. 次要问题：远端安装令牌进入命令行、CORS/WS Origin 策略、审计字段可伪造、compose 路径来自容器标签、探针命令行采集敏感信息等。

## 二、发现清单

### 【严重】

#### C-01 管理鉴权可降级为“无鉴权”，且首次引导可被未授权接管
- 严重级别：严重（依赖部署配置）
- 位置：
  - `backend/internal/ohpd/admin_auth.go:156-174`（`env`/`db`/`none` 三种来源；两者皆空返回 `none`）
  - `backend/internal/ohpd/admin_auth.go:388-390`（`adminAuthEnabled()` 为 false 时直接放行全部路由）
  - `backend/internal/ohpd/admin_auth.go:407-414`（未启用鉴权时登录接口直接返回已认证）
  - `backend/internal/ohpd/onboarding_handlers.go:151-237`（`PUT /api/v1/onboarding/config` 可写入新管理密钥；仅在 `cur.CompletedAt != nil && adminAuthEnabled()` 时才要求旧密钥）
  - `deploy/docker/docker-compose.ghcr.yml:43`（`OHP_ADMIN_KEY: ${OHP_ADMIN_KEY:-}` 默认空）
  - `.env.docker.example:16`（占位弱密钥 `ohp_replace_with_strong_admin_key`）
- 关键代码：
  ```go
  source, _, _ := s.activeAdminKeySource()
  return source != "none"
  ...
  if !s.adminAuthEnabled() || isPublicRouteWithoutAdminAuth(r) {
      next.ServeHTTP(w, r)
      return
  }
  ```
- 触发条件：部署时 `OHP_ADMIN_KEY` 为空且数据库 `admin_key_hash` 为空（或直接照搬示例占位密钥）。官方安装脚本会随机生成 `OHP_ADMIN_KEY`（`README.md:69`），但直接使用 compose/自写 env 时默认空。
- 影响：所有管理 API（主机执行、Docker/UFW/systemd 操作、SSH 配置、Web 终端 WS、自升级、插件设置、MCP）无鉴权；获取实例的任意访客可通过 onboarding 接口为自己设置管理密钥，形成首次引导接管。受信部署下 `OHP_SECRET_KEY` 可能仍为空，会话签名种子退化为 `activeFingerprint`。
- 修复建议：启动时若 env key 与 DB hash 均不存在则拒绝启动（或强制只监听 127.0.0.1 + 一次性 bootstrap token）；引导设置密钥必须携带安装脚本生成的 bootstrap 凭证/仅本机来源；移除示例中的可复制弱占位值并在加载时拒绝；对 `none` 模式给 UI/日志显著告警。

### 【高】

#### H-01 登录限流与审计 IP 可被 `X-Forwarded-For` 伪造；限流表无上限
- 严重级别：高
- 位置：`backend/internal/ohpd/admin_auth.go:337-343`、`admin_auth.go:418-441`、`admin_auth.go:36-47`、`admin_auth.go:77-84`；`deploy/docker/nginx.conf` 使用 `$proxy_add_x_forwarded_for` 透传客户端头
- 关键代码：
  ```go
  if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
      first := strings.TrimSpace(strings.Split(xff, ",")[0])
      if first != "" { return first }
  }
  ...
  ip := extractClientIP(r)
  if s.loginLimiter.isLimited(ip, now) { ... }
  ...
  s.loginLimiter.recordFailure(ip, now)
  ```
- 触发条件：未认证攻击者访问公开的 `POST /api/v1/auth/login`，每次轮换 `X-Forwarded-For` 首值。
- 影响：绕过“10 次/5 分钟”限流进行在线爆破；审计日志来源 IP 伪造；每次失败写入 `failures[随机构造IP]`，旧条目不会全局清理，可造成内存持续增长（DoS）。
- 修复建议：仅信任受控代理（按 `RemoteAddr` 来自代理网段才读 XFF，并取最右侧可信跳）；默认直接用 `RemoteAddr`；限流表增加容量上限/LRU 与全局定期清理；审计使用同一可信 IP 解析函数。

#### H-02 错误管理员密钥请求触发无速率限制的 PBKDF2（CPU DoS + 爆破）
- 严重级别：高
- 位置：`backend/internal/ohpd/admin_auth.go:296-299`（Header 入口）、`admin_auth.go:195-203`（`verifyAdminKey` 调 `verifyAdminKeyHash`）、`admin_auth.go:29`（`adminKeyHashIterations = 210000`）、`admin_auth.go:407-441`（登录限流仅覆盖登录接口）
- 关键代码：
  ```go
  if headerKey := strings.TrimSpace(r.Header.Get(HeaderAdminKey)); headerKey != "" {
      if s.verifyAdminKey(headerKey) { return true, nil }
  }
  ...
  case "db":
      return verifyAdminKeyHash(dbHash, candidate)
  ```
- 触发条件：`db` 密钥来源时，向任意受保护路由发送带错误 `X-OHP-Admin-Key`（或 `Authorization: Bearer`）的请求；不经过 `loginLimiter`。
- 影响：每个请求消耗 210000 次 PBKDF2-HMAC-SHA256，单请求 CPU 成本高且无失败限速，可拖垮 ohp-api；同时绕过登录限流尝试 DB 管理密钥。
- 修复建议：为所有管理密钥校验入口统一限速/熔断（按可信 IP + 全局失败预算）；校验前先查有效会话 Cookie；限制每次请求仅允许一种凭据格式；错误密钥计数纳入审核与封禁。

#### H-03 SSH 主机密钥采用 TOFU（`accept-new`），首次连接可被中间人
- 严重级别：高
- 位置：`backend/internal/ohpd/ssh_executor.go:248-260`（`-o StrictHostKeyChecking=accept-new` + 调用 ssh CLI）、`backend/internal/ohpd/ssh_client.go:221-264`、`ssh_client.go:336`（Go 客户端 TOFU 回写 known_hosts）
- 关键代码：
  ```go
  "-o", "StrictHostKeyChecking=accept-new",
  "-o", "UserKnownHostsFile=" + e.KnownHostsPath,
  ...
  // Unknown host key -> TOFU accept-new: persist atomically with 0600 permissions.
  ```
- 触发条件：首次通过面板连接新主机（或 known_hosts 被清空）时，攻击者位于 ohp-api 与目标主机之间。
- 影响：首次握手使用攻击者主机密钥时自动信任并写入 known_hosts，后续所有 SSH 执行/终端/探针安装流量可被中间人劫持/篡改，且主机身份被永久污染。
- 修复建议：主机登记阶段显式录入/展示主机指纹并人工确认；执行连接默认 `StrictHostKeyChecking=yes`，只有用户在受信流程确认指纹后才加入 known_hosts；提供指纹校验与变更告警。

#### H-04 自升级信任链缺失，远端 tag 未二次校验即进入 root sed 脚本
- 严重级别：高
- 位置：`backend/internal/ohpd/update_handlers.go:694-701`（请求显式 tag 才经过 `imageTagRe`）、`update_handlers.go:733-742`（省略时直接取 `rel.LatestVersion` 生成脚本）、`update_handlers.go:538-543`（sed 内插值）、`backend/internal/ohpd/config.go:33`（默认更新源）
- 关键代码：
  ```go
  if targetTag == "" {
      rel := s.fetchLatestRelease(r.Context(), false)
      targetTag = rel.LatestVersion   // 未再过 imageTagRe
  }
  ...
  if [[ -f "${ENV_FILE}" && -n "${TARGET_TAG}" ]]; then
    ...
    sed -i "s|^OHP_IMAGE_TAG=.*|OHP_IMAGE_TAG=${TARGET_TAG}|" "${ENV_FILE}"
  ```
- 触发条件：更新检查响应（GitHub API 或配置的 `OHP_UPDATE_CHECK_URL`）被篡改/不可信；或 GitHub 上游仓库/网络被劫持；省略 `targetTag` 的自升级路径。
- 影响：自升级脚本在目标主控以 root/sudo 运行，无镜像签名或 digest 固定校验；`TARGET_TAG` 含 `|`/`&`/换行等字符时破坏 sed 表达式，特定环境下可能注入 sed/GNU 扩展命令执行（具体利用需结合响应可控性验证，标记“待验证”）；同时将主控升级绑定到外部 GitHub 源。
- 修复建议：所有 tag 来源统一做严格 `imageTagRe` 校验并禁止 sed 插值（改为环境变量 + 安全重写文件）；镜像固定 digest 并校验 cosign/签名或内置校验和；支持离线/自托管更新源并校验 TLS/签名；仅在人工确认后允许切换更新源。

#### H-05 探针安装/分发链路缺少固定信任根（根脚本与二进制可被替换）
- 严重级别：高
- 位置：`deploy/install-probe.sh:302-316`（无 manifest/缺条目时跳过校验）、`deploy/install-probe.sh:504-514`（manifest 与二进制同源下载，失败仅 warn）、`deploy/install-probe.sh:496-498`（`--insecure` / curl）、`backend/internal/ohpd/ssh_executor.go:90-111`（允许 `http://`）、`.env.docker.example:22`（示例 `http://your-master-ip:19114`）
- 关键代码：
  ```bash
  if [[ "${HAS_SUMS}" -ne 1 ]]; then return 0; fi
  ...
  log_warn "No checksum entry for ${artifact} in sha256sums.txt; skipping verification for this file."
  return 0
  ...
  log_warn "sha256sums.txt unavailable ... proceeding without checksum verification."
  ```
- 触发条件：网络路径可被劫持（示例默认 http 明文）、镜像/分发自托管未启用 TLS，或 `/install/bin` 文件被替换；curl|bash 以 root 安装。
- 影响：中间人或分发内容污染可让任意节点以 root 执行恶意探针/代理脚本；校验和与二进制来自同一未认证通道，且缺失时 fail-open。
- 修复建议：探针分发强制 HTTPS（拒绝非 loopback 的 http）；对安装脚本和二进制提供独立签名（内置公钥验签）或发布页固定哈希；manifest 缺失/条目缺失应失败退出；移除 `--insecure` 默认引导说明或警告。

### 【中】

#### M-01 远端安装探针令牌出现在 SSH/远端 bash 命令行
- 位置：`backend/internal/ohpd/ssh_executor.go:1312-1332`、`ssh_executor.go:248-260`
- 证据：`installFlags` 包含 `--server ... --token <token> ...`（使用 `ShellQuote(cred.Token)`），随后 `remoteCmd` 作为 ssh 参数传递，并在远端 `bash "$tmp" ...` 命令行展开。
- 影响：安装窗口内，本机（ohp-api 主机）及目标机其他本地用户可通过 `ps`/`/proc/<pid>/cmdline` 读取新签发的高权限探针令牌；令牌可伪造该主机上报，直到轮换。脚本 stdout 已做 `redactSecret`，但命令行未避免。
- 修复建议：通过 stdin/env 文件传递令牌（如 `cat` heredoc 到探针 env 文件后清理），禁止 argv 传秘密；安装完成后立即轮换或限制令牌有效期。

#### M-02 CORS 通配 + 凭证回显与 WebSocket Origin 规则
- 位置：`backend/internal/ohpd/server.go:1443-1472`、`backend/internal/ohpd/terminal_ws.go:135-170`
- 证据：配置含 `*` 时任意 `Origin` 都被回显并带 `Access-Control-Allow-Credentials: true`；WS 接受空 `Origin`，也接受与 `X-Forwarded-Host` 相等的 Origin；遍历 `CORSAllowedOrigins` 遇到 `*` 直接返回 true。
- 触发条件：运维将 `OHP_CORS_ORIGINS` 设为 `*`（示例默认是 localhost 白名单，默认较安全）；或反向代理透传客户端 `X-Forwarded-Host` 且攻击者能构造非浏览器请求。
- 影响：当配置为 `*` 且浏览器携带管理 Cookie 时，任意站点可跨域读取管理 API / 建立跨站 WebSocket（受 SameSite=Lax 一定缓解，但 `SameSite` 对同站子域与部分场景不足）；空 Origin 放行主要服务 CLI，但失去浏览器侧 CSRF/CSWSH 防线。
- 修复建议：明确禁止 `*` 与凭证同用；WS 对空 Origin 要求额外头令牌/显式 CLI 标志；不要将客户端可控 `X-Forwarded-Host` 作为同源来源；校验 Host 白名单。

#### M-03 会话不可服务端撤销，TTL 7 天，Secure 取决于转发头
- 位置：`backend/internal/ohpd/admin_auth.go:216-236`、`admin_auth.go:327-334`、`admin_auth.go:490`、`backend/internal/ohpd/config.go:25`
- 证据：Cookie 为 HttpOnly + SameSite=Lax，`Secure: isRequestHTTPS(r)` 信任 `X-Forwarded-Proto`；会话是无状态 HMAC 票据，登出仅清 Cookie/记审计，未维护撤销表；`DefaultSessionTTL = 168h`。
- 影响：Cookie 被窃取后可重放至过期（除非轮换管理员密钥使签名变化）；`X-Forwarded-Proto` 被伪造/代理错误时可导致缺 Secure 属性。
- 修复建议：加入会话 ID/jti 服务端可撤销（登出/改密全撤）；缩短 TTL 并滑动续期；仅在可信 TLS 终止代理后信任 proto，或由配置显式声明 HTTPS。

#### M-04 审计日志 actor / viaConfirmation / 来源 IP 客户端可控
- 位置：`backend/internal/ohpd/server.go:642-643`、`server.go:855-858`、`backend/internal/ohpd/settings_handlers.go:322-325`、`admin_auth.go:337-343`
- 证据：多个处理器直接取请求体 `req.Actor`，空则默认 `admin`；`viaConfirmation` 为请求布尔值无服务端挑战；审计来源 IP 来自可伪造的 XFF。
- 影响：审计记录不能作为可靠追责证据（冒充管理员/伪造确认/伪造 IP）；若业务以 `via_confirmation` 作为危险操作唯一门槛，则可被绕过。
- 修复建议：actor 由已认证主体生成（或受控映射），不接受客户端任意值；危险操作使用服务端一次性确认令牌/二次鉴权；IP 按 H-01 修复。

#### M-05 Compose 文件路径来源于容器标签，读/写任意 `.yml` 且跟随符号链接
- 位置：`backend/internal/ohpd/executor_docker.go:250-254`、`executor_docker.go:282-345`（从 `com.docker.compose.project.config_files` 标签解析）、`backend/internal/ohpd/ssh_executor.go:494-550`、`executor_docker.go:27-55`（仅校验绝对路径/无 `..`/后缀）
- 影响：能创建/控制容器标签的本地攻击者可指向任意 `.yml/.yaml` 路径，借助面板读取内容（暴露其他配置/密钥）；写操作在管理员触发时可能覆盖特权文件；校验未 `EvalSymlinks`，符号链接可指向后缀合法的目标之外。
- 修复建议：解析后做 `filepath.EvalSymlinks` 并限定在受信 compose 目录白名单内；不要仅依赖容器标签；写前拒绝符号链接/校验属主与权限并记录完整路径审批。

#### M-06 探针采集完整进程命令行（可能包含口令/令牌）并入库展示
- 位置：`backend/internal/probe/inventory_processes.go:38`、`inventory_processes.go:106-128`
- 证据：`ps -eo ... args=` 解析为 `CommandLine` 上报；仅截断长度，无敏感参数脱敏。
- 影响：目标机进程参数中的数据库口令、API Token、`--token` 等会进入探针上报存储并在面板展示，扩大凭据暴露面。
- 修复建议：对命令行按模式脱敏（`-p/--password/--token/--secret` 等），或提供关闭完整 args 的配置项并默认仅保留 comm。

#### M-07 探针上报地址允许明文 HTTP
- 位置：`backend/internal/ohpd/ssh_executor.go:90-111`、`.env.docker.example:22`（示例 `http://your-master-ip:19114`）、`deploy/docker/nginx.conf:7`（仅监听 80）
- 影响：探针 Bearer 令牌与主机资产/进程/网络信息可能明文跨网传输；示例默认引导用户使用 HTTP。
- 修复建议：非 loopback 地址强制 https，或明确在文档/启动校验中要求 TLS 反向代理；安装脚本默认拒绝 http（除非显式 `--allow-http`）。

#### M-08 主机 SSH 连通性测试允许管理员指定任意主机/端口（受控 SSRF）
- 位置：`backend/internal/ohpd/ssh_executor.go:1046`（`handleTestHostSSH`）
- 说明：使用主控 SSH 私钥向请求指定的 host/port 发起连接，主机名/用户名有正则，但目标是任意内网地址；仅管理员可用，但可用于内网探测/爆破 SSH。
- 修复建议：限制仅对已登记主机配置发起测试；对目标地址做内网/元数据地址拒绝或审批。

#### M-09 Onboarding 配置读改写无事务/锁，并发可回归缓存与丢失密钥轮换
- 位置：`backend/internal/ohpd/onboarding_handlers.go:158-166`、`onboarding_handlers.go:239-244`、`server.go:310-318`
- 证据：先 `GetSystemOnboarding`，随后 `updateOnboardingCache(cur)`，最后 `UpsertSystemOnboarding(next)`；并发请求交错时旧快照可覆盖新 DB 行，且缓存先更新可能与最终 DB 不一致。
- 影响：仅已鉴权管理员并发操作时出现密钥轮换丢失/DB 与内存鉴权缓存不一致（重启前行为不一致）；不直接造成未授权。
- 修复建议：DB 事务 + 乐观锁/版本号，保存成功后再原子更新缓存（删除前置 `updateOnboardingCache(cur)` 或仅用于初始化）。

#### M-10 Web 终端仅按主机限 6 个并发，无全局上限
- 位置：`backend/internal/ohpd/terminal_ws.go:24`、`terminal_ws.go:348-351`（每主机上限拦截）、`terminal_ws.go:501`（`SetReadLimit`）
- 影响：已认证管理员可跨多主机打开大量 WS/SSH 会话耗尽连接/内存（普通场景风险低）。
- 修复建议：增加全局会话/内存上限与空闲超时；监控异常会话。

### 【低 / 提示】

- L-01 `isRequestHTTPS` 信任 `X-Forwarded-Proto`（`admin_auth.go:327-334`），直连 18090 或错误代理时影响 Cookie Secure 判定；建议仅在可信代理配置下启用。
- L-02 `handleInstallProbeScript` 从环境配置 `OHP_INSTALL_SCRIPT_PATH` 读取并公开提供；默认缺失时回退相对路径 `deploy/install-probe.sh`（`settings_handlers.go:140-169`）。路径本身非请求可控，但若进程工作目录可被非特权用户写入可能被替换（容器内风险低）。
- L-03 安装脚本支持 `--insecure`（`deploy/install-probe.sh:72,415-417,496-498`），会关闭 TLS 校验。
- L-04 `OHP_FORCE_ENV_ADMIN_KEY=true/1` 为紧急逃生口（`admin_auth.go:158-160`）：启用时忽略 DB 中已轮换的管理密钥；应急后应移除，建议启动日志明确告警并支持一次性开关。属于设计功能，非隐藏后门。
- L-05 `X-OHP-Run-Token` 可绕过管理会话仅访问 `POST /api/v1/mcp`（`admin_auth.go:392-400`），令牌为 32 字节随机数（`claude_runner.go:106-114`）且绑定活跃 run 后删除（`claude_runner.go:143`）；风险仅在令牌泄漏时放大 MCP 工具调用面，建议不写入日志/前端响应并定期清理过期绑定。
- L-06 共享内部密钥 `OHP_CLAUDE_RUNNER_SECRET` 名称混淆但校验正确：`deploy/claude-runner/server.mjs:31-33` 使用 sha256 + `timingSafeEqual`，空密钥拒绝（`server.mjs:530-533`）；后端仅在请求头发送（`claude_runner.go:319`）。注意 `.env.docker.example:29` 占位符必须在生产替换。
- L-07 探针日志未打印 Token，但会打印 `cred` ID 与 `server`（`cmd/ohp-probe/main.go:71-72`）；主机侧 `/etc/ohp/probe.env` 权限 0640 root:ohp-probe（`install-probe.sh:550`），权限合理。
- L-08 探针 nginx 采集仅读取证书公钥文件（`probe/inventory_nginx.go:373` 附近 `os.ReadFile(certPath)`），未见读取私钥内容。
- L-09 `ohp-docker-ro-proxy` 严格只读白名单有效：仅 GET + 允许路径（`cmd/ohp-docker-ro-proxy/main.go:36-73`），拒绝 `..`/`%2f`/`%5c`/`%2e`（`47-58`），禁用 Upgrade（`108-111`）；socket 0660 root:ohp-probe（`188-203`）。注意 `/containers/<id>/json` 会返回容器配置含 Env，需确保该 group 仅探针用户可用。
- L-10 探针上报失败/响应仅按 JSON 解析，不执行服务端下发命令；探针不监听端口（`config.go/sender.go` 设计保持）。

## 三、后门特征专项核查
- 路由表：除 `isPublicRouteWithoutAdminAuth` 明确列出的健康检查、auth status/login/logout、probe report（独立 Bearer 校验）、`/install/probe.sh` 与 `/install/bin/*` 外，其余核心路由与 `mountRegisteredPlugins` 均包在 `adminAuthMiddleware` 之后（`server.go:299`）；`ProbeOnlyHandler` 仅暴露 health/report/install（`server.go:292-300`）。未发现隐藏免鉴权后门路由。
- 硬编码外联/域名：默认更新检查 `https://api.github.com/repos/ZhuAndiliba/one-host-pilot/releases/latest`（`config.go:33`，属上游依赖，需替换/自托管）；其余为 ACME 目录常量（`protocol/types.go`）及本地/容器内部地址。未发现硬编码凭据、私钥或隐蔽外网 IP。
- 异常环境变量：`OHP_FORCE_ENV_ADMIN_KEY`（逃生口，见 L-04）、`OHP_CLAUDE_RUNNER_SECRET`（共享密钥，见 L-06）、`OHP_LOCAL_HOST_ID`（Docker 编排设为 `none` 禁用本机执行）均有明确用途。
- 调试/高风险入口（`claude` debug shell / break-glass 等）均在管理鉴权链后，且受 run/binding/状态控制；不在本次核心文件逐行范围内，建议单独立项审计。
- SQL：`pg_store.go` 中动态 SQL 仅见 `fmt.Sprintf("thinking_effort = $%d", idx)` 等占位符拼接（`pg_store.go:3913-3917`），值均参数化；未发现字符串拼接用户输入进入 SQL。

## 四、已检查无问题 / 已确认项
- 路由鉴权覆盖（见上）；CORS 预检 OPTIONS 在鉴权前返回属于正常，但携带凭证的 wildcard 风险见 M-02。
- `handleInstallBin`：文件名 `distArtifactPattern` 白名单（`settings_handlers.go:18`），`filepath.Dir` 限定、`Lstat` 拒绝符号链接和非普通文件（`settings_handlers.go:172-204`）。
- systemd/socket 名称校验 `systemdUnitRe` 与 `-`/`..` 拒绝，unit 路径限定前缀（`executor.go:240-268` 附近）；本地/远端动作均先校验 target（`ssh_executor.go:340-347`、`executor.go:421-433`）。
- 命令执行：核心动作使用参数数组（`exec.CommandContext`/`sudo` 参数）与 `ShellQuote`（`ssh_executor.go:54-63`）；SSH host/user 正则校验（`ssh_executor.go:32-33`）；本地自定义 shell 钩子环境白名单化去除 `OHP_*`/DB 凭据（`executor.go:73-118`）。自定义 shell 钩子本身允许管理员执行任意命令（功能设计），需确保仅管理员可配置且审计脱敏。
- UFW：端口/范围/源/协议/注释解析与参数化执行；`sshLockoutMessage` 防失联检查覆盖 `deny`/`delete` 等重叠 SSH 端口的输入（`ufw.go:119-375`），未发现绕过 shell 注入。
- 加密与令牌：API 密钥使用标准 GCM 认证加密（每次随机 12 字节 nonce、32 字节 hex 密钥，`backend/internal/btpanel/crypto.go`）；探针令牌 32 字节随机、SHA-256 哈希存储、常量时间比较（`auth.go:46-60`）；管理密钥使用 PBKDF2 迭代 210000 次 + 16 字节盐；会话 HMAC-SHA256 + 常量时间验签（`admin_auth.go:239-270`）。
- 探针凭据：注册返回一次性明文 token，DB 只存 hash（`pg_store.go` 注释与 `AuthenticateProbe` 查询），`GenerateCredential` 使用 `crypto/rand`；`probe/report` 独立校验 `X-Probe-Host-Id`/`X-Probe-Cred-Id` + Bearer。
- 插件挂载：`mountRegisteredPlugins(mux)` 在 `adminAuthMiddleware(mux)` 包装内（`server.go:288-299`），未发现插件绕过鉴权。
- 日志：`cmd/ohpd/main.go` 仅打印监听与阈值，不打印管理员密钥/DB URL 密码；探针启动日志不打印 token；远端安装输出对 token 做 `redactSecret`。
- `claude-runner` 共享密钥对比 timing-safe、空值拒绝；后端请求头传递；Claude 工具输出脱敏列表包含 runnerSecret。

## 五、修复优先级建议
1. 立即：C-01/H-01/H-02/H-03（鉴权默认与 fail-closed、限流可信 IP、PBKDF2 限速、SSH 主机指纹确认）。
2. 尽快：H-04/H-05/M-01/M-07（升级与安装签名/HTTPS、去掉命令行令牌）。
3. 中期：M-02~M-06、M-08~M-10 及审计完整性改造。
