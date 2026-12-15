package ohpd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"one-host-pilot/backend/internal/protocol"
)

const (
	breakGlassMinMinutes   = 5
	breakGlassMaxMinutes   = 30
	breakGlassChallengeTTL = 60 * time.Second
	claudeEmergencyDefTO   = 45 * time.Second
	claudeEmergencyMaxTO   = 120 * time.Second
)

type breakGlassChallenge struct {
	HostID          string
	DurationMinutes int
	Reason          string
	ExpiresAt       time.Time
}

// A2 Disk-Annihilation-Only Guard: ONLY blocks catastrophic whole-disk / OS destruction.
// Explicitly permits inspecting/remediating /root/.ssh/authorized_keys, /etc/ohp/*, .env,
// sshd, ufw/iptables, systemd, chattr, rm -f malware, kill -9, etc. inside Break-Glass.
var claudeEmergencyAnnihilationPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\brm\s+-[a-z]*r[a-z]*f[a-z]*\s+/(\s|$|\*|;|&&|\|\|)`),
	regexp.MustCompile(`(?i)\brm\s+-[a-z]*f[a-z]*r[a-z]*\s+/(\s|$|\*|;|&&|\|\|)`),
	regexp.MustCompile(`(?i)\brm\s+--no-preserve-root\b`),
	regexp.MustCompile(`(?i)\bmkfs(\.[a-z0-9]+)?\b`),
	regexp.MustCompile(`(?i)\bdd\b[^\n]*\bof=/dev/`),
	regexp.MustCompile(`:\s*\(\s*\)\s*\{`),
}

// validateEmergencyCommand enforces the minimal A2 whole-disk-annihilation guard
// for ssh_emergency_exec during an active Break-Glass window.
func validateEmergencyCommand(command string) string {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return "应急执行命令不能为空"
	}
	if len(cmd) > 4096 {
		return "应急执行命令长度超过 4096 字节上限"
	}
	tokens, err := tokenizeShellWords(cmd)
	unquotedJoined := cmd
	if err == nil && len(tokens) > 0 {
		unquotedJoined = strings.Join(tokens, " ")
	}
	for _, pat := range claudeEmergencyAnnihilationPatterns {
		if pat.MatchString(cmd) || pat.MatchString(unquotedJoined) {
			return "高危破窗红线拦截：检测到整盘毁灭/分区格式化/Fork 炸弹命令（rm -rf /、mkfs、dd 写块设备等），已被强制拒绝。"
		}
	}
	return ""
}

func (s *Server) isHostBreakGlassActive(policy *ClaudeHostPolicyRecord, globalKillSwitch bool, now time.Time) (active bool, remainingSec int) {
	if policy == nil || globalKillSwitch || policy.PermissionTier == "disabled" || !s.adminAuthEnabled() {
		return false, 0
	}
	if !policy.BreakGlassEnabled || policy.BreakGlassExpiresAt == nil {
		return false, 0
	}
	rem := int(policy.BreakGlassExpiresAt.Sub(now).Seconds())
	if rem <= 0 {
		return false, 0
	}
	return true, rem
}

func (s *Server) anyHostBreakGlassActive(ctx context.Context, now time.Time) bool {
	cfg, err := s.store.GetClaudeConfig(ctx)
	if err != nil || cfg.GlobalWriteKillSwitch {
		return false
	}
	policies, err := s.store.ListClaudeHostPolicies(ctx)
	if err != nil {
		return false
	}
	for _, p := range policies {
		pCopy := p
		if active, _ := s.isHostBreakGlassActive(&pCopy, cfg.GlobalWriteKillSwitch, now); active {
			return true
		}
	}
	return false
}

func (s *Server) isGlobalWriteKillSwitchOn(ctx context.Context) bool {
	cfg, err := s.store.GetClaudeConfig(ctx)
	if err != nil || cfg == nil {
		return false
	}
	return cfg.GlobalWriteKillSwitch
}

// Track emergency commands separately: stateless calls have no chat run to cancel.
type breakGlassCommand struct {
	hostID string
	cancel context.CancelFunc
}

// Caller holds breakGlassMu. An empty hostID revokes every host.
func (s *Server) revokeBreakGlassLocked(hostID string) {
	for token, challenge := range s.breakGlassChallenges {
		if hostID == "" || challenge.HostID == hostID {
			delete(s.breakGlassChallenges, token)
		}
	}
	for cmd := range s.breakGlassCommands {
		if hostID == "" || cmd.hostID == hostID {
			cmd.cancel()
			delete(s.breakGlassCommands, cmd)
		}
	}
}

// Approval can outlive a grant. Recheck the original window immediately before
// dispatch, and register cancellation under the same lock used for revocation.
func (s *Server) beginBreakGlassCommand(ctx context.Context, original ClaudeHostPolicyRecord, spec ClaudeToolSpec, approved bool) (context.Context, func(), bool) {
	s.breakGlassMu.Lock()
	defer s.breakGlassMu.Unlock()
	cfg, err := s.store.GetClaudeConfig(ctx)
	if err != nil || cfg == nil || cfg.GlobalWriteKillSwitch || original.BreakGlassExpiresAt == nil {
		return nil, nil, false
	}
	current, err := s.store.GetClaudeHostPolicy(ctx, original.HostID)
	if err != nil || current == nil || current.BreakGlassExpiresAt == nil || !current.BreakGlassExpiresAt.Equal(*original.BreakGlassExpiresAt) {
		return nil, nil, false
	}
	host, err := s.store.GetHost(ctx, original.HostID, s.now().UTC())
	if err != nil || host == nil || host.ProbeStatus == protocol.ProbeStatusDisconnected {
		return nil, nil, false
	}
	mode, _ := s.resolveEffectiveToolPolicy(ctx, spec)
	if mode == ClaudeToolModeDeny || (mode == ClaudeToolModeConfirm && !approved) {
		return nil, nil, false
	}
	now := s.now().UTC()
	if active, _ := s.isHostBreakGlassActive(current, false, now); !active || ctx.Err() != nil {
		return nil, nil, false
	}
	run, cancel := context.WithTimeout(ctx, current.BreakGlassExpiresAt.Sub(now))
	cmd := &breakGlassCommand{hostID: original.HostID, cancel: cancel}
	if s.breakGlassCommands == nil {
		s.breakGlassCommands = make(map[*breakGlassCommand]struct{})
	}
	s.breakGlassCommands[cmd] = struct{}{}
	return run, func() {
		cancel()
		s.breakGlassMu.Lock()
		delete(s.breakGlassCommands, cmd)
		s.breakGlassMu.Unlock()
	}, true
}

func generateBreakGlassChallengeToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func (s *Server) pruneExpiredBreakGlassChallengesLocked(now time.Time) {
	for tok, ch := range s.breakGlassChallenges {
		if !ch.ExpiresAt.After(now) {
			delete(s.breakGlassChallenges, tok)
		}
	}
}

// cancelAllActiveClaudeRuns terminates every active Claude run (both runner
// bindings and direct-API sessions, cancelling in-flight SSH commands immediately)
// and rejects every pending approval waiter in memory and persistence.
func (s *Server) cancelAllActiveClaudeRuns() (cancelledRuns int, rejectedApprovals int) {
	seenRunIDs := make(map[string]struct{})
	var runnerRunIDs []string

	// 1. Snapshot and cancel all active claudeRunBindings (runner + compact + test bindings).
	s.claudeRunMu.Lock()
	bindings := make([]*claudeRunBinding, 0, len(s.claudeRunBindings))
	for _, b := range s.claudeRunBindings {
		if b != nil {
			bindings = append(bindings, b)
		}
	}
	s.claudeRunMu.Unlock()

	for _, b := range bindings {
		b.cancelRun()
		if b.runID != "" {
			if _, dup := seenRunIDs[b.runID]; !dup {
				seenRunIDs[b.runID] = struct{}{}
				cancelledRuns++
				runnerRunIDs = append(runnerRunIDs, b.runID)
			}
		} else {
			cancelledRuns++
		}
	}

	// 2. Snapshot and clear all active session cancels (direct-API + runner sessions).
	s.claudeCancelMu.Lock()
	entries := make([]claudeActiveRun, 0, len(s.claudeSessionCancels))
	for sid, entry := range s.claudeSessionCancels {
		entries = append(entries, entry)
		delete(s.claudeSessionCancels, sid)
	}
	s.claudeCancelMu.Unlock()

	for _, entry := range entries {
		if entry.cancel != nil {
			entry.cancel()
		}
		if entry.runID != "" {
			if _, dup := seenRunIDs[entry.runID]; !dup {
				seenRunIDs[entry.runID] = struct{}{}
				cancelledRuns++
				runnerRunIDs = append(runnerRunIDs, entry.runID)
			}
		} else if entry.cancel != nil {
			cancelledRuns++
		}
	}

	if s.claudeRunnerBaseURL() != "" {
		for _, rid := range runnerRunIDs {
			go s.cancelClaudeRunnerRun(rid)
		}
	}

	// 3. Reject every pending approval waiter immediately.
	s.claudeApprovalMu.Lock()
	type pendingWaiter struct {
		id string
		ch chan string
	}
	waiters := make([]pendingWaiter, 0, len(s.claudeApprovalWaiters))
	for id, ch := range s.claudeApprovalWaiters {
		waiters = append(waiters, pendingWaiter{id: id, ch: ch})
	}
	s.claudeApprovalMu.Unlock()

	now := s.now().UTC()
	for _, w := range waiters {
		bgCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = s.store.DecideClaudeApproval(bgCtx, w.id, "rejected", now)
		cancel()
		select {
		case w.ch <- "rejected":
			rejectedApprovals++
		default:
			rejectedApprovals++
		}
	}

	return cancelledRuns, rejectedApprovals
}

// ============================================================================
// Break-Glass REST APIs (adminAuthMiddleware ONLY, NEVER mounted on :19114!)
// ============================================================================

func (s *Server) handleBreakGlassChallenge(w http.ResponseWriter, r *http.Request) {
	if !s.adminAuthEnabled() {
		writeError(w, http.StatusBadRequest, "未启用管理密钥鉴权（OHP_ADMIN_KEY），禁止开启高危应急破窗模式。")
		return
	}

	cfg, err := s.store.GetClaudeConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("load claude config failed: %v", err))
		return
	}
	if cfg.GlobalWriteKillSwitch {
		writeError(w, http.StatusConflict, "全局 AI 写急停开关已开启，请先关闭全局急停后再开启破窗模式。")
		return
	}

	hostID := strings.TrimSpace(r.PathValue("id"))
	now := s.now().UTC()
	host, err := s.store.GetHost(r.Context(), hostID, now)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusBadRequest, "目标宿主机不存在。")
			return
		}
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("load host failed: %v", err))
		return
	}

	cur := s.effectiveHostPolicy(r.Context(), hostID)
	if cur.PermissionTier == "disabled" {
		writeError(w, http.StatusBadRequest, "该宿主机已禁用 AI 访问（disabled），无法开启破窗模式。")
		return
	}

	var req protocol.BreakGlassChallengeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	if req.DurationMinutes < breakGlassMinMinutes || req.DurationMinutes > breakGlassMaxMinutes {
		writeError(w, http.StatusBadRequest, "破窗时长必须为 5 至 30 分钟（严禁永久开启）。")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	reasonLen := len([]rune(reason))
	if reasonLen < 2 || reasonLen > 200 {
		writeError(w, http.StatusBadRequest, "破窗原因长度需在 2 至 200 个字符之间。")
		return
	}

	ip := extractClientIP(r)
	if s.loginLimiter.isLimited(ip, now) {
		w.Header().Set("Retry-After", strconv.Itoa(int(loginRateLimitWindow.Seconds())))
		writeError(w, http.StatusTooManyRequests, "密码校验尝试过于频繁，请稍后再试。")
		return
	}
	if !s.verifyAdminKey(req.Password) {
		s.loginLimiter.recordFailure(ip, now)
		writeError(w, http.StatusUnauthorized, "第 1 次管理密码校验失败，请检查后重试。")
		return
	}
	s.loginLimiter.clear(ip)

	token, err := generateBreakGlassChallengeToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "生成破窗确认令牌失败")
		return
	}
	expiresAt := now.Add(breakGlassChallengeTTL)

	s.breakGlassMu.Lock()
	if s.breakGlassChallenges == nil {
		s.breakGlassChallenges = make(map[string]breakGlassChallenge)
	}
	s.pruneExpiredBreakGlassChallengesLocked(now)
	s.breakGlassChallenges[token] = breakGlassChallenge{
		HostID:          hostID,
		DurationMinutes: req.DurationMinutes,
		Reason:          reason,
		ExpiresAt:       expiresAt,
	}
	s.breakGlassMu.Unlock()

	writeJSON(w, http.StatusOK, protocol.BreakGlassChallengeResponse{
		ChallengeToken:  token,
		ExpiresAt:       expiresAt.UTC().Format(time.RFC3339),
		HostID:          hostID,
		HostName:        host.Name,
		DurationMinutes: req.DurationMinutes,
		Reason:          reason,
	})
}

func (s *Server) handleBreakGlassEnable(w http.ResponseWriter, r *http.Request) {
	if !s.adminAuthEnabled() {
		writeError(w, http.StatusBadRequest, "未启用管理密钥鉴权（OHP_ADMIN_KEY），禁止开启高危应急破窗模式。")
		return
	}

	cfg, err := s.store.GetClaudeConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("load claude config failed: %v", err))
		return
	}
	if cfg.GlobalWriteKillSwitch {
		writeError(w, http.StatusConflict, "全局 AI 写急停开关已开启，请先关闭全局急停后再开启破窗模式。")
		return
	}

	hostID := strings.TrimSpace(r.PathValue("id"))
	now := s.now().UTC()
	host, err := s.store.GetHost(r.Context(), hostID, now)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusBadRequest, "目标宿主机不存在。")
			return
		}
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("load host failed: %v", err))
		return
	}

	cur := s.effectiveHostPolicy(r.Context(), hostID)
	if cur.PermissionTier == "disabled" {
		writeError(w, http.StatusBadRequest, "该宿主机已禁用 AI 访问（disabled），无法开启破窗模式。")
		return
	}

	var req protocol.BreakGlassEnableRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	if !req.ConfirmRisk {
		writeError(w, http.StatusBadRequest, "必须勾选确认高危风险后方可开启应急破窗模式。")
		return
	}
	token := strings.TrimSpace(req.ChallengeToken)
	if token == "" {
		writeError(w, http.StatusBadRequest, "缺少破窗确认令牌，请重新从第 1 步验证。")
		return
	}

	ip := extractClientIP(r)
	if s.loginLimiter.isLimited(ip, now) {
		w.Header().Set("Retry-After", strconv.Itoa(int(loginRateLimitWindow.Seconds())))
		writeError(w, http.StatusTooManyRequests, "密码校验尝试过于频繁，请稍后再试。")
		return
	}

	// Validate challenge existence, TTL, and host binding BEFORE consuming.
	s.breakGlassMu.Lock()
	s.pruneExpiredBreakGlassChallengesLocked(now)
	ch, exists := s.breakGlassChallenges[token]
	s.breakGlassMu.Unlock()
	if !exists || ch.HostID != hostID || !ch.ExpiresAt.After(now) {
		writeError(w, http.StatusBadRequest, "破窗确认令牌无效、不匹配或已过期（60 秒），请返回第 1 步重新验证。")
		return
	}

	// Second independent password verification.
	if !s.verifyAdminKey(req.Password) {
		s.loginLimiter.recordFailure(ip, now)
		writeError(w, http.StatusUnauthorized, "第 2 次管理密码校验失败，请重试。")
		return
	}
	s.loginLimiter.clear(ip)

	// Serialize the final check and grant with disable and emergency stop. Do not
	// hold the lock during request body reads or password verification.
	s.breakGlassMu.Lock()
	defer s.breakGlassMu.Unlock()
	now = s.now().UTC()
	ch, exists = s.breakGlassChallenges[token]
	if !exists || ch.HostID != hostID || !ch.ExpiresAt.After(now) {
		writeError(w, http.StatusBadRequest, "破窗确认令牌已被使用或过期，请重新发起确认。")
		return
	}
	delete(s.breakGlassChallenges, token)
	cfg, err = s.store.GetClaudeConfig(r.Context())
	if err != nil || cfg == nil || cfg.GlobalWriteKillSwitch || !s.adminAuthEnabled() {
		writeError(w, http.StatusConflict, "无法确认授权条件，请检查管理鉴权与全局急停。")
		return
	}
	latest, err := s.store.GetClaudeHostPolicy(r.Context(), hostID)
	if errors.Is(err, ErrNotFound) {
		cur = ClaudeHostPolicyRecord{HostID: hostID, PermissionTier: "read_only"}
	} else if err != nil || latest == nil || latest.PermissionTier == "disabled" {
		writeError(w, http.StatusConflict, "主机授权已变更或无法读取，未开启应急破窗。")
		return
	} else {
		cur = *latest
	}

	exp := now.Add(time.Duration(ch.DurationMinutes) * time.Minute)
	cur.HostID = hostID
	cur.BreakGlassEnabled = true
	cur.BreakGlassExpiresAt = &exp
	cur.BreakGlassReason = ch.Reason

	saved, err := s.store.UpsertClaudeHostPolicy(r.Context(), cur, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("enable break-glass failed: %v", err))
		return
	}

	_, _ = s.store.AppendAuditLog(r.Context(), AuditLogInput{
		ID:              NewID("aud"),
		CreatedAt:       now,
		Actor:           "admin",
		HostID:          hostID,
		TargetType:      "host",
		TargetLabel:     fmt.Sprintf("%s (%s)", host.Name, hostID),
		Action:          "claude_break_glass_enable",
		Result:          protocol.AuditResultSuccess,
		Detail:          fmt.Sprintf("已通过双密码确认开启主机「%s」高危应急破窗模式（时长 %d 分钟，到期 %s，原因：%s）。", host.Name, ch.DurationMinutes, exp.UTC().Format(time.RFC3339), ch.Reason),
		ViaConfirmation: true,
	})

	writeJSON(w, http.StatusOK, s.buildHostPolicyDTO(*host, saved, cfg.GlobalWriteKillSwitch, now))
}

func (s *Server) handleBreakGlassDisable(w http.ResponseWriter, r *http.Request) {
	hostID := strings.TrimSpace(r.PathValue("id"))
	now := s.now().UTC()
	host, err := s.store.GetHost(r.Context(), hostID, now)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "host not found")
			return
		}
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("load host failed: %v", err))
		return
	}

	s.breakGlassMu.Lock()
	defer s.breakGlassMu.Unlock()
	s.revokeBreakGlassLocked(hostID)
	cur := s.effectiveHostPolicy(r.Context(), hostID)
	cur.HostID = hostID
	cur.BreakGlassEnabled = false
	cur.BreakGlassExpiresAt = nil
	cur.BreakGlassReason = ""

	saved, err := s.store.UpsertClaudeHostPolicy(r.Context(), cur, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("disable break-glass failed: %v", err))
		return
	}

	_, _ = s.store.AppendAuditLog(r.Context(), AuditLogInput{
		ID:              NewID("aud"),
		CreatedAt:       now,
		Actor:           "admin",
		HostID:          hostID,
		TargetType:      "host",
		TargetLabel:     fmt.Sprintf("%s (%s)", host.Name, hostID),
		Action:          "claude_break_glass_disable",
		Result:          protocol.AuditResultSuccess,
		Detail:          fmt.Sprintf("已关闭主机「%s」的高危应急破窗模式。", host.Name),
		ViaConfirmation: false,
	})

	writeJSON(w, http.StatusOK, s.buildHostPolicyDTO(*host, saved, s.isGlobalWriteKillSwitchOn(r.Context()), now))
}

func (s *Server) handleBreakGlassEmergencyStop(w http.ResponseWriter, r *http.Request) {
	now := s.now().UTC()

	// Commit both state changes even if the browser closes mid-request. Cancel
	// active work regardless of whether the database is currently available.
	s.breakGlassMu.Lock()
	s.revokeBreakGlassLocked("")
	s.claudeMigrateMu.Lock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancel()
	clearedHosts, err := s.store.StopClaudeEmergency(ctx, now)
	s.claudeMigrateMu.Unlock()
	s.breakGlassMu.Unlock()
	cancelledRuns, rejectedApprovals := s.cancelAllActiveClaudeRuns()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "已请求取消运行中任务，但未能持久化全局急停，请立即重试并核实主机状态。")
		return
	}

	msg := fmt.Sprintf("已执行一键急停：关闭 %d 台主机破窗、中止 %d 个运行中任务、拒绝 %d 个待审批请求，并已开启全局 AI 写急停开关。",
		clearedHosts, cancelledRuns, rejectedApprovals)

	_, _ = s.store.AppendAuditLog(ctx, AuditLogInput{
		ID:              NewID("aud"),
		CreatedAt:       now,
		Actor:           "admin",
		HostID:          "global",
		TargetType:      "kernel",
		TargetLabel:     "claude-break-glass",
		Action:          "claude_break_glass_emergency_stop",
		Result:          protocol.AuditResultSuccess,
		Detail:          msg,
		ViaConfirmation: false,
	})

	writeJSON(w, http.StatusOK, protocol.BreakGlassEmergencyStopResponse{
		OK:                    true,
		ClearedHosts:          clearedHosts,
		CancelledRuns:         cancelledRuns,
		RejectedApprovals:     rejectedApprovals,
		GlobalWriteKillSwitch: true,
		Message:               msg,
	})
}
