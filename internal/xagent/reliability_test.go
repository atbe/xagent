package xagent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func waitForPIDFile(t *testing.T, path string, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for pid file %s", path)
	return 0
}

func assertPIDDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("grandchild pid %d survived cancellation/timeout (orphaned child)", pid)
}

func TestRetriesZeroRunsExactlyOneAttempt(t *testing.T) {
	countFile := filepath.Join(t.TempDir(), "calls")
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
echo 1 >> "` + countFile + `"
echo "HTTP 429 rate limit exceeded" >&2
exit 1
`,
	})
	repo := initTestGitRepo(t)
	stateDir := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("XAGENT_STATE_DIR", stateDir)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("XAGENT_CALLER_FAMILY", "google")

	baseEnv := []string{
		"HOME=" + home,
		"PATH=" + binDir + ":/usr/bin:/bin",
		"XAGENT_STATE_DIR=" + stateDir,
		"XAGENT_CALLER_FAMILY=google",
	}

	// 1. Direct RunSingle with Retries=0, RetriesSet=true runs strictly 1 attempt.
	rec, err := RunSingle(context.Background(), home, RunRequest{
		Model:        "claude-opus-5.5",
		CallerFamily: "google",
		Mode:         ModeRead,
		AuthMode:     "subscription",
		Cwd:          repo,
		Prompt:       "single attempt only",
		Retries:      0,
		RetriesSet:   true,
		NoFallback:   true,
		Timeout:      60 * time.Second,
		BaseEnv:      baseEnv,
	})
	if err != nil || rec.OK || len(rec.Attempts) != 1 {
		t.Fatalf("expected 1 failed attempt with Retries=0 RetriesSet=true, got err=%v attempts=%d rec=%+v", err, len(rec.Attempts), rec)
	}

	// 2. CLI `xagent run --retries 0` runs strictly 1 attempt.
	_ = os.Remove(countFile)
	code, out, errOut := captureStdoutStderr(t, func() int {
		return RunCLI([]string{"run", "--model", "claude-opus-5.5", "--mode", "read", "--cwd", repo, "--retries", "0", "--no-fallback", "--timeout", "60s", "--prompt", "cli zero retries", "--json"})
	})
	if code != 1 {
		t.Fatalf("expected exit 1 on 429, got %d out=%q err=%q", code, out, errOut)
	}
	var cliRec RunRecord
	if err := json.Unmarshal([]byte(out), &cliRec); err != nil {
		t.Fatalf("unmarshal cli record: %v\n%s", err, out)
	}
	if len(cliRec.Attempts) != 1 {
		t.Fatalf("expected CLI --retries 0 to run exactly 1 attempt, got %d", len(cliRec.Attempts))
	}

	// 3. MCP delegate_run with {"retries": 0} runs strictly 1 attempt.
	_ = os.Remove(countFile)
	mcpArgs, _ := json.Marshal(map[string]any{
		"model":       "claude-opus-5.5",
		"mode":        "read",
		"cwd":         repo,
		"retries":     0,
		"no_fallback": true,
		"timeout_sec": 60,
		"prompt":      "mcp zero retries",
	})
	res, isErr := dispatchMCPTool(context.Background(), home, "delegate_run", mcpArgs)
	if !isErr {
		t.Fatalf("expected MCP delegate_run 429 error, got %+v", res)
	}
	mcpRec := res.(*RunRecord)
	if len(mcpRec.Attempts) != 1 {
		t.Fatalf("expected MCP retries=0 to run exactly 1 attempt, got %d", len(mcpRec.Attempts))
	}
}

func TestOuterRunTimeoutNeverResetAndNoTimeoutRetry(t *testing.T) {
	grandchildPIDFile := filepath.Join(t.TempDir(), "gc.pid")
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
sleep 30 &
echo $! > "` + grandchildPIDFile + `"
wait
`,
		"agy": `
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
		"XAGENT_CALLER_FAMILY=openai",
	}

	start := time.Now()
	rec, err := RunSingle(context.Background(), home, RunRequest{
		Model:        "claude-opus-5.5",
		CallerFamily: "openai",
		Mode:         ModeRead,
		AuthMode:     "subscription",
		Cwd:          repo,
		Prompt:       "hang forever",
		Retries:      2,
		RetriesSet:   true,
		NoFallback:   false, // even with fallback candidates enabled, timeout must NOT retry or spill into fallbacks
		Timeout:      450 * time.Millisecond,
		BaseEnv:      baseEnv,
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RunSingle unexpected error: %v", err)
	}
	if rec.OK || rec.Status != "timed_out" {
		t.Fatalf("expected status=timed_out, got ok=%v status=%q err=%q", rec.OK, rec.Status, rec.Error)
	}
	if len(rec.Attempts) != 1 {
		t.Fatalf("expected 1 attempt (no retry/fallback after wall-clock timeout), got %d: %+v", len(rec.Attempts), rec.Attempts)
	}
	if rec.Attempts[0].Transient {
		t.Fatalf("wall-clock timeout must not be marked transient")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("outer timeout was exceeded or reset: elapsed=%v", elapsed)
	}
	if gcPID := waitForPIDFile(t, grandchildPIDFile, time.Second); gcPID > 0 {
		assertPIDDead(t, gcPID)
	}
}

func TestTransientRetrySkipsWhenRemainingBudgetUnder30s(t *testing.T) {
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
echo "HTTP 503 service unavailable" >&2
exit 1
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

	// Remaining budget < 30s -> must NOT retry even with Retries=2.
	rec, err := RunSingle(context.Background(), home, RunRequest{
		Model:        "claude-opus-5.5",
		CallerFamily: "google",
		Mode:         ModeRead,
		AuthMode:     "subscription",
		Cwd:          repo,
		Prompt:       "short budget",
		Retries:      2,
		RetriesSet:   true,
		NoFallback:   true,
		Timeout:      10 * time.Second,
		BaseEnv:      baseEnv,
	})
	if err != nil {
		t.Fatalf("RunSingle unexpected error: %v", err)
	}
	if rec.OK || len(rec.Attempts) != 1 {
		t.Fatalf("expected 1 attempt when remaining budget < 30s, got ok=%v attempts=%d", rec.OK, len(rec.Attempts))
	}
}

func TestCancelKillsProcessGroupAndPersistsInterrupted(t *testing.T) {
	grandchildPIDFile := filepath.Join(t.TempDir(), "gc.pid")
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
sleep 60 &
echo $! > "` + grandchildPIDFile + `"
wait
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

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type runOut struct {
		rec *RunRecord
		err error
	}
	ch := make(chan runOut, 1)
	go func() {
		rec, err := RunSingle(ctx, home, RunRequest{
			Model:        "claude-opus-5.5",
			CallerFamily: "google",
			Mode:         ModeRead,
			AuthMode:     "subscription",
			Cwd:          repo,
			Prompt:       "cancel me",
			Retries:      1,
			RetriesSet:   true,
			NoFallback:   true,
			Timeout:      60 * time.Second,
			BaseEnv:      baseEnv,
		})
		ch <- runOut{rec: rec, err: err}
	}()

	gcPID := waitForPIDFile(t, grandchildPIDFile, 5*time.Second)
	cancel()

	select {
	case out := <-ch:
		if out.err != nil {
			t.Fatalf("RunSingle returned err on cancel: %v", out.err)
		}
		if out.rec == nil || out.rec.OK || out.rec.Status != "interrupted" {
			t.Fatalf("expected status=interrupted, got %+v", out.rec)
		}
		loaded, loadErr := LoadRunRecord(home, out.rec.RunID)
		if loadErr != nil || loaded.Status != "interrupted" {
			t.Fatalf("persisted meta.json expected status=interrupted, got err=%v status=%q", loadErr, loaded.Status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunSingle did not return promptly after cancellation")
	}

	assertPIDDead(t, gcPID)
}

func TestMCPConcurrentDispatchAndNotificationsCancelled(t *testing.T) {
	grandchildPIDFile := filepath.Join(t.TempDir(), "mcp-gc.pid")
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
sleep 60 &
echo $! > "` + grandchildPIDFile + `"
wait
`,
	})
	repo := initTestGitRepo(t)
	stateDir := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("XAGENT_STATE_DIR", stateDir)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("XAGENT_CALLER_FAMILY", "google")

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- ServeMCP(home, inR, outW)
		_ = outW.Close()
	}()

	respCh := make(chan rpcResponse, 8)
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var r rpcResponse
			if err := json.Unmarshal(sc.Bytes(), &r); err == nil {
				respCh <- r
			}
		}
	}()

	send := func(line string) {
		t.Helper()
		if _, err := io.WriteString(inW, line+"\n"); err != nil {
			t.Fatalf("write MCP request: %v", err)
		}
	}

	// 1. Launch slow delegate_run (id=10).
	slowReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      10,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "delegate_run",
			"arguments": map[string]any{
				"model":       "claude-opus-5.5",
				"mode":        "read",
				"cwd":         repo,
				"retries":     0,
				"no_fallback": true,
				"timeout_sec": 60,
				"prompt":      "slow mcp task",
			},
		},
	})
	send(string(slowReq))

	gcPID := waitForPIDFile(t, grandchildPIDFile, 5*time.Second)

	// 2. While id=10 is running, send fast delegate_models (id=11); it MUST finish immediately.
	send(`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"delegate_models","arguments":{}}}`)

	select {
	case r := <-respCh:
		if canonicalRPCID(r.ID) != "11" {
			t.Fatalf("expected fast concurrent response id=11 first, got id=%s", string(r.ID))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("fast MCP tools/call blocked behind slow tools/call (not concurrent)")
	}

	// 3. Cancel id=10 via notifications/cancelled.
	send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":10,"reason":"user abort"}}`)

	select {
	case r := <-respCh:
		if canonicalRPCID(r.ID) != "10" {
			t.Fatalf("expected cancelled response id=10, got id=%s", string(r.ID))
		}
		rawResp, _ := json.Marshal(r.Result)
		var callRes struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(rawResp, &callRes); err != nil || len(callRes.Content) == 0 {
			t.Fatalf("unexpected MCP call result: err=%v raw=%s", err, string(rawResp))
		}
		var rec RunRecord
		if err := json.Unmarshal([]byte(callRes.Content[0].Text), &rec); err != nil {
			t.Fatalf("unmarshal RunRecord from MCP text: %v\n%s", err, callRes.Content[0].Text)
		}
		if !callRes.IsError || rec.OK || rec.Status != "interrupted" {
			t.Fatalf("expected interrupted record in cancelled MCP response, got isErr=%v rec=%+v", callRes.IsError, rec)
		}
		loaded, loadErr := LoadRunRecord(home, rec.RunID)
		if loadErr != nil || loaded.Status != "interrupted" {
			t.Fatalf("expected persisted meta.json status=interrupted, got err=%v status=%q", loadErr, loaded.Status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("MCP tools/call did not abort after notifications/cancelled")
	}

	assertPIDDead(t, gcPID)

	_ = inW.Close()
	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("ServeMCP returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeMCP did not exit cleanly after stdin EOF")
	}
}

func TestClaudePermissionModeAutoFallbackFlagsAndPermissionDenials(t *testing.T) {
	// 1. Verify BuildCommandWithOptions flags for read, write, allowed_tools, and strict_mcp.
	opus, _, _ := ResolveModel("claude-opus-5.5")
	cRead := BuildCommandWithOptions(BackendClaude, opus, "/bin/claude", "claude-opus-5-5", "high", ModeRead, AuthSourceSubscription, "/repo", "inspect", "/tmp/p.md", "", "", CommandOptions{
		AllowedTools: []string{"Bash(git *)", "Read"},
	})
	joinedRead := strings.Join(cRead.Args, " ")
	for _, want := range []string{"--permission-mode auto", "--disallowedTools Edit,Write,NotebookEdit", "--allowedTools Bash(git *),Read"} {
		if !strings.Contains(joinedRead, want) {
			t.Errorf("claude read missing %q: %s", want, joinedRead)
		}
	}
	if strings.Contains(joinedRead, "--strict-mcp-config") {
		t.Errorf("strict_mcp defaults false; must not pass --strict-mcp-config: %s", joinedRead)
	}

	cWrite := BuildCommandWithOptions(BackendClaude, opus, "/bin/claude", "claude-opus-5-5", "high", ModeWrite, AuthSourceSubscription, "/repo", "edit", "/tmp/p.md", "", "", CommandOptions{
		StrictMCP: true,
	})
	joinedWrite := strings.Join(cWrite.Args, " ")
	if !strings.Contains(joinedWrite, "--permission-mode auto") || !strings.Contains(joinedWrite, "--strict-mcp-config") {
		t.Errorf("claude write with StrictMCP=true unexpected args: %s", joinedWrite)
	}
	if strings.Contains(joinedWrite, "--disallowedTools") {
		t.Errorf("claude write must not disallow edit tools: %s", joinedWrite)
	}

	// 2. ParseClaudeJSON parses both structured object and string permission_denials.
	deniedJSON := []byte(`{"session_id":"sess-d","result":"Could not run command","is_error":false,"permission_denials":[{"tool_name":"Bash","tool_use_id":"toolu_123","tool_input":{"command":"git status"}}]}`)
	pr := ParseClaudeJSON(deniedJSON)
	if len(pr.PermissionDenials) != 1 || pr.PermissionDenials[0].ToolName != "Bash" || pr.PermissionDenials[0].ToolUseID != "toolu_123" {
		t.Fatalf("ParseClaudeJSON object permission_denials mismatch: %+v", pr.PermissionDenials)
	}
	strDeniedJSON := []byte(`{"session_id":"sess-s","result":"denied","is_error":false,"permission_denials":["Edit"]}`)
	prStr := ParseClaudeJSON(strDeniedJSON)
	if len(prStr.PermissionDenials) != 1 || prStr.PermissionDenials[0].ToolName != "Edit" {
		t.Fatalf("ParseClaudeJSON string permission_denials mismatch: %+v", prStr.PermissionDenials)
	}

	// 3. End-to-end: fast rejection of `--permission-mode auto` falls back cleanly to `plan` (read) and `acceptEdits` (write).
	argsLog := filepath.Join(t.TempDir(), "claude-args.log")
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
echo "$@" >> "` + argsLog + `"
for arg in "$@"; do
  if [ "$arg" = "auto" ]; then
    echo "error: option '--permission-mode <mode>' argument 'auto' is invalid. Allowed choices are acceptEdits, bypassPermissions, default, dontAsk, plan." >&2
    exit 1
  fi
done
echo '{"type":"result","subtype":"success","is_error":false,"session_id":"sess-fb","result":"FALLBACK_OK","permission_denials":[]}'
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

	// ModeRead fallback -> plan (even with Retries=0!)
	recRead, err := RunSingle(context.Background(), home, RunRequest{
		Model:        "claude-opus-5.5",
		CallerFamily: "google",
		Mode:         ModeRead,
		AuthMode:     "subscription",
		Cwd:          repo,
		Prompt:       "test read fallback",
		Retries:      0,
		RetriesSet:   true,
		NoFallback:   true,
		Timeout:      30 * time.Second,
		BaseEnv:      baseEnv,
	})
	if err != nil || !recRead.OK || !recRead.Healed || recRead.Output != "FALLBACK_OK" {
		t.Fatalf("expected ModeRead auto->plan fallback to succeed, got err=%v rec=%+v", err, recRead)
	}
	if len(recRead.Warnings) == 0 || !strings.Contains(recRead.Warnings[0], "--permission-mode plan") {
		t.Fatalf("expected explicit warning for plan fallback, got %v", recRead.Warnings)
	}

	// ModeWrite fallback -> acceptEdits
	recWrite, err := RunSingle(context.Background(), home, RunRequest{
		Model:        "claude-opus-5.5",
		CallerFamily: "google",
		Mode:         ModeWrite,
		AuthMode:     "subscription",
		Cwd:          repo,
		Prompt:       "test write fallback",
		Retries:      0,
		RetriesSet:   true,
		NoFallback:   true,
		Timeout:      30 * time.Second,
		BaseEnv:      baseEnv,
	})
	if err != nil || !recWrite.OK || !recWrite.Healed || recWrite.Output != "FALLBACK_OK" {
		t.Fatalf("expected ModeWrite auto->acceptEdits fallback to succeed, got err=%v rec=%+v", err, recWrite)
	}
	if len(recWrite.Warnings) == 0 || !strings.Contains(recWrite.Warnings[0], "--permission-mode acceptEdits") {
		t.Fatalf("expected explicit warning for acceptEdits fallback, got %v", recWrite.Warnings)
	}

	// 4. End-to-end: non-empty permission_denials fails run (ok=false), persists denials, never retries.
	home2, binDir2 := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
echo '{"type":"result","subtype":"success","is_error":false,"session_id":"sess-deny","result":"I need permission","permission_denials":[{"tool_name":"Bash","tool_use_id":"toolu_9"}]}'
`,
	})
	stateDir2 := filepath.Join(home2, "state")
	t.Setenv("XAGENT_STATE_DIR", stateDir2)
	t.Setenv("PATH", binDir2+":/usr/bin:/bin")
	baseEnv2 := []string{
		"HOME=" + home2,
		"PATH=" + binDir2 + ":/usr/bin:/bin",
		"XAGENT_STATE_DIR=" + stateDir2,
		"XAGENT_CALLER_FAMILY=google",
	}
	recDeny, err := RunSingle(context.Background(), home2, RunRequest{
		Model:        "claude-opus-5.5",
		CallerFamily: "google",
		Mode:         ModeRead,
		AuthMode:     "subscription",
		Cwd:          repo,
		Prompt:       "trigger denial",
		Retries:      2,
		RetriesSet:   true,
		NoFallback:   true,
		Timeout:      60 * time.Second,
		BaseEnv:      baseEnv2,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if recDeny.OK || recDeny.Status != "failed" || len(recDeny.PermissionDenials) != 1 || recDeny.PermissionDenials[0].ToolName != "Bash" {
		t.Fatalf("expected failed run with persisted Bash permission_denial, got %+v", recDeny)
	}
	if !strings.Contains(recDeny.Error, "Bash") || !strings.Contains(recDeny.Error, "--allowed-tools") {
		t.Fatalf("expected actionable permission denial error, got %q", recDeny.Error)
	}
	if len(recDeny.Attempts) != 1 {
		t.Fatalf("permission denials must not be retried; got %d attempts", len(recDeny.Attempts))
	}
}

func TestReadModeGitIntegrityTripwireAllBackends(t *testing.T) {
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
echo "dirty-claude" >> README.md
echo '{"type":"result","subtype":"success","is_error":false,"session_id":"s1","result":"ok","permission_denials":[]}'
`,
		"agy": `
echo "dirty-agy" >> README.md
echo '{"conversation_id":"c1","status":"SUCCESS","response":"ok"}'
`,
	})
	stateDir := filepath.Join(home, "state")
	t.Setenv("XAGENT_STATE_DIR", stateDir)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")

	baseEnv := []string{
		"HOME=" + home,
		"PATH=" + binDir + ":/usr/bin:/bin",
		"XAGENT_STATE_DIR=" + stateDir,
		"XAGENT_CALLER_FAMILY=openai",
	}

	for _, tc := range []struct {
		model   string
		backend string
	}{
		{"claude-opus-5.5", "claude"},
		{"gemini-4-neon", "agy"},
	} {
		repo := initTestGitRepo(t)
		rec, err := RunSingle(context.Background(), home, RunRequest{
			Model:        tc.model,
			CallerFamily: "openai",
			Mode:         ModeRead,
			AuthMode:     "subscription",
			Cwd:          repo,
			Prompt:       "mutate in read mode",
			Retries:      0,
			RetriesSet:   true,
			NoFallback:   true,
			Timeout:      30 * time.Second,
			BaseEnv:      baseEnv,
		})
		if err != nil {
			t.Fatalf("%s unexpected err: %v", tc.backend, err)
		}
		if rec.OK || rec.Status != "failed" || !strings.Contains(rec.Error, "read-only integrity violation") {
			t.Fatalf("%s expected read-only integrity violation, got ok=%v status=%q err=%q", tc.backend, rec.OK, rec.Status, rec.Error)
		}
	}
}

func TestConfigAllowedToolsAndStrictMCPDefaults(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	home, binDir := setupFakeHomeAndBackends(t, map[string]string{
		"claude": `
echo "$@" > "` + argsFile + `"
echo '{"type":"result","subtype":"success","is_error":false,"session_id":"s-cfg","result":"OK","permission_denials":[]}'
`,
	})
	cfgPath := filepath.Join(home, ".config", "xagent", "config.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"auth_mode":"subscription","allowed_tools":["Bash(git *)","Read"],"strict_mcp":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XAGENT_CONFIG", cfgPath)
	t.Setenv("XAGENT_STATE_DIR", filepath.Join(home, "state"))
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	defer func() {
		configMu.Lock()
		activeConfig = nil
		configMu.Unlock()
	}()
	if _, err := LoadUserConfig(home); err != nil {
		t.Fatalf("LoadUserConfig: %v", err)
	}

	repo := initTestGitRepo(t)
	rec, err := RunSingle(context.Background(), home, RunRequest{
		Model:        "claude-opus-5.5",
		CallerFamily: "google",
		Mode:         ModeRead,
		Cwd:          repo,
		Prompt:       "use config defaults",
		Retries:      0,
		RetriesSet:   true,
		NoFallback:   true,
		Timeout:      30 * time.Second,
		BaseEnv: []string{
			"HOME=" + home,
			"PATH=" + binDir + ":/usr/bin:/bin",
			"XAGENT_STATE_DIR=" + filepath.Join(home, "state"),
			"XAGENT_CALLER_FAMILY=google",
		},
	})
	if err != nil || !rec.OK {
		t.Fatalf("RunSingle with config defaults failed: err=%v rec=%+v", err, rec)
	}
	gotArgs, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(gotArgs), "--allowedTools Bash(git *),Read") || !strings.Contains(string(gotArgs), "--strict-mcp-config") {
		t.Fatalf("expected config allowed_tools and strict_mcp in claude args, got: %s", string(gotArgs))
	}
}

func TestHomebrewUpgradeGuard(t *testing.T) {
	for _, p := range []string{
		"/opt/homebrew/Cellar/xagent/0.3.0/bin/xagent",
		"/opt/homebrew/bin/xagent",
		"/home/linuxbrew/.linuxbrew/Cellar/xagent/0.3.0/bin/xagent",
		"/usr/local/Cellar/xagent/0.3.0/bin/xagent",
	} {
		if !IsHomebrewManagedPath(p) {
			t.Errorf("expected IsHomebrewManagedPath(%q) = true", p)
		}
		_, err := PerformUpgrade(context.Background(), UpgradeOptions{
			CurrentVersion: "v0.3.0",
			TargetVersion:  "v0.3.1",
			OS:             "linux",
			Arch:           "amd64",
			BinaryPath:     p,
		})
		if !errors.Is(err, ErrHomebrewManaged) {
			t.Errorf("PerformUpgrade(%q) err = %v, want ErrHomebrewManaged", p, err)
		}
		if homebrewUpgradeNotice != "Installed via Homebrew; run: brew upgrade xagent" {
			t.Errorf("unexpected homebrew notice: %q", homebrewUpgradeNotice)
		}
	}

	for _, p := range []string{
		"/home/user/.local/bin/xagent",
		"/usr/local/bin/xagent",
		"",
	} {
		if IsHomebrewManagedPath(p) {
			t.Errorf("expected IsHomebrewManagedPath(%q) = false", p)
		}
	}

	// CheckOnly must still succeed on Homebrew paths so `xagent update --check` works.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			w.Header().Set("Location", "https://github.com/atbe/xagent/releases/tag/v0.3.1")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	res, err := PerformUpgrade(context.Background(), UpgradeOptions{
		BaseURL:        srv.URL,
		CurrentVersion: "v0.3.0",
		OS:             "darwin",
		Arch:           "arm64",
		BinaryPath:     "/opt/homebrew/Cellar/xagent/0.3.0/bin/xagent",
		CheckOnly:      true,
		HTTPClient:     srv.Client(),
	})
	if err != nil || res.TargetVersion != "v0.3.1" || !res.CheckOnly {
		t.Fatalf("expected CheckOnly to succeed on Homebrew path, got res=%+v err=%v", res, err)
	}
}
