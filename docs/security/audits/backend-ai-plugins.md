# OH Pilot 后端 AI 工具链 / 证书 DNS / 第三方面板插件 安全审计报告

- 审计日期：2026-12-15
- 范围：`backend/internal/ohpd/`（claude_*、certificate_*、acme_*、dns_*、one_panel_*、plugin_*）、`backend/internal/claudeapi/`、`backend/internal/dnsprovider/`、`backend/internal/btpanel/`、`backend/internal/onepanel/`
- 方式：只读静态审计（codegraph + 源码阅读）。未修改源码、未运行构建。`deploy/claude-runner/*.mjs` 由其他代理负责，本报告仅覆盖后端协议交互。
- 说明：行号对应审计时仓库版本；证据缺少源码上下文的条目标注“待验证”。

## 结论摘要

| 级别 | 数量 | 说明 |
|---|---|---|
| 严重 | 1 | 只读白名单 `sed` 命令可执行任意命令（RCE） |
| 高 | 4 | 白名单含可改状态命令；全局写急停不终止在途/待审批操作；只读路径/curl 泄密；break-glass 降级残留 |
| 中 | 5 | XFF 绕过限流、claudeapi 重定向/SSRF、ACME URL SSRF、测试连接 SSRF、runner 传输降级 |
| 低/提示 | 8 | 插件 scope 未校验、BT 重定向、DNS 重定向、break-glass map 清理、认证关闭模式等 |

未发现硬编码外部域名/IP/凭据或明显后门；但「只读主机」防线存在可直接绕过的高危缺口。

---

## 严重

### F1. 只读命令白名单 `sed` 可执行任意命令（RCE）
- 位置：`backend/internal/ohpd/claude_tools.go:1670-1705`（另 `validateAwkReadOnlyProgram` 同段 `1268-1365` 设计正常，不作问题）
- 关键代码：
  ```go
  case "sed":
      ...
      expr := strings.ToLower(args[i])
      if strings.Contains(expr, "w ") || strings.Contains(expr, "w/") ||
          strings.HasSuffix(expr, "e") || strings.Contains(expr, ";e") {
          return "只读命令拒绝：sed 禁止使用写文件或执行命令指令。"
      }
  ```
- 问题：GNU sed 的 `e` 命令（`sed '1e <cmd>' file`）及替换标志 `s/.../.../e` 均可在不满足上述 4 个字符串条件时执行 shell。例如 `expr` 为 `1e id`：无 `w `、无 `w/`、不以 `e` 结尾、无 `;e`。`evaluateSSHCommandRule`（`claude_permissions.go:580-680` 调用链）与 `validateReadOnlyInspectCommand` 都复用 `validateReadOnlySegmentWithPolicy`，因此所有只读/自定义审批路径均受影响。
- 触发条件：对任意 `read_only` / `confirm_write` 主机调用 `ssh_readonly_inspect`（或自定义规则匹配到 sed），命令为 `sed '1e id' /etc/hostname`（文件需位于允许根目录且存在，如 `/etc/hostname`）；也可 `sed '1s/.*/x/e'`。
- 影响：以 SSH 登录用户身份（常见为 root）执行任意命令，完全绕过只读文件根目录、密钥路径黑名单、只读主机策略；可读取 `/etc/ohp/*` 等敏感文件并回显，或写文件/持久化。
- 修复建议：从只读白名单移除 `sed`；若必须保留，限制脚本 AST：仅允许 `s///`、`p`、`d`，禁止独立 `e`/`w`/`r`/`W`/`R` 命令与 `s///e`、`s///w` 标志，并禁止 `-e` 多脚本外的自由文本；同时补单元测试覆盖 `1e`、`s///e`、`w file`。

---

## 高

### F2. 只读白名单包含可修改宿主状态的命令，且简单命令无参数/路径校验
- 位置：`backend/internal/ohpd/claude_tools.go:895-905`（命令表）、`1445-1447`（直接放行）、`claude_tools.go:140-160`（允许根目录仅对部分命令生效）
- 关键代码：
  ```go
  claudeReadOnlySimpleBins = map[string]bool{
      ... "blkid": true, "mount": true, "findmnt": true, "swapon": true,
      "dmesg": true, ... "ethtool": true, ...
      "hostname": true, "hostnamectl": true, "timedatectl": true, "date": true, ...
  }
  if claudeReadOnlySimpleBins[bin] { return "" }
  ```
- 问题：
  1. `mount`（可 `mount -o remount,rw /`、`mount -t ...`）、`swapon`（`swapon -a`）、`hostnamectl set-hostname`、`timedatectl set-time`、`date -s`、`dmesg -C`、`hostname <name>`、`ethtool -s` 均会改变主机状态，却无参数校验，属于写操作，违背 `read_only` 语义。
  2. `ls`/`stat`/`file`/`du` 等路径类只读命令不经过 `isAllowedReadOnlyFilePathWithRoots` 限制，可列举 `/root`、`/var/lib` 等目录（虽然不直接读文件内容，但泄露目录结构）。
- 触发条件：`read_only` 主机调用 `ssh_readonly_inspect`，命令如 `mount -o remount,rw /`、`hostnamectl set-hostname x`、`date -s "2020-01-01"`、`dmesg -C`、`swapon -a`。
- 影响：只读主机被 AI/被提示词注入后修改挂载、时间、主机名、内核日志、交换分区等，可能造成业务异常或掩盖痕迹；属于权限模型绕过。
- 修复建议：
  - 将只读简单命令拆分为纯查询白名单，移除/单独校验所有可写参数（`mount` 仅允许无参数/`-l`/`--list` 且禁止 `-o`、`-t`、设备参数；`date` 禁止 `-s`/`--set`；`hostnamectl` 仅允许 `status`/无参数；`timedatectl` 仅允许 `status`/`show`/`list-timezones`；`dmesg` 禁止 `-C/-c/-n/-r`；`swapon` 禁止 `-a` 及设备参数；`ethtool` 仅允许查询子命令）。
  - 对接受路径的简单命令统一走 `isAllowedReadOnlyFilePathWithRoots`。
  - 在测试中覆盖上述变更参数。

### F3. 全局写权限急停开关不终止在途运行/待审批操作，审批后不复核
- 位置：`backend/internal/ohpd/claude_handlers.go:404-406`（仅撤销 break-glass）、`claude_handlers.go:1062-1150`（审批决定不检查开关）、`claude_tools.go:2312-2315`（Gate 1 仅在工具调用入口检查一次）、对比 `claude_break_glass.go:186-269`（`cancelAllActiveClaudeRuns` 已实现取消运行 + 拒绝全部等待审批）
- 关键代码：
  ```go
  // handlePutClaudeConfig
  if saved.GlobalWriteKillSwitch {
      s.revokeBreakGlassLocked("")
  }
  // 未调用 s.cancelAllActiveClaudeRuns()
  ```
- 问题：与 `handleBreakGlassEmergencyStop` 不同，通过 `PUT /api/v1/claude/config` 打开 `GlobalWriteKillSwitch` 只撤销 break-glass 挑战/在途应急命令，不取消正在运行的 agent、不在途 SSH 命令、也不拒绝待审批卡片。审批接口 `handleClaudeApprovalDecision` 只改写审批状态；`maybeAwaitWriteApproval` 返回后直接执行，不再检查急停开关或最新主机策略（其签名无 cfg/策略重载）。
- 触发条件：存在待审批的写操作/已有写工具执行中；管理员打开全局急停开关；随后在审批卡片点击“通过”或等待原审批通过 → 写工具仍执行；在途 debug/write 继续运行。
- 影响：急停开关在竞态窗口内失效，管理员以为已阻断全部 AI 写操作但实际仍会落地写变更。
- 修复建议：
  1. 打开 `GlobalWriteKillSwitch` 时调用 `s.cancelAllActiveClaudeRuns()`（取消运行、拒绝等待中的审批），并考虑禁用/拒绝所有 `pending` 审批记录。
  2. `maybeAwaitWriteApproval` 在审批通过后、真正派发前重新读取配置/主机策略：若 kill switch 开启、主机策略禁用/降级或工具被设为 deny，则阻止并记录审计。
  3. `handleClaudeApprovalDecision` 在 `approve` 时校验 kill switch 与策略版本；过期/失配则拒绝。

### F4. 只读路径根目录与 `curl file://` 导致敏感信息泄露
- 位置：`backend/internal/ohpd/claude_tools.go:140-160`（允许根目录包含 `/proc`、`/sys`、`/tmp`）、`770-792`（敏感片段黑名单）、`1800-1860`（curl 校验仅限方法/上传参数）
- 关键代码：
  ```go
  claudeReadOnlyAllowedRoots = []string{"/var/log", "/proc", "/sys", "/tmp", ...}
  ```
  curl 分支阻止 `-d/-F/-T/-O/-K` 与越权 `-o`，但未限制 URL scheme，也未对 URL 内路径做 `checkSecretPathViolation`/根目录校验。
- 问题：
  1. `cat /proc/<pid>/environ`、`cat /proc/self/environ` 被允许（`/proc` 在允许根目录，且黑名单片段 `.env` 不匹配 `environ`），可读取进程环境中的密钥/数据库口令（ohp 进程、nginx、应用进程等）。
  2. `curl file:///etc/passwd`、`curl file:///etc/nginx/nginx.conf`（以及 `/proc/...`）可读取允许根目录之外、且未命中敏感片段黑名单的任意本地文件，而 curl 也在只读白名单内。
  3. `/tmp`、`/sys` 作为根目录同样扩大泄露面。
- 触发条件：`read_only` 主机上执行 `cat /proc/1/environ` 或 `curl file:///etc/passwd`。
- 影响：泄露进程环境变量、配置文件及敏感凭据；绕过只读文件范围限制。
- 修复建议：
  - 从允许根目录移除 `/proc`、`/sys`（或仅允许特定路径如 `/proc/cpuinfo`、`/proc/meminfo`、`/proc/loadavg`，并显式拒绝 `environ`、`cmdline`、`fd`、`maps`、`root`）。
  - curl 仅允许 `http://`/`https://` 且禁止 `file://`、`gopher://`、`dict://` 等本地协议；对 URL 解析后的 path 也应用敏感路径校验；禁止 `-H @file`、`--netrc` 等读文件选项。
  - 黑名单补充 `environ`、`/proc/*/fd`、`/etc/ssl/private` 等。

### F5. Break-Glass 策略降级未撤销窗口（`full_access` → `read_only` / `confirm_write`）
- 位置：`backend/internal/ohpd/claude_handlers.go:721-734`、`claude_break_glass.go:68-80`
- 关键代码：
  ```go
  if tier == "disabled" {
      s.revokeBreakGlassLocked(hostID)
      ...
  }
  ```
  `isHostBreakGlassActive` 仅检查 `PermissionTier == "disabled"`，不检查是否为 `read_only`。
- 问题：将主机从 `full_access` 降级为 `read_only`/`confirm_write` 时不会撤销 break-glass 窗口与在途应急命令；`ssh_emergency_exec`（debug 类）在窗口内仍直通执行（`claude_tools.go:2379-2390` / `3480-3490`），直到窗口自然过期（最长 30 分钟）。同时 `DebugShellEnabled` 在非 disabled 降级时也保留。
- 触发条件：管理员开启 break-glass 后把权限降为只读以止损；在剩余窗口内 AI 仍可调 `ssh_emergency_exec`。
- 影响：降级操作不立即生效；与 F3 相同，若配合提示词注入可在降级后继续高危执行。
- 修复建议：任何 `PermissionTier` 变更（尤其降级/离开 full_access）都调用 `revokeBreakGlassLocked(hostID)`、清理挑战与在途应急命令；是否保留 break-glass 应由显式重新开启决定。

---

## 中

### F6. `extractClientIP` 无条件信任 `X-Forwarded-For`，可绕过登录/破窗密码限流与伪造审计 IP
- 位置：`backend/internal/ohpd/admin_auth.go:337-353`；使用点：`admin_auth.go` 登录限流、`claude_break_glass.go:325-333`
- 关键代码：
  ```go
  if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
      if host, _, err := net.SplitHostPort(strings.TrimSpace(strings.Split(fwd, ",")[0])); err == nil && host != "" {
          return host
      }
      ...
  }
  ```
- 问题：未判断反向代理是否受信、未校验 RemoteAddr，直接采用客户端可控头。攻击者可每次更换 `X-Forwarded-For` 绕过 `loginLimiter`（管理员登录、`/claude/break-glass/challenge` 与 `/enable` 的密码限流），并污染审计日志来源 IP。
- 触发条件：直接访问 ohpd 端口（或经由不可信代理）时伪造 XFF 头。
- 影响：管理员密钥/破窗二次密码可被无限速爆破；审计溯源失真。
- 修复建议：默认仅使用 `r.RemoteAddr`；仅当配置了受信代理 CIDR 且连接来源属于该 CIDR 时才采用 XFF 最右可信跳；限流 key 同时绑定账号/主机；记录原始 RemoteAddr。

### F7. claudeapi 自定义 BaseURL 无 SSRF 限制且跟随重定向，`x-api-key` 可能被转发到跨源主机
- 位置：`backend/internal/claudeapi/client.go:28-70`（共享 transport/http.Client）、`244-260`（请求头构造，待结合具体行）、`types.go:99-100`；`openai.go` 的 `NormalizeOpenAIChatURL` 仅校验 http/https 与主机关联路径
- 问题：
  1. `http.Client` 未设置 `CheckRedirect`，默认跟随最多 10 次重定向；重定向目标不做协议/内网限制（仅 ACME 侧有，Claude API 侧无）。
  2. Go 标准库跨域重定向只剥离 `Authorization`/`Cookie` 等敏感头，`x-api-key` 不在其列，配置为 `x-api-key` 模式时自定义 BaseURL/被劫持中转可 307/302 将密钥带到其他主机。
  3. BaseURL 允许 `http://` 与 `127.0.0.1`、`169.254.169.254`、RFC1918 等，可被用于内网探测（错误/响应片段回传）。
- 触发条件：管理员配置或篡改 BaseURL（含通过 CSRF/管理面漏洞）为内网地址/恶意域；或上游返回跨域重定向。
- 影响：API Key 泄露到重定向目标；后端对内部网络发起 SSRF 探测。
- 修复建议：设置 `CheckRedirect` 禁止跨域重定向（或完全禁止重定向，评测中转通常不需要）；强制 https（允许显式本机例外）；校验并拦截 link-local/元数据地址；重定向时移除所有认证头；错误信息彻底脱敏。

### F8. ACME DirectoryURL 允许访问回环/内网地址
- 位置：`backend/internal/ohpd/acme_engine.go:49-90`；`acme_accounts_handlers.go:75-95`
- 关键代码：`isBlockedACMEIP` 拦截 Unspecified、LinkLocalUnicast/Multicast、Multicast，但未拦截 `IsLoopback()`、RFC1918、CGNAT、IPv6 ULA；`validateACMEHTTPSURL` 仅要求 https。
- 说明：允许私有 CA 是合理需求（测试含 step-ca 内网地址），且 169.254.169.254 已被 LinkLocal 拦截、重定向强制 https（`acme_engine.go:65-70`）。风险在于未显式开关放行回环/私网时，管理面被滥用可让后端请求任意 HTTPS 内网服务并泄露错误信息。
- 触发条件：修改 CA DirectoryURL 为 `https://127.0.0.1:xxxx` 或内网地址后触发账户/订单请求。
- 影响：内网 HTTPS 服务探测/元数据获取（非 link-local 场景）。
- 修复建议：默认拒绝 loopback/私网/CGNAT/ULA，提供“允许私有 CA 地址”显式配置开关（或域名白名单）；保持 GET/dial 时解析结果校验与 https-only 重定向。

### F9. 测试连接接口任意 BaseURL → 服务端 SSRF 且回显上游片段
- 位置：`backend/internal/ohpd/claude_handlers.go:429-513`（`handleTestClaudeConfig`）
- 问题：接口接收任意 `baseUrl` + `apiKey` 并在后端发起测试请求（Anthropic/OpenAI 兼容）；未做内网/回环/元数据拦截，响应片段/错误消息可能回显内部服务响应或探测结果。虽需管理鉴权，但一旦管理面被 CSRF/XSS 或低权限会话利用即成内网探测原语，且可能把管理员填写的新 key 发往攻击者地址。
- 触发条件：`POST /api/v1/claude/config/test`（或实际路径，按路由）传入内网/攻击者 URL。
- 影响：SSRF、API Key 外泄、内网信息回显。
- 修复建议：与 F7 共用 URL 校验；测试仅允许修改后已保存的配置或要求重新输入管理员密钥二次确认；限制回显长度/脱敏；禁止重定向。

### F10. Runner 传输在未配置共享密钥时降级为无鉴权头发送，且未强制 HTTPS
- 位置：`backend/internal/ohpd/claude_runner.go:250-330`（构造请求时 `if s.claudeRunnerSecret() != ""` 才加 `X-OHP-Runner-Secret`），`config.go:164`（`OHP_CLAUDE_RUNNER_SECRET` 读取），`claude_agent.go:83-95`（把解密后的 API Key 传给 runner 配置）
- 问题（后端侧可确认部分）：
  1. 环境变量未设置时，后端直接省略鉴权头仍发送运行请求（含 API Key、`mcpRunToken`、prompt）；此时能否绕过取决于 runner 侧实现（`deploy/claude-runner` 由其他代理审计，需确认空 secret 是否放行——**待验证**）。
  2. `ClaudeRunnerURL` 可为 http（默认内部地址），无 TLS 强制与校验；同网络可被中间人/容器截获密钥与 run token。
- 触发条件：部署未设置 `OHP_CLAUDE_RUNNER_SECRET` 或 runner URL 配置为 http/不可信网络。
- 影响：攻击者可在内网调用/嗅探 runner 获得使用管理侧 MCP run token 与 Claude API Key 的能力，进而执行工具。
- 修复建议：后端在 secret 为空时拒绝调用 runner（fail-closed）；配置加载时校验 runner URL 为 https 或显式允许仅 unix/loopback 的 dev 模式；协议请求日志避免打印含 token 的 body。

---

## 低 / 提示

### F11. 插件设置 `scopeHostId` 仅语法校验，不验证主机存在/归属
- 位置：`backend/internal/ohpd/plugin_settings_handlers.go:16`（`maxPluginScopeHostIDLen`）、scope 解析与读写路由
- 问题：`host` 作用域设置允许写入任意符合长度/字符限制的 hostId 字符串；不会验证主机是否存在或当前请求者有权访问（单管理员模型下影响小）。可能造成孤儿设置或污染未来同 ID 主机。
- 修复建议：写入前查询主机存在性；删除/列表可按有效主机清理；强制 host scope 仅接受已知主机 ID。

### F12. btpanel URL 允许明文 HTTP 且客户端跟随重定向
- 位置：`backend/internal/btpanel/client.go:42-70`（`ValidatePanelURL` 允许 http/https）、发送请求路径（未设置 `CheckRedirect`）
- 问题：宝塔面板地址可配置为 `http://`，每次请求表单携带 `request_token` 等凭据；POST 307/308 会将表单重发到重定向目标（Go 对 307/308 保留方法与 body），若面板或其响应被劫持可能外泄凭据。1Panel 客户端已正确禁用重定向并复制 client 设置超时（`backend/internal/onepanel/client.go:40-70` 及 `read`/`send` 部分）。
- 修复建议：btpanel 客户端设置 `CheckRedirect` 返回 `http.ErrUseLastResponse` 或限制同源；建议 UI 默认 https 并标注 http 风险。

### F13. DNS Provider 客户端未限制重定向
- 位置：`backend/internal/dnsprovider/types.go:37-60`（共享 transport，TLS 默认校验）
- 说明：共享 transport 未设置 `CheckRedirect`；各 provider 使用 `Authorization`/签名 query/header 发起请求，若 302/307 到其他域，Go 对 `Authorization` 会剥离（但 query 中的签名参数、云 API token 可能随 Location 跟随）；影响有限（provider 域通常不重定向）。建议统一禁止跨域重定向并保持 TLS 校验；错误信息已通过 `redactSecrets` 脱敏（`types.go:200-224`）。

### F14. `revokeBreakGlassLocked` 未删除 `breakGlassCommands` map 条目
- 位置：`backend/internal/ohpd/claude_break_glass.go:115-126`
- 问题：只调用 `cmd.cancel()`，条目由命令返回后的 closure（`159-164`）删除；在取消到 goroutine 退出的窗口内仍在 map 中。若调用方异常导致 finish 未执行，map 会累积；影响很小，但建议 `revokeBreakGlassLocked` 中同时 `delete(s.breakGlassCommands, cmd)`，并保留幂等 cancel。

### F15. 认证关闭模式（`OHP_ADMIN_KEY` 未配置）开放全部管理 API 与 MCP
- 位置：`backend/internal/ohpd/admin_auth.go:359-362`、`server.go:286-299`
- 说明：属于既有设计（`!s.adminAuthEnabled()` 直接放行），但此时 `/api/v1/mcp` 与所有写/破窗接口可直接访问（破窗接口内部要求 `adminAuthEnabled()` 会拒绝开启，但普通工具/配置仍可调用）。部署文档与启动日志应强提示禁止无鉴权暴露公网；建议默认 fail-closed 或仅允许 localhost。

### F16. 无状态 MCP 调用与 DNS 全局工具的策略范围
- 位置：`backend/internal/ohpd/claude_mcp.go:47,127-180,273`、`claude_dns_bt_tools.go` 域名工具（无 `hostId`）、`claude_tools.go:2328`（`if hostID != ""` 才进入主机策略）
- 说明：
  - 无状态 `/api/v1/mcp` 调用 `Interactive=false`，`confirm` 工具会被拒绝（不会绕过审批），`auto` 工具可直接执行（符合设计）。
  - DNS 域名工具作用于全局资产、无 hostId，不经过主机层 `read_only/disabled` 策略，只受工具矩阵与默认 `confirm` 控制（DNS 写工具默认 `confirm`，见工具目录）。建议在产品上明确“全局工具独立于主机策略”，并可增加全局 DNS 工具开关。
  - MCP `tools/list` 未按 denied 工具过滤（仅策略拒绝调用），信息暴露轻微。

### F17. 动态 SQL 构造点
- 位置：`backend/internal/ohpd/pg_store.go:3917`
  ```go
  fmt.Sprintf(`UPDATE claude_sessions SET %s WHERE id = $1`, strings.Join(sets, ", "))
  ```
- 说明：仅此一处动态 `SET`；需确认 `sets` 元素只来自固定字段名白名单（本次未追踪完整来源，**待验证**）。值均通过 `$N` 参数绑定。其余查询为参数化。建议对 `sets` 做严格常量映射/白名单断言。

### F18. 单主密钥加密所有敏感材料的集中风险
- 位置：`backend/internal/btpanel/crypto.go:21`（`OHP_SECRET_KEY`，AES-GCM 实现）、`acme_accounts_handlers.go:140`、`claude_handlers.go:78` 等
- 说明：Claude API Key、BT/1Panel 凭据、DNS 凭据、ACME 账户私钥均以同一 `OHP_SECRET_KEY` 加密存储；未配置时 fail-closed（好）。风险为密钥单点泄露可解密全部凭据，建议文档明确轮换方案/后续支持密钥版本化（不影响当前阻断）。

---

## 已检查（未发现可利用问题 / 确认良好）

1. **Runner 出站密钥**：`X-OHP-Runner-Secret` 仅由后端发往 runner；后端未把它作为入站鉴权接受；`/api/v1/mcp` 的 `X-OHP-Run-Token` 必须命中内存中实时绑定（`claude_mcp.go:47`、`claude_runner.go:32-120` 绑定生命周期 + 随机 32 字节 token），run 结束 `defer unregister`；未发现空 token 放行。
2. **管理员密钥校验**：`admin_auth.go` 使用 PBKDF2 + `subtle.ConstantTimeCompare`；登录失败次数通过 limiter 记录；配置 DTO 返回 `mainKeyMasked` 并脱敏已保存 API Key（`claude_handlers.go:93-140`），未回显明文；`apiKey=%s` 审计仅记录变更动作（`keyAction`）。
3. **Break-glass 主体加固已验证生效**：双密码确认（challenge 32 字节随机 + 60s TTL + 二次 `verifyAdminKey`）、5–30 分钟上限、`adminAuthEnabled` 强制；派发前 `beginBreakGlassCommand` 在锁内重读策略、比对 `BreakGlassExpiresAt`、检查 kill switch、主机在线、工具 deny/confirm 与 ctx（`claude_break_glass.go:130-164`）；紧急停止 `cancelAllActiveClaudeRuns` 会取消运行、拒绝全部待审批（`186-269`）；挑战/命令在 disable/emergency stop 时清理。除 F3/F5/F14 外未发现并发绕过。
4. **主机级 Gate 顺序**：Gate 1 全局写 kill switch（write/debug）、Gate 2 禁用主机、Gate 3 失联主机（除只读内存 API）、Gate 2b 写工具 read_only 拒绝、Gate 2c debug 需 TTL/break-glass（`claude_tools.go:2312-2410`），核心主机路径判断覆盖；`open_web_ssh` 显式过滤 disabled/失联主机（`claude_tools.go:2999-3130`），并清洗 initialCommand 的 CR/LF。
5. **MCP 路由鉴权**：`/api/v1/mcp` 位于 `adminAuthMiddleware` 内（`server.go:286-299`），run token 请求在中间件校验（`admin_auth.go` 内 run token 分支）并在 handler 复查绑定；`confirm` 工具在无交互调用中被拒绝（`claude_mcp.go:273`）。
6. **证书文件部署（managed_host_file）**：远程命令路径使用 ShellQuote/安全路径检查函数，原子写入并设置私钥 0600、证书 0644，备份路径限于配置目录；本地路径在写入前后做符号链接/父目录校验（`certificate_target_host_file.go` 相关函数）；自定义后置命令需显式确认，本地执行使用净化环境（剔除 `OHP_*` 等）与独立进程组超时杀进程（`executor.go:73-190`）。远程 sudo 前缀为固定常量，无用户拼接。
7. **1Panel 客户端**：TLS 默认校验、禁用重定向、按请求复制 client 设置超时（无并发数据竞争）、响应大小上限；日志脱敏函数 `redactOnePanelLogText` 与设置 guard 禁止将 `apiKey` 放入明文 Config（`one_panel_settings_guard` 测试覆盖）；插件设置 Secrets 使用加密存储（`plugin_settings_handlers.go`），编辑时密钥不回显。
8. **宝塔签名/加密**：`btpanel` 使用标准 MD5 签名（厂商协议），Go 客户端使用 `url.Values` 编码避免注入；未发现 InsecureSkipVerify；凭据未出现在普通日志中（受 F12 重定向/明文配置提示约束）。
9. **DNS 凭据与 TXT 参数**：DNS 账户查询返回掩码，provider 错误经 `redactSecrets` 脱敏；记录新增/更新前有参数校验（域名/记录类型/值格式）与 provider API 编码，未发现直接 shell/命令注入；`probe_endpoint` 走 `endpointProber`（未在本次深入验证其内网拦截，**待验证**其是否阻断私网地址）。
10. **插件注册表**：`plugin_registry.go` 为编译期 Go 插件注册/挂载表，未发现从磁盘动态加载脚本或任意代码执行；社区插件/面板路由整体置于 `adminAuthMiddleware` 之后。
11. **SQL**：除 F17 单点外未发现用户输入拼接 SQL；`store` 层查询参数化。
12. **后门特征扫描**：审计范围内未发现硬编码外部域名/IP/凭据、未在 UI 暴露的可疑管理路由或异常外部数据上报；环境变量密钥名称混淆仅用于 runner 共享密钥与 scrub 列表；`deploy/claude-runner` 不在本次范围（由其他代理确认 runner 侧空 secret 行为，配合 F10）。
13. **证书/ACME 其他**：ACME 仅 https + 解析地址阻断 link-local/unspecified/multicast（`acme_engine.go:49-90`）；账户私钥/EAB 以加密形式存储、错误文本 scrub（`scrubCertSecretText`）；调度器使用 DB 记录与执行锁串行化（`certificate_scheduler.go`），未见明显并发重入。

---

## 优先修复顺序建议
1. F1（sed RCE）→ 立即移除/严格解析 `sed`，补测试。
2. F2（可写简单命令）→ 拆分只读命令表并参数校验。
3. F3 + F5（急停/降级即时生效）→ kill switch 调用 `cancelAllActiveClaudeRuns`，审批与派发前复检策略。
4. F4（`/proc`、`curl file://`）→ 收窄只读根目录与 URL 协议。
5. F6/F7/F8/F9/F10（限流信任、SSRF、重定向、传输）→ 统一出站 URL 校验与 fail-closed。
