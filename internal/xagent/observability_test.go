package xagent

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseClaudeStreamJSONAndBackCompat(t *testing.T) {
	streamOut := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"sess-stream-1","cwd":"/repo"}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{"command":"git status"}}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"clean","is_error":false}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"All clean"}]}}`,
		`{"type":"result","subtype":"success","session_id":"sess-stream-1","result":"All clean","is_error":false,"num_turns":2,"total_cost_usd":0.0123,"permission_denials":[],"usage":{"input_tokens":10,"cache_creation_input_tokens":500,"cache_read_input_tokens":2000,"output_tokens":40}}`,
	}, "\n")

	pr := ParseClaudeJSON([]byte(streamOut))
	if pr.SessionID != "sess-stream-1" || pr.Output != "All clean" || pr.IsError {
		t.Fatalf("ParseClaudeJSON stream-json mismatch: %+v", pr)
	}
	if pr.Usage.InputTokens != 510 || pr.Usage.CachedTokens != 2000 || pr.Usage.OutputTokens != 40 {
		t.Fatalf("ParseClaudeJSON stream-json usage mismatch: %+v", pr.Usage)
	}
	if math.Abs(pr.Usage.TotalCostUSD-0.0123) > 1e-6 {
		t.Fatalf("ParseClaudeJSON cost mismatch: %v", pr.Usage.TotalCostUSD)
	}

	// Verify BuildCommand uses stream-json + --verbose for Claude.
	opus, _, _ := ResolveModel("claude-opus-5.6")
	cmd := BuildCommandWithOptions(BackendClaude, opus, "/bin/claude", "claude-opus-5-6", "high", ModeRead, AuthSourceSubscription, "/repo", "hi", "/tmp/p.md", "", "", CommandOptions{})
	joined := strings.Join(cmd.Args, " ")
	if !strings.Contains(joined, "--output-format stream-json --verbose") {
		t.Fatalf("expected --output-format stream-json --verbose in claude args, got: %s", joined)
	}

	// Backwards compatibility with legacy single-JSON output (no "type":"result").
	legacy := []byte(`{"session_id":"sess-legacy","result":"LEGACY_OK","is_error":false,"usage":{"input_tokens":12,"output_tokens":6,"cache_read_input_tokens":30}}`)
	prLegacy := ParseClaudeJSON(legacy)
	if prLegacy.SessionID != "sess-legacy" || prLegacy.Output != "LEGACY_OK" || prLegacy.Usage.InputTokens != 12 || prLegacy.Usage.CachedTokens != 30 {
		t.Fatalf("ParseClaudeJSON legacy mismatch: %+v", prLegacy)
	}
}

func TestIdleTimeoutWatchdogKillsStalledAndRetriesWithBudget(t *testing.T) {
	countFile := filepath.Join(t.TempDir(), "calls")
	gcPIDFile := filepath.Join(t.TempDir(), "gc.pid")

	// Attempt 1 stalls silently with a grandchild process; attempt 2 streams and succeeds.
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
n=$(wc -l < "` + countFile + `" 2>/dev/null || echo 0)
echo 1 >> "` + countFile + `"
if [ "$n" -eq 0 ]; then
  sleep 30 &
  echo $! > "` + gcPIDFile + `"
  wait
fi
cat >/dev/null
echo '{"type":"system","subtype":"init","session_id":"sess-healed"}'
echo '{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{"command":"echo hi"}}]}}'
echo '{"type":"result","subtype":"success","session_id":"sess-healed","result":"RECOVERED_AFTER_STALL","is_error":false,"num_turns":1}'
`,
	})
	repo := initTestGitRepo(t)
	stateDir := filepath.Join(home, "state")
	t.Setenv("XAGENT_STATE_DIR", stateDir)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")

	baseEnv := []string{
		"HOME=" + home,
		"PATH=" + binDir + ":/usr/bin:/bin",
		"XAGENT_STATE_DIR=" + stateDir,
		"XAGENT_CALLER_FAMILY=google",
	}

	// Outer timeout 60s (>= 30s budget), idle timeout 200ms, 1 retry -> heals on attempt 2.
	rec, err := RunSingle(context.Background(), home, RunRequest{
		Model:          "claude-opus-5.6",
		CallerFamily:   "google",
		Mode:           ModeRead,
		AuthMode:       "subscription",
		Cwd:            repo,
		Prompt:         "recover from stall",
		Timeout:        60 * time.Second,
		IdleTimeout:    200 * time.Millisecond,
		IdleTimeoutSet: true,
		Retries:        1,
		RetriesSet:     true,
		NoFallback:     true,
		Quiet:          true,
		BaseEnv:        baseEnv,
	})
	if err != nil {
		t.Fatalf("RunSingle error: %v", err)
	}
	if !rec.OK || !rec.Healed || rec.Output != "RECOVERED_AFTER_STALL" {
		t.Fatalf("expected healed recovery after idle stall, got ok=%v healed=%v out=%q err=%q", rec.OK, rec.Healed, rec.Output, rec.Error)
	}
	if len(rec.Attempts) != 2 || !rec.Attempts[0].IdleStall || rec.Attempts[1].IdleStall || !rec.Attempts[1].OK {
		t.Fatalf("unexpected attempts after idle-stall retry: %+v", rec.Attempts)
	}
	if gcPID := waitForPIDFile(t, gcPIDFile, time.Second); gcPID > 0 {
		assertPIDDead(t, gcPID)
	}
	// Verify live.jsonl was written and contains attempt markers and stream events.
	liveRaw, err := os.ReadFile(LiveLogPath(rec.ArtifactsDir))
	if err != nil || !strings.Contains(string(liveRaw), `"xagent.attempt"`) || !strings.Contains(string(liveRaw), `"RECOVERED_AFTER_STALL"`) {
		t.Fatalf("unexpected live.jsonl: err=%v content=%q", err, string(liveRaw))
	}
}

func TestIdleTimeoutDoesNotKillActiveStreamAndRespectsBudgetAndZero(t *testing.T) {
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
cat >/dev/null
echo '{"type":"system","subtype":"init","session_id":"sess-active"}'
sleep 0.1
echo '{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Read","input":{"file_path":"main.go"}}]}}'
sleep 0.1
echo '{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{"command":"go test"}}]}}'
sleep 0.1
echo '{"type":"result","subtype":"success","session_id":"sess-active","result":"STREAM_OK","is_error":false,"num_turns":2}'
`,
		"codex": `
sleep 30
`,
	})
	repo := initTestGitRepo(t)
	stateDir := filepath.Join(home, "state")
	t.Setenv("XAGENT_STATE_DIR", stateDir)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")

	baseEnv := []string{
		"HOME=" + home,
		"PATH=" + binDir + ":/usr/bin:/bin",
		"XAGENT_STATE_DIR=" + stateDir,
		"XAGENT_CALLER_FAMILY=google",
	}

	// 1. Active stream runs ~300ms total with 200ms idle timeout -> MUST NOT be killed!
	var progressBuf bytes.Buffer
	rec, err := RunSingle(context.Background(), home, RunRequest{
		Model:          "claude-opus-5.6",
		CallerFamily:   "google",
		Mode:           ModeRead,
		AuthMode:       "subscription",
		Cwd:            repo,
		Prompt:         "active stream",
		Timeout:        10 * time.Second,
		IdleTimeout:    220 * time.Millisecond,
		IdleTimeoutSet: true,
		Progress:       true,
		ProgressOut:    &progressBuf,
		Retries:        0,
		RetriesSet:     true,
		NoFallback:     true,
		BaseEnv:        baseEnv,
	})
	if err != nil || !rec.OK || rec.Output != "STREAM_OK" {
		t.Fatalf("active streaming process should not be killed by idle timeout: err=%v rec=%+v", err, rec)
	}
	if !strings.Contains(progressBuf.String(), "claude-opus-5.6") || !strings.Contains(progressBuf.String(), "last: Read") {
		t.Fatalf("expected stderr progress heartbeat output, got: %q", progressBuf.String())
	}

	// 2. Stalled codex with remaining budget < 30s -> MUST NOT retry even with Retries=2.
	rec2, err := RunSingle(context.Background(), home, RunRequest{
		Model:          "gpt-6.2-sol",
		CallerFamily:   "google",
		Mode:           ModeRead,
		AuthMode:       "subscription",
		Cwd:            repo,
		Prompt:         "stall with short budget",
		Timeout:        10 * time.Second,
		IdleTimeout:    150 * time.Millisecond,
		IdleTimeoutSet: true,
		Retries:        2,
		RetriesSet:     true,
		NoFallback:     true,
		Quiet:          true,
		BaseEnv:        baseEnv,
	})
	if err != nil {
		t.Fatalf("RunSingle short budget stall error: %v", err)
	}
	if rec2.OK || rec2.Status != "failed" || !strings.Contains(rec2.Error, "idle stall") || len(rec2.Attempts) != 1 {
		t.Fatalf("expected 1 failed idle-stall attempt under 30s budget, got ok=%v status=%q err=%q attempts=%d",
			rec2.OK, rec2.Status, rec2.Error, len(rec2.Attempts))
	}

	// 3. IdleTimeout=0 disables watchdog cleanly; silent 250ms script finishes before 5s outer timeout.
	home2, binDir2 := setupFakeHomeAndBackends(t, map[string]string{
		"agy": `
sleep 0.25
echo '{"conversation_id":"conv-quiet","status":"SUCCESS","response":"QUIET_OK"}'
`,
	})
	stateDir2 := filepath.Join(home2, "state")
	t.Setenv("XAGENT_STATE_DIR", stateDir2)
	t.Setenv("PATH", binDir2+":/usr/bin:/bin")
	baseEnv2 := []string{
		"HOME=" + home2,
		"PATH=" + binDir2 + ":/usr/bin:/bin",
		"XAGENT_STATE_DIR=" + stateDir2,
		"XAGENT_CALLER_FAMILY=anthropic",
	}
	rec3, err := RunSingle(context.Background(), home2, RunRequest{
		Model:          "gemini-4-neon",
		CallerFamily:   "anthropic",
		Mode:           ModeRead,
		AuthMode:       "subscription",
		Cwd:            repo,
		Prompt:         "quiet agy run",
		Timeout:        5 * time.Second,
		IdleTimeout:    0,
		IdleTimeoutSet: true,
		Retries:        0,
		RetriesSet:     true,
		NoFallback:     true,
		Quiet:          true,
		BaseEnv:        baseEnv2,
	})
	if err != nil || !rec3.OK || rec3.Output != "QUIET_OK" {
		t.Fatalf("expected IdleTimeout=0 to disable watchdog, got err=%v rec=%+v", err, rec3)
	}
}

func TestLogsCommandAndFollowMode(t *testing.T) {
	home, _ := setupIsolatedCLIHome(t)
	workdir := t.TempDir()

	// Seed a real run via CLI so live.jsonl exists.
	code, out, errOut := captureStdoutStderr(t, func() int {
		return RunCLI([]string{"run", "--model", "gpt-6.2-sol", "--mode", "read", "--cwd", workdir, "--quiet", "--prompt", "log test", "--json"})
	})
	if code != 0 {
		t.Fatalf("seed run failed: code=%d err=%s", code, errOut)
	}
	var rec RunRecord
	if err := json.Unmarshal([]byte(out), &rec); err != nil {
		t.Fatalf("unmarshal rec: %v", err)
	}

	// Non-follow logs formatted
	code, logOut, logErr := captureStdoutStderr(t, func() int {
		return RunCLI([]string{"logs", rec.RunID})
	})
	if code != 0 || !strings.Contains(logOut, "CODEX_OK") || !strings.Contains(logOut, "attempt 1") {
		t.Fatalf("xagent logs failed: code=%d out=%q err=%q", code, logOut, logErr)
	}

	// Raw mode
	code, rawOut, _ := captureStdoutStderr(t, func() int {
		return RunCLI([]string{"logs", "--raw", rec.RunID})
	})
	if code != 0 || !strings.Contains(rawOut, `"thread.started"`) {
		t.Fatalf("xagent logs --raw failed: code=%d out=%q", code, rawOut)
	}

	// Live follow mode (-f): start with status=running, append lines, then transition to completed.
	followID := "run-20261206-120000-beef"
	followDir := filepath.Join(RunsDir(home), followID)
	if err := os.MkdirAll(followDir, 0o700); err != nil {
		t.Fatalf("mkdir followDir: %v", err)
	}
	runningRec := &RunRecord{
		RunID:        followID,
		Status:       "running",
		CreatedAt:    time.Now(),
		Canonical:    "claude-opus-5.6",
		Backend:      BackendClaude,
		ArtifactsDir: followDir,
	}
	if err := SaveRunRecord(runningRec); err != nil {
		t.Fatalf("save running rec: %v", err)
	}

	var followBuf bytes.Buffer
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- StreamRunLogs(context.Background(), home, followID, true, false, &followBuf)
	}()

	time.Sleep(120 * time.Millisecond)
	livePath := LiveLogPath(followDir)
	f, err := os.OpenFile(livePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open livePath: %v", err)
	}
	_, _ = f.WriteString(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}` + "\n")
	time.Sleep(150 * time.Millisecond)
	_, _ = f.WriteString(`{"type":"result","subtype":"success","result":"FOLLOW_DONE","num_turns":1}` + "\n")
	_ = f.Close()

	runningRec.Status = "completed"
	runningRec.OK = true
	if err := SaveRunRecord(runningRec); err != nil {
		t.Fatalf("save completed rec: %v", err)
	}

	select {
	case err := <-doneCh:
		if err != nil {
			t.Fatalf("StreamRunLogs -f returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("StreamRunLogs -f did not exit after terminal status")
	}
	got := followBuf.String()
	if !strings.Contains(got, "tool: Bash (go test ./...)") || !strings.Contains(got, "FOLLOW_DONE") {
		t.Fatalf("StreamRunLogs -f output mismatch:\n%s", got)
	}
}

func TestEstAPISpendAvoidedAndPricing(t *testing.T) {
	// Every PreferredModel must carry positive numeric pricing.
	for _, m := range PreferredModels {
		if m.InputPricePer1M <= 0 || m.CachedPricePer1M <= 0 || m.OutputPricePer1M <= 0 {
			t.Fatalf("model %s missing numeric per-1M pricing: %+v", m.Canonical, m)
		}
	}

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	recs := []*RunRecord{
		{
			RunID:             "sub-claude",
			Status:            "completed",
			CreatedAt:         now,
			Canonical:         "claude-opus-5.6", // $4 in / $0.20 cached / $20 out
			Family:            FamilyAnthropic,
			Backend:           BackendClaude,
			AuthModeRequested: AuthModeSubscription,
			AuthSourceUsed:    AuthSourceSubscription,
			OK:                true,
			Usage: UsageSummary{
				InputTokens:  500_000,   // $2.00
				CachedTokens: 1_000_000, // $0.20
				OutputTokens: 100_000,   // $2.00 -> total $4.20
			},
		},
		{
			RunID:             "sub-claude-sonnet",
			Status:            "completed",
			CreatedAt:         now,
			Canonical:         "claude-sonnet-5.6", // $2 in / $0.10 cached / $10 out
			Family:            FamilyAnthropic,
			Backend:           BackendClaude,
			AuthModeRequested: AuthModeSubscription,
			AuthSourceUsed:    AuthSourceSubscription,
			OK:                true,
			Usage: UsageSummary{
				InputTokens:  50_000,    // $0.10
				CachedTokens: 1_000_000, // $0.10 -> total $0.20 (brings Claude subtotal back to $4.40)
				OutputTokens: 0,
			},
		},
		{
			RunID:             "sub-codex",
			Status:            "completed",
			CreatedAt:         now,
			Canonical:         "gpt-6.2-sol", // $2 in / $0.20 cached / $10 out
			Family:            FamilyOpenAI,
			Backend:           BackendCodex,
			AuthModeRequested: AuthModeSubscription,
			AuthSourceUsed:    AuthSourceSubscription,
			OK:                true,
			Usage: UsageSummary{
				// Codex input_tokens includes cached_input_tokens: 1M total, 500k cached -> 500k uncached ($1.00) + 500k cached ($0.10) + 100k out ($1.00) = $2.10
				InputTokens:  1_000_000,
				CachedTokens: 500_000,
				OutputTokens: 100_000,
			},
		},
		{
			RunID:             "apikey-ignored",
			Status:            "completed",
			CreatedAt:         now,
			Canonical:         "claude-fable-5.2",
			Family:            FamilyAnthropic,
			Backend:           BackendClaude,
			AuthModeRequested: AuthModeAPIKey,
			AuthSourceUsed:    AuthSourceAPIKey,
			OK:                true,
			Usage: UsageSummary{
				InputTokens:  1_000_000,
				OutputTokens: 1_000_000,
			},
		},
	}

	report := ComputeStats(recs, StatsOptions{Now: now})
	// Expected: $4.40 + $2.10 = $6.50 (API-key run must NOT be counted as avoided spend).
	if math.Abs(report.EstAPISpendAvoidedUSD-6.50) > 1e-4 {
		t.Fatalf("expected EstAPISpendAvoidedUSD=6.50, got %.4f", report.EstAPISpendAvoidedUSD)
	}

	card := FormatStatsCard(report, false, false)
	if !strings.Contains(card, "Est. API avoided: ~$6.50") {
		t.Fatalf("terminal stats card missing Est. API avoided:\n%s", card)
	}
	shareCard := FormatStatsCard(report, true, false)
	if !strings.Contains(shareCard, "Est. API avoided: ~$6.50") {
		t.Fatalf("share card missing Est. API avoided:\n%s", shareCard)
	}
	svg := RenderStatsSVG(report)
	var parsed any
	if err := xml.Unmarshal([]byte(svg), &parsed); err != nil {
		t.Fatalf("invalid SVG XML: %v", err)
	}
	if !strings.Contains(svg, "API SPEND AVOIDED") || !strings.Contains(svg, "~$6.50") {
		t.Fatalf("SVG missing API SPEND AVOIDED tile:\n%s", svg)
	}
}

func TestDoctorRemediationHintsAreReadOnly(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}
	// Install fake claude binary with NO subscription login and NO MCP registration.
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}

	t.Setenv("HOME", home)
	t.Setenv("PATH", binDir)
	t.Setenv("XAGENT_CONFIG", filepath.Join(home, ".config", "xagent", "config.json"))
	t.Setenv("XAGENT_AUTH_MODE", "")

	code, out, errOut := captureStdoutStderr(t, func() int {
		return RunCLI([]string{"doctor"})
	})
	if code != 0 {
		t.Fatalf("doctor failed: code=%d err=%s", code, errOut)
	}
	// Claude is installed but unauthenticated & unregistered -> exact copy-paste hints must appear.
	if !strings.Contains(out, "claude auth login") {
		t.Fatalf("expected 'claude auth login' hint in doctor output:\n%s", out)
	}
	if !strings.Contains(out, "xagent install-mcp --targets=claude") {
		t.Fatalf("expected 'xagent install-mcp --targets=claude' hint in doctor output:\n%s", out)
	}
	// Codex is missing -> install hint appears.
	if !strings.Contains(out, "npm install -g @openai/codex") {
		t.Fatalf("expected codex install hint in doctor output:\n%s", out)
	}
	// Verify doctor did NOT mutate or create any config files.
	if _, err := os.Stat(filepath.Join(home, ".claude.json")); !os.IsNotExist(err) {
		t.Fatalf("doctor must remain strictly read-only, but .claude.json exists")
	}
	// Verify no --fix mutation flag exists.
	fixCode, _, _ := captureStdoutStderr(t, func() int {
		return RunCLI([]string{"doctor", "--fix"})
	})
	if fixCode != 2 {
		t.Fatalf("expected doctor --fix to fail with flag parse exit 2, got %d", fixCode)
	}
}

func TestConfigAndMCPIdleTimeoutValidation(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, "config.json")
	t.Setenv("XAGENT_CONFIG", cfgPath)
	defer func() {
		configMu.Lock()
		activeConfig = nil
		configMu.Unlock()
	}()

	// Valid config with idle_timeout_sec = 0 (disabled).
	if err := os.WriteFile(cfgPath, []byte(`{"auth_mode":"subscription","idle_timeout_sec":0}`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := LoadUserConfig(home)
	if err != nil || cfg == nil || cfg.IdleTimeoutSec == nil || *cfg.IdleTimeoutSec != 0 {
		t.Fatalf("expected idle_timeout_sec=0 loaded, got cfg=%+v err=%v", cfg, err)
	}

	// Negative idle_timeout_sec must fail validation.
	if err := os.WriteFile(cfgPath, []byte(`{"idle_timeout_sec":-5}`), 0o600); err != nil {
		t.Fatalf("write bad config: %v", err)
	}
	if _, err := LoadUserConfig(home); err == nil {
		t.Fatalf("expected error for negative idle_timeout_sec")
	}

	// Negative idle_timeout_sec in MCP delegate_run must return error.
	res, isErr := dispatchMCPTool(context.Background(), home, "delegate_run", json.RawMessage(`{"prompt":"hi","idle_timeout_sec":-1}`))
	if !isErr {
		t.Fatalf("expected MCP error for negative idle_timeout_sec, got %+v", res)
	}
}
