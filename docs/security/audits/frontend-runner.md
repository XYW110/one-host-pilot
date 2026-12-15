# OH Pilot 前端 / Claude Runner / 文档站 安全审计

- 审计日期：2026-12-15
- 审计对象：`src/`（全部 .ts/.vue，含 demoMock.ts）、`deploy/claude-runner/server.mjs`、`deploy/claude-runner/openai-bridge.mjs`、`index.html`、`public/`、`vite.config.ts`、`site/`（排除 cache/node_modules/大图）、`.github/`
- 方式：只读静态审计 + 本地 Node 行为验证（未启动业务服务、未修改源码）
- 结论：**未发现有意植入的后门、隐藏外联或凭据回传**。发现 1 个高严重度未鉴权拒绝服务点（runner），以及若干中低风险加固项。

---

## 一、高危

### H-1 `server.mjs` 未鉴权请求可触发 `new URL` 异常并终止 runner 进程

- 位置：`deploy/claude-runner/server.mjs:480-482`
- 代码：
  ```js
  const server = http.createServer(async (req, res) => {
    const url = new URL(req.url || '/', 'http://127.0.0.1');
  ```
- 触发条件：向 runner 端口发送任意 origin-form 非法请求目标，例如原始报文 `GET //[ HTTP/1.1`。Node HTTP 解析器接受该 req.url，`new URL('//[', base)` 抛 `ERR_INVALID_URL`；异常发生在 `async` 请求处理器内且无 try/catch、进程无 `unhandledRejection` 处理器（`server.mjs:615-616` 仅注册 SIGTERM/SIGINT）。
- 本地验证（Node v24.15.0）：同样的最小 HTTP 服务收到 `GET //[` 后抛出 `TypeError: Invalid URL`，进程退出码 1。
- 影响：**未鉴权**即可使 ohp-claude 进程崩溃，所有 AI 会话中断并由容器重启策略反复拉起；若 18095 被自定义发布到公网或存在同网络 SSRF，可远程循环打击。
- 暴露面：默认 `docker-compose.yml:113-141` 未发布 18095（仅 `ohp-net`），Dockerfile 以非 root 运行、`cap_drop: ALL`，因此默认不可从公网直连；但同 Docker 网络内任意容器（含被攻陷的相邻容器/代理链路）可触发。
- 修复建议：
  1. 用 `try { url = new URL(...) } catch { writeJson(res, 400, ...); return }` 包裹，或改用 `new URL(req.url, 'http://localhost')` 前先校验 req.url 以 `/` 开头且可解析；
  2. 在入口统一 `try/catch` 包住整个处理器（`void handle(req,res).catch(...)`）；
  3. 注册 `process.on('unhandledRejection')`/`uncaughtException` 仅记录并优雅退出（注意配合健康检查）；
  4. 生产环境将 `HOST` 绑定为 `0.0.0.0` 仅在容器网络需要时使用，避免端口外泄。

### H-1b（同类，需鉴权）`decodeURIComponent` 未捕获可致进程退出

- 位置：`deploy/claude-runner/server.mjs:547`
- 代码：`decodeURIComponent(cancelMatch[1])`（`/v1/runs/:id/cancel` 分支）
- 触发条件：持有 runner secret 的调用方请求 `/v1/runs/%/cancel` 或 `%E0%A4%A` 等非法转义（本地验证 `decodeURIComponent('%')` 抛 URIError）。
- 影响：与 H-1 相同的进程崩溃，但需通过 `X-OHP-Runner-Secret` 鉴权，严重度降为中；与 H-1 一并修复。

---

## 二、中危

### M-1 OpenAI 兼容桥无上游超时，悬挂连接长期占用资源

- 位置：`deploy/claude-runner/openai-bridge.mjs:594-616`（`AbortController` 仅绑定客户端 `close` 时 abort）、`openai-bridge.mjs:642-654`（`upstreamRes.text()`）
- 触发条件：上游 `baseUrl` 接受连接后不返回/极慢返回；调用方一直保持客户端连接。
- 影响：每个请求长期占用 socket/内存；并发下可耗尽 runner 资源；容器 `mem_limit: 768m`（`docker-compose.yml:120`）易 OOM 重启。
- 修复建议：为上游 `fetch` 增加 `AbortSignal.timeout(...)`（如 120s），并区分客户端断开与上游超时；限制单次会话并发。

### M-2 SSE 行缓冲与响应体无上限，可被恶意/异常上游撑爆内存

- 位置：`deploy/claude-runner/openai-bridge.mjs:842-873`（`sseBuf += ...`，仅在遇到 `\n` 时切分）、`openai-bridge.mjs:625/643/654`（上游错误体 16KB 有界，但成功 JSON 响应 `text()` 无界）
- 触发条件：上游持续发送不含换行的超长数据，或返回超大 JSON。
- 影响：内存线性增长直至容器 OOM；影响同一 runner 内所有会话。
- 修复建议：为 `sseBuf` 设置最大长度（如 1MB）并在超限时报错；对非流式响应使用 `content-length`/流式限读；限制单条 SSE 事件大小。

### M-3 运行并发/时长/请求体缺少硬限制；runId 预检查与登记存在竞态

- 位置：`deploy/claude-runner/server.mjs:20`（4MB body）、`220`（`activeRuns.has`）、`325`（`activeRuns.set`，中间隔 `mkdir/writeFile/spawn` 的 await）、`574`（`server.requestTimeout = 0`）
- 触发条件：持有 runner secret 的调用方并发提交大量运行，或对同一 `runId` 并发提交。
- 影响：可无限拉起 Claude CLI 子进程（资源与 API 费用放大）；同一 runId 竞态可产生两个子进程，先结束者的 `cleanup` 删除后者的 map 记录，造成状态错乱/失控进程；`requestTimeout=0` 允许慢速上传长期占用连接。
- 修复建议：`activeRuns` 中先“占位”（临时 entry）再执行异步准备，失败回滚；增加全局最大并发（如 2）与单次运行超时；设置 `server.requestTimeout`（如 120s）与 `maxRequestsPerSocket`；对同一 runId 返回 409。

### M-4 子进程环境变量采用黑名单清理，未来新增的敏感变量会泄漏给 Claude CLI

- 位置：`deploy/claude-runner/server.mjs:102-112`
- 现状：显式删除 `OHP_CLAUDE_RUNNER_SECRET`、`OHP_ADMIN_KEY`、`OHP_SECRET_KEY`、`OHP_DATABASE_URL`、`POSTGRES_PASSWORD`、`ANTHROPIC_*`、`MAX_THINKING_TOKENS`；但 `const env = { ...baseEnv }` 继承其余全部环境变量。
- 影响：当前 compose 仅注入少量变量（`docker-compose.yml:121-126`），风险有限；一旦部署形态变化（systemd/额外密钥/代理凭据），任何新 `OHP_*` 或云厂商密钥都会进入 CLI 子进程环境，可被工具链或诊断日志带出。
- 修复建议：改为**白名单**构造 env（PATH、HOME、LANG、TERM、NODE_OPTIONS、ANTHROPIC_BASE_URL、单一鉴权变量），其余全部丢弃。

### M-5 `baseUrl` / `mcpUrl` 缺少目标限制，具备 runner 凭据即可让 runner 发起任意出站请求

- 位置：`deploy/claude-runner/server.mjs:189`（`baseUrl` 直接透传）、`247`（`mcpUrl`）、`117`（`ANTHROPIC_BASE_URL`）；`openai-bridge.mjs:5-19` 仅限制 `http/https`，不限制内网/环回/云元数据地址
- 触发条件：控制面被攻陷、runner secret 泄漏，或后端存在可将用户输入映射到 `baseUrl/mcpUrl` 的路径。
- 影响：从 runner 容器发起 SSRF（如 `http://169.254.169.254/...`、内网服务），并把所选 `apiKey`/`mcpRunToken` 发送到攻击者指定地址；anthropic 模式对 `baseUrl` 无协议校验，取决于 CLI 行为。
- 修复建议：对 URL 做 `http/https` + 主机/IP 黑名单（环回、链路本地、私网可配置白名单）、禁止重定向到私网；anthropic 模式同样校验；MCP URL 建议只允许控制面登记过的地址。

### M-6 前端静态响应缺少 CSP / 防嵌套 / HSTS 等安全头

- 位置：`deploy/docker/nginx.conf:6-121`（仅缓存与反代配置，无 `Content-Security-Policy`、`X-Frame-Options`/`frame-ancestors`、`Strict-Transport-Security`、`X-Content-Type-Options`）
- 触发条件：管理面板被第三方站点 iframe 嵌套（点击劫持），或未来出现任意 HTML 注入时缺少第二道防线。
- 影响：高危操作（批准 AI 写入、破窗、删除主机等）可被点击劫持；XSS 影响面放大。
- 修复建议：增加 `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'`（按实际字体/内联样式微调）、`X-Frame-Options: DENY`、HSTS（HTTPS 部署时）。

---

## 三、低危 / 加固项

### L-1 更新信息 `releaseUrl` 直接绑定 `:href`，未校验协议

- 位置：`src/components/plugins/SystemSettingsPane.vue:712`、`src/components/system/SystemUpdateDialog.vue:167`
- 代码：`:href="updateInfo.releaseUrl" target="_blank"`（已带 `rel="noopener noreferrer"`；`src/lib/api.ts:2092` 来自后端 `/system/update-check`）。
- 风险：Vue 不会过滤 `javascript:` 协议；若后端/上游更新元数据被篡改或返回异常值，可形成点击型脚本执行。当前来源为 GitHub Release API，实际风险低。
- 建议：渲染前用 `new URL()` 校验并仅允许 `https://github.com/` 前缀，或后端下发时白名单校验。

### L-2 认证状态检查失败时 UI “放行”（fail-open）

- 位置：`src/stores/auth.ts:31-36`（网络错误时返回 true，`authEnabled=false` 继续渲染主界面）
- 影响：后端不可达时会展示空壳控制台，可能误导管理员在异常状态下操作；不会绕过后端鉴权（API 仍返回 401），属 UI 层问题。
- 建议：网络错误与“未启用鉴权”区分展示；失败时进入只读/错误页并提示重试。

### L-3 文档首页访问 GitHub API，向第三方暴露访客 IP

- 位置：`site/.vitepress/theme/components/HomeLanding.vue:254`
- 代码：`.fetch(\`https://api.github.com/repos/${GH_REPO}\`, ...)`
- 影响：每位站点访客浏览器直连 GitHub，泄露 IP/UA 与 Referer；无 Token、无 Cookie，且失败时静默降级。
- 建议：改为构建期获取或服务端缓存；至少在隐私说明中披露，或移除。

### L-4 Web 终端链接插件默认行为允许点击输出中的任意 URL

- 位置：`src/components/host/HostTerminalTab.vue:375` 附近注册 `WebLinksAddon`（未传自定义 handler）
- 影响：远端主机命令输出可诱导管理员点击外链（钓鱼/标签页劫持）；现代浏览器 `window.open(_blank)` 默认带 noopener，直接接管原窗口的风险较低，且 OSC8 链接处理器行为待验证。
- 建议：传入自定义 handler，仅允许 https 外链并显式 `noopener,noreferrer`；或要求 Ctrl+Click 并显示目标域名确认。

### L-5 `/health` 未鉴权返回 CLI 版本

- 位置：`deploy/claude-runner/server.mjs:485-490`
- 影响：同网络扫描者可获知 Claude Code 版本，辅助选择已知漏洞利用；信息量有限。
- 建议：健康检查只返回 `{ok:true}`，版本信息移到鉴权路由。

### L-6 日志/错误脱敏仅处理长度 ≥6 的完整字面量

- 位置：`deploy/claude-runner/server.mjs:36-44`
- 风险：短密钥不脱敏；密钥经 URL 编码、分段输出或大小写变化时不会被替换。
- 建议：所有密钥固定为 ≥32 字节随机值（bootstrap 已用 32 字节十六进制，满足）；日志侧仍建议对 `sk-`、`Bearer`、`x-api-key` 等模式做正则兜底。

### L-7 GitHub Actions 使用可移动 tag 而非提交 SHA

- 位置：`.github/workflows/docker-publish.yml:32-66`、`.github/workflows/pages.yml:32-83`
- 影响：上游 action 仓库被劫持/重打 tag 时可影响构建产物（供应链）。
- 建议：固定到完整 commit SHA（配合 Dependabot 更新），并保持最小 `permissions`（当前已显式声明，良好）。

### L-8 开发服务器监听 `0.0.0.0` 且把 `/api`、`/install` 反代到本机后端

- 位置：`vite.config.ts:14-30`
- 影响：仅开发模式；在共享网络启动 `npm run dev` 会把未加 TLS 的控制面代理暴露给局域网。
- 建议：默认 `host: '127.0.0.1'`，需要局域网调试时显式开启并说明风险。

---

## 四、提示 / 待验证

1. **CSRF（待验证）**：前端全部状态变更使用同源 Cookie 鉴权、未附带 CSRF token/自定义头（`src/lib/http.ts`）。是否可利用取决于后端 Cookie 的 `SameSite` 与 Content-Type 校验；JSON POST 默认触发预检，风险较低，建议后端确认 `SameSite=Lax/Strict` 并对非 JSON 请求拒绝。
2. **ISSUE_TEMPLATE 指向上游仓库（待替换）**：`.github/ISSUE_TEMPLATE/config.yml:4,7,10`、`plugin_proposal.yml:9` 使用 `zhuandiliba.github.io` / `github.com/ZhuAndiliba/one-host-pilot`，若仓库迁移需同步替换。
3. **Demo 构建开关**：`http.ts` 在构建期 `VITE_DEMO_MODE === 'true'` 时接管全部 API；误将 demo 产物部署到生产只会展示模拟数据（不会绕过真实后端），但应避免混淆。
4. **`permission-mode dontAsk` + 允许 `mcp__ohp__*`**：runner 侧不逐次人工确认，审批责任完全在控制面；属设计信任边界，需保证 ohp-api 的审批/急停逻辑不可绕过。
5. **共享 bearer 信任模型**：`X-OHP-Runner-Secret` 为控制面与 runner 共享的单一密钥（bootstrap 生成 32 字节随机值，强度足够）。一旦 ohp-api 被攻陷即可完全控制 runner，建议后续引入短期、按操作签发的令牌。

---

## 五、已检查且未发现问题

- **XSS**：`src/` 无 `innerHTML`/`outerHTML`/`document.write`/`insertAdjacentHTML`/`srcdoc`/`eval`/`new Function`/`atob`/`fromCharCode`。`v-html` 仅出现在 `src/components/claude/ClaudeDrawer.vue:3024,3054,3069,3124`，其输入全部先经 `escapeHtml`（604-611）再经受限的行内 Markdown 格式化（613-636），只生成固定标签与静态属性；代码块用插值 `{{ block.rawCode }}`（3092）渲染，不经 HTML。未渲染 Markdown 链接，因此不存在 `javascript:` 链接注入面。
- **postMessage / 跨窗口**：`src/` 无 `postMessage`、无 `message` 监听、无 iframe/浮窗跨源通信、无 `window.open`；Claude 抽屉为同页组件，不存在被任意站点注入/窃取的通道。
- **凭据存储**：`localStorage/sessionStorage` 仅保存主题、侧栏折叠、收藏、插件开关、Claude 抽屉位置与 demo 状态；未存 admin key、Claude API Key、SSH 凭据。前端从不读取 Cookie（登录态为同源 Cookie）；登录密钥通过 JSON 请求体提交（`src/lib/api.ts:815-821`），未进 URL；无 `console.log` 输出敏感值（仅插件注册警告）。
- **Demo 数据**：`demoMock.ts` 无 `fetch/XMLHttpRequest/WebSocket/EventSource/sendBeacon`，纯本地合成；示例 key 为掩码形式（`sk-demo-...8f2a`）、证书为占位 PEM，未发现真实凭据；demo 状态仅存 `sessionStorage`。
- **请求层**：`http.ts` 默认 10s 超时、JSON 错误提取为文本展示（Vue 转义）、401 统一登出并派发事件；终端 WebSocket URL 仅含 cols/rows 等参数，不带 token（`api.ts:2138-2152`），依赖同源 Cookie；下载仅返回 Blob 与服务端文件名，无本地路径写入。
- **Runner 鉴权与进程**：secret 为空时拒绝（fail-closed），比较为 `SHA-256 + timingSafeEqual`（31-34、529-533）；bridge 仅环回地址可达（23-25、496-499）且路径含 192-bit 随机 `bridgeId`；`spawn` 使用参数数组、无 `shell:true`，prompt 置于 `--` 之后，`runId/cliSessionId` 有严格正则，MCP 配置文件名由受控 runId 拼接（`server.mjs:244`）且 `mode 0o600`；会话删除先 `path.resolve` 再做 `startsWith(projectsRoot + sep)` 校验（453-460），`lstat().isFile()` 拒绝符号链接；子进程禁止非必要遥测（`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`）；stdout/stderr 日志做密钥替换，`/health` 不涉及密钥。
- **容器**：默认 compose 不发布 18095/5432；runner 非 root、`cap_drop: ALL`、`no-new-privileges`、内存上限；nginx 仅反代 `/api/` 与 `/install/`，未暴露 `/internal/openai-bridge`。
- **静态资源与入口**：`public/` 仅 `favicon.svg`；`index.html` 仅一段读取主题偏好并写 `data-skin` 的内联脚本（无网络、无动态代码）与 `/src/main.ts` 模块入口；`vite.config.ts` 无构建期注入/自定义插件。
- **站点**：无 analytics/第三方脚本，搜索为 VitePress 本地索引；除 GitHub star 计数与 GitHub 链接外无外部资源；文档示例使用 `example.com` 与文档专用 IP。
- **后门特征**：全仓未发现隐藏路由/入口、可疑 base64 载荷、硬编码真实 token/域名/IP、混淆 JS；未发现外部遥测或更新回传（更新检查走后端 `/system/update-check`）。
- **GitHub 配置**：工作流无 `pull_request_target`/`workflow_run`，权限声明最小化，无不可信输入拼接进 `run:`；issue 模板内容为普通表单。

---

## 六、建议修复顺序

1. H-1/H-1b：入口 URL 解析与全局异常兜底（阻断未鉴权崩溃）。
2. M-1/M-2：上游超时与 SSE/响应体上限（防 OOM）。
3. M-3：并发/超时限制与 runId 占位（防资源放大）。
4. M-4/M-5：子进程 env 白名单、URL 目标限制。
5. M-6 + L-1/L-4：安全响应头、外链协议白名单。
6. 其余低危项按迭代处理。
