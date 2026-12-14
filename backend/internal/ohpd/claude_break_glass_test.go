package ohpd

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"one-host-pilot/backend/internal/db"
	"one-host-pilot/backend/internal/protocol"
	"one-host-pilot/backend/migrations"
)

func newBreakGlassTestServer(t *testing.T, adminKey string) (*Server, *MemStore) {
	t.Helper()
	store := NewMemStore()
	cfg := DefaultConfig()
	cfg.AdminKey = adminKey
	cfg.SecretKeyHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cfg.LocalHostID = "none"
	cfg.DisableLocalExec = true
	srv := NewServer(cfg, store)
	return srv, store
}

func registerOnlineHostForBG(t *testing.T, srv *Server, authHdr map[string]string, id, name, ip string, clock time.Time) {
	t.Helper()
	regRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/hosts/register", protocol.RegisterHostRequest{
		ID:   id,
		Name: name,
		IP:   ip,
	}, authHdr)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register host %s failed: %d %s", id, regRec.Code, regRec.Body.String())
	}
	var reg protocol.RegisterHostResponse
	_ = json.Unmarshal(regRec.Body.Bytes(), &reg)
	repRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/probe/report", protocol.ProbeReport{
		HostID:        id,
		CredentialID:  reg.CredentialID,
		Seq:           1,
		CollectedAt:   clock,
		PayloadDigest: "sha256:bg-" + id,
	}, probeHeaders(reg))
	if repRec.Code != http.StatusOK {
		t.Fatalf("probe report %s failed: %d %s", id, repRec.Code, repRec.Body.String())
	}
}

func TestBreakGlass_DoublePasswordChallengeValidationEnableTTLAndDisable(t *testing.T) {
	const adminKey = "ohp_BreakGlassSecret_2026"
	authHdr := map[string]string{HeaderAdminKey: adminKey}
	clock := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)

	// 1. Auth-disabled server MUST refuse Break-Glass with 400!
	srvNoAuth, _ := newBreakGlassTestServer(t, "")
	srvNoAuth.SetClock(func() time.Time { return clock })
	registerOnlineHostForBG(t, srvNoAuth, nil, "host-noauth", "NoAuth Node", "203.0.113.10", clock)
	noAuthRec := doReqWithCookie(t, srvNoAuth, http.MethodPost, "/api/v1/claude/hosts/host-noauth/break-glass/challenge", protocol.BreakGlassChallengeRequest{
		Password:        "anything",
		DurationMinutes: 15,
		Reason:          "查杀挖矿木马",
	}, nil)
	if noAuthRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when admin auth disabled, got %d %s", noAuthRec.Code, noAuthRec.Body.String())
	}

	// 2. Main authenticated server setup.
	srv, store := newBreakGlassTestServer(t, adminKey)
	srv.SetClock(func() time.Time { return clock })
	registerOnlineHostForBG(t, srv, authHdr, "host-bg-1", "Web Node 1", "203.0.113.11", clock)
	registerOnlineHostForBG(t, srv, authHdr, "host-bg-2", "Web Node 2", "203.0.113.12", clock)
	registerOnlineHostForBG(t, srv, authHdr, "host-bg-dis", "Disabled Node", "203.0.113.13", clock)
	_ = doReqWithCookie(t, srv, http.MethodPut, "/api/v1/claude/hosts/host-bg-dis/policy", protocol.UpdateClaudeHostPolicyRequest{
		PermissionTier: "disabled",
	}, authHdr)

	// 3. Rejections: duration > 30, duration < 5, short reason, disabled host, unknown host, wrong 1st password.
	for _, tc := range []struct {
		name     string
		hostID   string
		req      protocol.BreakGlassChallengeRequest
		wantCode int
	}{
		{"duration_too_long", "host-bg-1", protocol.BreakGlassChallengeRequest{Password: adminKey, DurationMinutes: 31, Reason: "查杀木马"}, http.StatusBadRequest},
		{"duration_too_short", "host-bg-1", protocol.BreakGlassChallengeRequest{Password: adminKey, DurationMinutes: 4, Reason: "查杀木马"}, http.StatusBadRequest},
		{"reason_too_short", "host-bg-1", protocol.BreakGlassChallengeRequest{Password: adminKey, DurationMinutes: 15, Reason: "a"}, http.StatusBadRequest},
		{"disabled_host", "host-bg-dis", protocol.BreakGlassChallengeRequest{Password: adminKey, DurationMinutes: 15, Reason: "查杀木马"}, http.StatusBadRequest},
		{"unknown_host", "host-missing", protocol.BreakGlassChallengeRequest{Password: adminKey, DurationMinutes: 15, Reason: "查杀木马"}, http.StatusBadRequest},
		{"wrong_first_password", "host-bg-1", protocol.BreakGlassChallengeRequest{Password: "wrong-pass", DurationMinutes: 15, Reason: "查杀木马"}, http.StatusUnauthorized},
	} {
		rec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/"+tc.hostID+"/break-glass/challenge", tc.req, authHdr)
		if rec.Code != tc.wantCode {
			t.Fatalf("%s: expected %d, got %d (%s)", tc.name, tc.wantCode, rec.Code, rec.Body.String())
		}
	}

	// 4. Reject 409 when GlobalWriteKillSwitch is ON.
	ksOn := true
	_ = doReqWithCookie(t, srv, http.MethodPut, "/api/v1/claude/config", protocol.UpdateClaudeConfigRequest{GlobalWriteKillSwitch: &ksOn}, authHdr)
	ksRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-1/break-glass/challenge", protocol.BreakGlassChallengeRequest{
		Password: adminKey, DurationMinutes: 15, Reason: "查杀木马",
	}, authHdr)
	if ksRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when GlobalWriteKillSwitch ON, got %d %s", ksRec.Code, ksRec.Body.String())
	}
	ksOff := false
	_ = doReqWithCookie(t, srv, http.MethodPut, "/api/v1/claude/config", protocol.UpdateClaudeConfigRequest{GlobalWriteKillSwitch: &ksOff}, authHdr)

	// 5. Happy Step 1 -> issue 60s challenge token.
	chRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-1/break-glass/challenge", protocol.BreakGlassChallengeRequest{
		Password: adminKey, DurationMinutes: 15, Reason: "排查清理异常后门密钥",
	}, authHdr)
	if chRec.Code != http.StatusOK {
		t.Fatalf("challenge failed: %d %s", chRec.Code, chRec.Body.String())
	}
	var ch protocol.BreakGlassChallengeResponse
	_ = json.Unmarshal(chRec.Body.Bytes(), &ch)
	if len(ch.ChallengeToken) != 64 || ch.HostID != "host-bg-1" || ch.DurationMinutes != 15 {
		t.Fatalf("unexpected challenge response: %+v", ch)
	}

	// 6. Step 2 rejections: missing confirmRisk (400), mismatched host (400), wrong 2nd password (401).
	if rec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-1/break-glass/enable", protocol.BreakGlassEnableRequest{
		ChallengeToken: ch.ChallengeToken, Password: adminKey, ConfirmRisk: false,
	}, authHdr); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without confirmRisk, got %d", rec.Code)
	}
	if rec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-2/break-glass/enable", protocol.BreakGlassEnableRequest{
		ChallengeToken: ch.ChallengeToken, Password: adminKey, ConfirmRisk: true,
	}, authHdr); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on mismatched hostId, got %d", rec.Code)
	}
	if rec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-1/break-glass/enable", protocol.BreakGlassEnableRequest{
		ChallengeToken: ch.ChallengeToken, Password: "wrong-second-password", ConfirmRisk: true,
	}, authHdr); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong 2nd password, got %d", rec.Code)
	}

	// 7. Expired challenge (clock + 61s) -> 400; fresh challenge -> happy Step 2 -> 200!
	clock = clock.Add(61 * time.Second)
	if rec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-1/break-glass/enable", protocol.BreakGlassEnableRequest{
		ChallengeToken: ch.ChallengeToken, Password: adminKey, ConfirmRisk: true,
	}, authHdr); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for expired challenge, got %d %s", rec.Code, rec.Body.String())
	}

	ch2Rec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-1/break-glass/challenge", protocol.BreakGlassChallengeRequest{
		Password: adminKey, DurationMinutes: 15, Reason: "排查清理异常后门密钥",
	}, authHdr)
	var ch2 protocol.BreakGlassChallengeResponse
	_ = json.Unmarshal(ch2Rec.Body.Bytes(), &ch2)

	enRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-1/break-glass/enable", protocol.BreakGlassEnableRequest{
		ChallengeToken: ch2.ChallengeToken, Password: adminKey, ConfirmRisk: true,
	}, authHdr)
	if enRec.Code != http.StatusOK {
		t.Fatalf("enable break-glass failed: %d %s", enRec.Code, enRec.Body.String())
	}
	var pol protocol.ClaudeHostPolicyDTO
	_ = json.Unmarshal(enRec.Body.Bytes(), &pol)
	if !pol.BreakGlassEnabled || !pol.BreakGlassActive || pol.BreakGlassExpiresAt == nil || pol.BreakGlassRemainingSec != 900 || pol.BreakGlassReason != "排查清理异常后门密钥" {
		t.Fatalf("unexpected enabled policy DTO: %+v", pol)
	}

	// Single-use token replay MUST fail with 400!
	if replay := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-1/break-glass/enable", protocol.BreakGlassEnableRequest{
		ChallengeToken: ch2.ChallengeToken, Password: adminKey, ConfirmRisk: true,
	}, authHdr); replay.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on challenge token replay, got %d", replay.Code)
	}

	// 8. Disable break-glass -> cleared cleanly!
	disRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-bg-1/break-glass/disable", nil, authHdr)
	if disRec.Code != http.StatusOK {
		t.Fatalf("disable break-glass failed: %d %s", disRec.Code, disRec.Body.String())
	}
	var disPol protocol.ClaudeHostPolicyDTO
	_ = json.Unmarshal(disRec.Body.Bytes(), &disPol)
	if disPol.BreakGlassEnabled || disPol.BreakGlassActive || disPol.BreakGlassRemainingSec != 0 || disPol.BreakGlassReason != "" {
		t.Fatalf("expected break-glass cleared after disable, got %+v", disPol)
	}

	// Audit logs recorded enable & disable with ZERO password/token leaks!
	audits, _ := store.ListAuditLogs(context.Background(), "", 40)
	var sawEnable, sawDisable bool
	for _, a := range audits {
		if strings.Contains(a.Detail, adminKey) || strings.Contains(a.Detail, ch2.ChallengeToken) {
			t.Fatalf("SECURITY VIOLATION: secret/token leaked in audit: %+v", a)
		}
		if a.Action == "claude_break_glass_enable" {
			sawEnable = true
		}
		if a.Action == "claude_break_glass_disable" {
			sawDisable = true
		}
	}
	if !sawEnable || !sawDisable {
		t.Fatalf("expected claude_break_glass_enable & disable audits, got enable=%v disable=%v", sawEnable, sawDisable)
	}
}

func TestBreakGlass_MCPVisibilityEmergencyGuardAndRealSSHExecution(t *testing.T) {
	// 1. Unit test validateEmergencyCommand (A2 Disk-Annihilation-Only Guard).
	for _, blockedCmd := range []string{
		"rm -rf /",
		"rm -fr / *",
		"rm --no-preserve-root -rf /",
		"mkfs.ext4 /dev/sdb",
		"dd if=/dev/zero of=/dev/sda bs=1M",
		":(){ :|:& };:",
	} {
		if msg := validateEmergencyCommand(blockedCmd); msg == "" {
			t.Fatalf("expected validateEmergencyCommand to BLOCK %q", blockedCmd)
		}
	}
	for _, allowedCmd := range []string{
		"cat /root/.ssh/authorized_keys",
		"systemctl restart sshd",
		"iptables -F",
		"chattr -i /tmp/miner && rm -f /tmp/miner",
		"cat /etc/ohp/docker.env",
		"kill -9 12345",
	} {
		if msg := validateEmergencyCommand(allowedCmd); msg != "" {
			t.Fatalf("expected validateEmergencyCommand to ALLOW %q, got %q", allowedCmd, msg)
		}
	}

	// 2. End-to-end MCP visibility & real in-process SSH execution.
	const adminKey = "ohp_BreakGlassSSHKey_2026"
	authHdr := map[string]string{HeaderAdminKey: adminKey}
	tmp := t.TempDir()
	clientKey := generateTestEd25519Key(t, tmp, "ohp_ed25519")
	hostKey := generateTestEd25519Key(t, tmp, "host_ed25519")
	sshSrv := startTestInProcessSSHServerWithExec(t, clientKey.authorizedPub, hostKey.signer)

	store := NewMemStore()
	cfg := DefaultConfig()
	cfg.AdminKey = adminKey
	cfg.SecretKeyHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cfg.MasterSSHKeyPath = clientKey.privateKeyPath
	cfg.MasterSSHKnownHosts = filepath.Join(tmp, "known_hosts")
	cfg.LocalHostID = "none"
	cfg.DisableLocalExec = true
	srv := NewServer(cfg, store)

	clock := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	srv.SetClock(func() time.Time { return clock })

	registerOnlineHostForBG(t, srv, authHdr, "host-emg-1", "Incident Node", sshSrv.host, clock)
	_, _ = store.UpsertHostSSHConfig(context.Background(), HostSSHConfigRecord{
		HostID:  "host-emg-1",
		SSHHost: sshSrv.host,
		SSHPort: sshSrv.port,
		SSHUser: "root",
	}, clock)
	// Keep host on confirm_write (NOT full_access) AND add a custom_deny rule for iptables.
	_ = doReqWithCookie(t, srv, http.MethodPut, "/api/v1/claude/hosts/host-emg-1/policy", protocol.UpdateClaudeHostPolicyRequest{
		PermissionTier: "confirm_write",
	}, authHdr)
	_ = doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/permissions/rules", protocol.UpsertClaudeCommandRuleRequest{
		RuleType: ClaudeRuleTypeCustomDeny,
		Pattern:  "iptables",
	}, authHdr)

	mcpHasEmergencyTool := func() bool {
		rec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/mcp", map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/list",
		}, authHdr)
		return strings.Contains(rec.Body.String(), `"ssh_emergency_exec"`)
	}

	// Inactive -> hidden in MCP tools/list & blocked on direct call!
	if mcpHasEmergencyTool() {
		t.Fatal("expected ssh_emergency_exec hidden in MCP tools/list when Break-Glass is inactive")
	}
	if res := srv.executeClaudeTool(context.Background(), "ssh_emergency_exec",
		json.RawMessage(`{"hostId":"host-emg-1","command":"cat /root/.ssh/authorized_keys"}`), ClaudeToolExecContext{}); res.Status != "blocked" {
		t.Fatalf("expected ssh_emergency_exec blocked when inactive, got %+v", res)
	}

	// Enable 10m Break-Glass via double-password flow.
	chRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-emg-1/break-glass/challenge", protocol.BreakGlassChallengeRequest{
		Password: adminKey, DurationMinutes: 10, Reason: "查杀挖矿木马与清理后门公钥",
	}, authHdr)
	var ch protocol.BreakGlassChallengeResponse
	_ = json.Unmarshal(chRec.Body.Bytes(), &ch)
	enRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-emg-1/break-glass/enable", protocol.BreakGlassEnableRequest{
		ChallengeToken: ch.ChallengeToken, Password: adminKey, ConfirmRisk: true,
	}, authHdr)
	if enRec.Code != http.StatusOK {
		t.Fatalf("enable failed: %d %s", enRec.Code, enRec.Body.String())
	}

	// Active -> visible in MCP tools/list (even without debug shell / full_access)!
	if !mcpHasEmergencyTool() {
		t.Fatal("expected ssh_emergency_exec visible in MCP tools/list while Break-Glass is active")
	}

	// A1 fast execution: runs directly WITHOUT approval popup & bypasses secret-path / custom_deny!
	okRes := srv.executeClaudeTool(context.Background(), "ssh_emergency_exec",
		json.RawMessage(`{"hostId":"host-emg-1","command":"cat /root/.ssh/authorized_keys && iptables -F"}`),
		ClaudeToolExecContext{Interactive: false},
	)
	if okRes.Status != "success" || !strings.Contains(okRes.Output, "authorized_keys") {
		t.Fatalf("expected ssh_emergency_exec fast direct execution, got %+v", okRes)
	}

	// A2 whole-disk annihilation MUST still be blocked!
	blockRes := srv.executeClaudeTool(context.Background(), "ssh_emergency_exec",
		json.RawMessage(`{"hostId":"host-emg-1","command":"rm -rf /"}`),
		ClaudeToolExecContext{Interactive: false},
	)
	if blockRes.Status != "blocked" {
		t.Fatalf("expected rm -rf / blocked even in Break-Glass, got %+v", blockRes)
	}

	// Mandatory claude_emergency_exec audit log recorded with reason & command!
	audits, _ := store.ListAuditLogs(context.Background(), "host-emg-1", 20)
	var sawEmgSuccess, sawEmgBlocked bool
	for _, a := range audits {
		if a.Action == "claude_emergency_exec" && a.Result == protocol.AuditResultSuccess && strings.Contains(a.Detail, "查杀挖矿木马") {
			sawEmgSuccess = true
		}
		if a.Action == "claude_emergency_exec" && a.Result == protocol.AuditResultBlocked {
			sawEmgBlocked = true
		}
	}
	if !sawEmgSuccess || !sawEmgBlocked {
		t.Fatalf("expected claude_emergency_exec success & blocked audit logs, got success=%v blocked=%v", sawEmgSuccess, sawEmgBlocked)
	}

	// Advance clock past 10m TTL -> hidden again & blocked!
	clock = clock.Add(11 * time.Minute)
	if mcpHasEmergencyTool() {
		t.Fatal("expected ssh_emergency_exec hidden after Break-Glass TTL expiry")
	}
	if res := srv.executeClaudeTool(context.Background(), "ssh_emergency_exec",
		json.RawMessage(`{"hostId":"host-emg-1","command":"uptime"}`), ClaudeToolExecContext{}); res.Status != "blocked" {
		t.Fatalf("expected ssh_emergency_exec blocked after TTL expiry, got %+v", res)
	}
}

func TestBreakGlass_RecheckAfterApproval(t *testing.T) {
	for _, change := range []string{"expired", "revoked", "replaced", "denied", "stopped"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			srv, store := newBreakGlassTestServer(t, "test-local-admin")
			now := time.Now().UTC()
			srv.SetClock(func() time.Time { return now })
			const id = "host-recheck"
			registerOnlineHostForBG(t, srv, map[string]string{HeaderAdminKey: "test-local-admin"}, id, "Test host", "192.0.2.30", now)
			exp := now.Add(5 * time.Minute)
			grant := ClaudeHostPolicyRecord{HostID: id, PermissionTier: "confirm_write", BreakGlassEnabled: true, BreakGlassExpiresAt: &exp}
			if _, err := store.UpsertClaudeHostPolicy(ctx, grant, now); err != nil {
				t.Fatal(err)
			}
			rule := ClaudeToolPolicyRecord{ToolName: "ssh_emergency_exec", Mode: ClaudeToolModeConfirm}
			if err := store.UpsertClaudeToolPolicies(ctx, []ClaudeToolPolicyRecord{rule}, now); err != nil {
				t.Fatal(err)
			}
			var approved bool
			res := srv.executeClaudeTool(ctx, rule.ToolName, json.RawMessage(`{"hostId":"host-recheck","command":"uptime"}`), ClaudeToolExecContext{
				Interactive: true, SessionID: "test-session", MessageID: "test-msg", ToolCallID: "test-call",
				Callbacks: ClaudeToolCallbacks{OnApprovalRequired: func(appr protocol.ClaudeApprovalDTO) {
					switch change {
					case "expired":
						now = exp
					case "revoked":
						grant.BreakGlassEnabled = false
						_, _ = store.UpsertClaudeHostPolicy(ctx, grant, now)
					case "replaced":
						later := exp.Add(time.Minute)
						grant.BreakGlassExpiresAt = &later
						_, _ = store.UpsertClaudeHostPolicy(ctx, grant, now)
					case "denied":
						rule.Mode = ClaudeToolModeDeny
						_ = store.UpsertClaudeToolPolicies(ctx, []ClaudeToolPolicyRecord{rule}, now)
					case "stopped":
						_, _ = store.StopClaudeEmergency(ctx, now)
					}
					approved = true
					srv.notifyApprovalWaiter(appr.ID, "approved")
				}},
			})
			if !approved || res.Status != "blocked" || res.ApprovalID == "" {
				t.Fatalf("expected stale grant rejected after approval: %+v", res)
			}
		})
	}
}

func TestBreakGlass_EmergencyStopCancelsRunsRejectsApprovalsAndEngagesKillSwitch(t *testing.T) {
	const adminKey = "ohp_EmergencyStopKey_2026"
	authHdr := map[string]string{HeaderAdminKey: adminKey}
	srv, store := newBreakGlassTestServer(t, adminKey)
	clock := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	srv.SetClock(func() time.Time { return clock })

	registerOnlineHostForBG(t, srv, authHdr, "host-es-1", "ES Node 1", "203.0.113.21", clock)
	registerOnlineHostForBG(t, srv, authHdr, "host-es-2", "ES Node 2", "203.0.113.22", clock)

	enableBG := func(hostID string) {
		chRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/"+hostID+"/break-glass/challenge", protocol.BreakGlassChallengeRequest{
			Password: adminKey, DurationMinutes: 15, Reason: "紧急响应",
		}, authHdr)
		var ch protocol.BreakGlassChallengeResponse
		_ = json.Unmarshal(chRec.Body.Bytes(), &ch)
		enRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/"+hostID+"/break-glass/enable", protocol.BreakGlassEnableRequest{
			ChallengeToken: ch.ChallengeToken, Password: adminKey, ConfirmRisk: true,
		}, authHdr)
		if enRec.Code != http.StatusOK {
			t.Fatalf("enable BG %s failed: %d %s", hostID, enRec.Code, enRec.Body.String())
		}
	}
	enableBG("host-es-1")
	enableBG("host-es-2")

	// Stateless calls have no run binding and must still be cancellable.
	spec, _ := findClaudeToolSpec("ssh_emergency_exec")
	start := func(id string) context.Context {
		t.Helper()
		grant := srv.effectiveHostPolicy(context.Background(), id)
		run, finish, ok := srv.beginBreakGlassCommand(context.Background(), grant, spec, false)
		if !ok {
			t.Fatal("expected active grant")
		}
		t.Cleanup(finish)
		return run
	}
	first, second := start("host-es-1"), start("host-es-2")
	disabled := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/hosts/host-es-1/break-glass/disable", nil, authHdr)
	if disabled.Code != http.StatusOK || first.Err() == nil || second.Err() != nil {
		t.Fatal("single-host revocation must cancel only that host's commands")
	}
	enableBG("host-es-1")
	t.Cleanup(func() {
		if second.Err() == nil {
			t.Error("emergency stop did not cancel stateless command")
		}
	})

	// Register an active cancellable run binding AND a pending approval waiter!
	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	binding := &claudeRunBinding{
		runID:          "crun-active-bg",
		sessionID:      "csess-bg-1",
		assistantMsgID: "cmsg-bg-1",
		interactive:    true,
		runCtx:         runCtx,
		cancel:         runCancel,
	}
	srv.registerClaudeRunBinding("ohprun_test_active", binding)
	defer srv.unregisterClaudeRunBinding("ohprun_test_active")

	_, _ = store.CreateClaudeApproval(context.Background(), protocol.ClaudeApprovalDTO{
		ID:         "appr-pending-es",
		SessionID:  "csess-bg-1",
		MessageID:  "cmsg-bg-1",
		ToolCallID: "tc-es-1",
		HostID:     "host-es-1",
		HostName:   "ES Node 1",
		ToolName:   "run_host_action",
		Summary:    "pending action",
		Status:     "pending",
	}, clock)
	waitCh := srv.registerApprovalWaiter("appr-pending-es")
	defer srv.unregisterApprovalWaiter("appr-pending-es")

	// 1-Click Emergency Stop (NO password required!).
	stopRec := doReqWithCookie(t, srv, http.MethodPost, "/api/v1/claude/break-glass/emergency-stop", nil, authHdr)
	if stopRec.Code != http.StatusOK {
		t.Fatalf("emergency-stop failed: %d %s", stopRec.Code, stopRec.Body.String())
	}
	var resp protocol.BreakGlassEmergencyStopResponse
	_ = json.Unmarshal(stopRec.Body.Bytes(), &resp)
	if !resp.OK || resp.ClearedHosts != 2 || resp.CancelledRuns != 1 || resp.RejectedApprovals != 1 || !resp.GlobalWriteKillSwitch {
		t.Fatalf("unexpected emergency-stop response: %+v", resp)
	}

	// Active run context MUST be cancelled immediately!
	select {
	case <-runCtx.Done():
	case <-time.After(200 * time.Millisecond):
		t.Fatal("expected active claudeRunBinding runCtx to be cancelled immediately")
	}

	// Pending approval waiter MUST receive "rejected" immediately!
	select {
	case decision := <-waitCh:
		if decision != "rejected" {
			t.Fatalf("expected pending approval decision='rejected', got %q", decision)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("expected pending approval waiter to be rejected immediately")
	}

	// GlobalWriteKillSwitch is ON and all break-glass hosts are cleared!
	cfg, _ := store.GetClaudeConfig(context.Background())
	if !cfg.GlobalWriteKillSwitch {
		t.Fatal("expected GlobalWriteKillSwitch=true after emergency-stop")
	}
	if srv.anyHostBreakGlassActive(context.Background(), clock) {
		t.Fatal("expected zero active break-glass hosts after emergency-stop")
	}

	// Audit log recorded claude_break_glass_emergency_stop.
	audits, _ := store.ListAuditLogs(context.Background(), "", 20)
	var sawStop bool
	for _, a := range audits {
		if a.Action == "claude_break_glass_emergency_stop" && a.Result == protocol.AuditResultSuccess {
			sawStop = true
			break
		}
	}
	if !sawStop {
		t.Fatalf("expected claude_break_glass_emergency_stop audit log, got %+v", audits)
	}
}

func TestBreakGlass_ProbeOnlyIsolationAndMigration025(t *testing.T) {
	srv, _ := newBreakGlassTestServer(t, "ohp_ProbeIsoKey_2026")
	probeH := srv.ProbeOnlyHandler()

	for _, p := range []string{
		"/api/v1/claude/break-glass/emergency-stop",
		"/api/v1/claude/hosts/x/break-glass/challenge",
		"/api/v1/claude/hosts/x/break-glass/enable",
		"/api/v1/claude/hosts/x/break-glass/disable",
	} {
		rec := doReqWithCookie(t, probeH, http.MethodPost, p, nil, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 on ProbeOnlyHandler for POST %s, got %d", p, rec.Code)
		}
	}

	// Verify 025_claude_break_glass.sql is embedded & idempotent.
	files, err := db.ListMigrations(migrations.FS)
	if err != nil {
		t.Fatalf("ListMigrations: %v", err)
	}
	found := false
	for _, f := range files {
		if f == "025_claude_break_glass.sql" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected 025_claude_break_glass.sql in migrations, got %v", files)
	}
	rawSQL, err := fs.ReadFile(migrations.FS, "025_claude_break_glass.sql")
	if err != nil {
		t.Fatalf("read 025 migration: %v", err)
	}
	sqlText := string(rawSQL)
	if !strings.Contains(sqlText, "break_glass_enabled") || !strings.Contains(sqlText, "break_glass_expires_at") || !strings.Contains(sqlText, "break_glass_reason") {
		t.Fatalf("unexpected 025 migration SQL:\n%s", sqlText)
	}

	dsn := strings.TrimSpace(os.Getenv("OHP_DATABASE_URL"))
	if dsn == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE claude_host_policies (host_id TEXT PRIMARY KEY) ON COMMIT DROP`); err != nil {
		t.Fatalf("create temp table: %v", err)
	}
	if _, err := tx.Exec(ctx, `SET LOCAL search_path TO pg_temp`); err != nil {
		t.Fatalf("set search_path: %v", err)
	}
	if _, err := tx.Exec(ctx, sqlText); err != nil {
		t.Fatalf("exec 025 migration: %v", err)
	}
	if _, err := tx.Exec(ctx, sqlText); err != nil {
		t.Fatalf("re-exec 025 migration: %v", err)
	}
}
