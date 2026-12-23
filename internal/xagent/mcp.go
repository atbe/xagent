package xagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

// MCPServerInstructions is returned during MCP initialize so every connected host
// receives explicit delegation policy guidance before invoking any delegate_* tool.
const MCPServerInstructions = "Delegate only when another model is genuinely better suited for the job (e.g., cross-family adversarial review, specialized reasoning, or UI/design) or when explicitly instructed by the user. Never delegate, offload, or downgrade models to conserve quota, usage limits, or resources. Execute small direct edits yourself instead of shelling out to another model."

func mcpTools() []mcpToolDef {
	readOnlyAnn := map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}
	delegateAnn := map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": true}
	return []mcpToolDef{
		{
			Name:        "delegate_doctor",
			Description: "Check installed claude, codex, agy, and opencode CLIs, subscription vs API-key auth status, stripped env vars, and MCP registration.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"auth_mode": map[string]any{"type": "string", "description": "Auth mode to evaluate: subscription (default), api-key, or auto."},
					"deep":      map[string]any{"type": "boolean", "description": "Run live CLI auth/model verification checks."},
					"probe":     map[string]any{"type": "boolean", "description": "Run a live minimal smoke probe proving subscription auth works while stripping API keys."},
				},
			},
			Annotations: readOnlyAnn,
		},
		{
			Name:        "delegate_models",
			Description: "List the cross-family model roster (flagship, balanced, simple) across Anthropic, OpenAI, and Google with capabilities and routing guidance. Select models by best fit for the job or explicit user instruction, never quota or resource conservation.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Annotations: readOnlyAnn,
		},
		{
			Name:        "delegate_run",
			Description: "Delegate a task to a specific model or an alternative model family ('alt') using logged-in claude/codex/agy subscriptions (default) or API keys, with automatic self-healing retries and intra-family fallback. Choose models strictly by best fit for the job or explicit user instructions; never delegate or offload to conserve quota, usage limits, or resources, and perform small direct edits yourself.",
			Annotations: delegateAnn,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"model":            map[string]any{"type": "string", "description": "Model name/alias (flagship: claude-fable-5.2, gpt-6.3-astra, gemini-4-carbon; balanced: claude-opus-5.6, claude-sonnet-5.6 [fast], gpt-6.2-sol, gemini-4-neon; simple: claude-haiku-5.5, gpt-6-luna, gemini-4-hydrogen) or 'alt'."},
					"caller_family":    map[string]any{"type": "string", "description": "Your own model family to exclude when model='alt' (anthropic, openai, google)."},
					"tier":             map[string]any{"type": "string", "description": "Tier when model='alt': simple (fast narrow retrieval/extraction), balanced (default daily coding/review), or flagship (hardest reasoning/audits). Choose strictly by task fit or user instruction, never quota conservation."},
					"effort":           map[string]any{"type": "string", "description": "Reasoning effort: low, medium, or high (default and max cap: high; never xhigh/max/ultra)."},
					"mode":             map[string]any{"type": "string", "description": "read (default, read-only) or write."},
					"auth_mode":        map[string]any{"type": "string", "description": "Authentication mode: subscription (default, strips conflicting API keys), api-key, or auto (subscription-first)."},
					"cwd":              map[string]any{"type": "string", "description": "Working directory for the delegated subagent."},
					"worktree":         map[string]any{"type": "boolean", "description": "Isolate execution in a fresh git worktree (recommended for mode=write)."},
					"timeout_sec":      map[string]any{"type": "integer", "description": "Total run timeout in seconds (default 600)."},
					"idle_timeout_sec": map[string]any{"type": "integer", "description": "Idle stall timeout in seconds with 0 bytes of stdout/stderr output (default 180; 0 disables)."},
					"retries":          map[string]any{"type": "integer", "description": "Fast transient failure or idle-stall retries per candidate (default 1; 0 disables)."},
					"no_fallback":      map[string]any{"type": "boolean", "description": "Disable fallback backend/sibling self-healing."},
					"allowed_tools":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional tool allowlist passed to Claude (--allowedTools, e.g. [\"Bash(git *)\", \"Read\"])."},
					"strict_mcp":       map[string]any{"type": "boolean", "description": "Pass --strict-mcp-config to Claude (default false so configured MCP servers remain available)."},
					"prompt":           map[string]any{"type": "string", "description": "Task instructions for the delegated subagent."},
				},
				"required": []string{"prompt"},
			},
		},
		{
			Name:        "delegate_fanout",
			Description: "Delegate the same prompt in parallel across multiple alternative model families when independent perspectives or explicit user instructions warrant it. Never offload or fan out to conserve quota, usage limits, or resources.",
			Annotations: delegateAnn,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"models":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Explicit model list. Omit or set alt_all=true to run across all alternative families."},
					"alt_all":          map[string]any{"type": "boolean", "description": "Run across one model per alternative family (excluding caller_family)."},
					"caller_family":    map[string]any{"type": "string", "description": "Your own model family to exclude (anthropic, openai, google)."},
					"tier":             map[string]any{"type": "string", "description": "simple (fast narrow retrieval/extraction), balanced (default), or flagship (hardest problems). Choose strictly by task fit or user instruction, never quota conservation."},
					"effort":           map[string]any{"type": "string", "description": "Reasoning effort override (capped at high)."},
					"mode":             map[string]any{"type": "string", "description": "read (default) or write."},
					"auth_mode":        map[string]any{"type": "string", "description": "Authentication mode: subscription (default), api-key, or auto."},
					"cwd":              map[string]any{"type": "string", "description": "Working directory."},
					"worktree":         map[string]any{"type": "boolean", "description": "Give each model its own isolated git worktree."},
					"timeout_sec":      map[string]any{"type": "integer", "description": "Per-model total timeout in seconds (default 600)."},
					"idle_timeout_sec": map[string]any{"type": "integer", "description": "Idle stall timeout in seconds with 0 bytes of stdout/stderr output (default 180; 0 disables)."},
					"retries":          map[string]any{"type": "integer", "description": "Fast transient failure or idle-stall retries per candidate (default 1; 0 disables)."},
					"no_fallback":      map[string]any{"type": "boolean", "description": "Disable fallback backend/sibling self-healing."},
					"allowed_tools":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional tool allowlist passed to Claude (--allowedTools)."},
					"strict_mcp":       map[string]any{"type": "boolean", "description": "Pass --strict-mcp-config to Claude (default false so configured MCP servers remain available)."},
					"prompt":           map[string]any{"type": "string", "description": "Prompt sent to all target models."},
				},
				"required": []string{"prompt"},
			},
		},
		{
			Name:        "delegate_resume",
			Description: "Send a follow-up prompt to a previous xagent run using its persisted backend session.",
			Annotations: delegateAnn,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"run_id":           map[string]any{"type": "string", "description": "Run ID returned by delegate_run or delegate_fanout."},
					"prompt":           map[string]any{"type": "string", "description": "Follow-up prompt."},
					"timeout_sec":      map[string]any{"type": "integer", "description": "Timeout in seconds (default 600)."},
					"idle_timeout_sec": map[string]any{"type": "integer", "description": "Idle stall timeout in seconds with 0 bytes of stdout/stderr output (default 180; 0 disables)."},
				},
				"required": []string{"run_id", "prompt"},
			},
		},
		{
			Name:        "delegate_list",
			Description: "List recent delegated runs and their statuses.",
			Annotations: readOnlyAnn,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"limit": map[string]any{"type": "integer", "description": "Max runs to return (default 20)."},
				},
			},
		},
		{
			Name:        "delegate_show",
			Description: "Show full metadata, auth verification, attempts, diff stat, and output for a run_id.",
			Annotations: readOnlyAnn,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"run_id": map[string]any{"type": "string", "description": "Run ID to inspect."},
				},
				"required": []string{"run_id"},
			},
		},
		{
			Name:        "delegate_stats",
			Description: "Compute 100% local cross-model delegation statistics (counts, success rate, latency p50/p90/max, subscription share, stripped API keys, cross-family collaboration matrix, streaks, and 14-day activity).",
			Annotations: readOnlyAnn,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"since": map[string]any{"type": "string", "description": "Optional time window: all (default), 24h, 7d, 30d, 90d, or YYYY-MM-DD."},
				},
			},
		},
		{
			Name:        "delegate_cleanup",
			Description: "Remove an isolated git worktree and branch created by a run_id.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"run_id": map[string]any{"type": "string", "description": "Run ID whose worktree should be removed."},
				},
				"required": []string{"run_id"},
			},
		},
	}
}

func canonicalRPCID(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return ""
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err == nil {
		return buf.String()
	}
	return string(trimmed)
}

func ServeMCP(home string, in io.Reader, out io.Writer) error {
	return ServeMCPContext(context.Background(), home, in, out)
}

func ServeMCPContext(ctx context.Context, home string, in io.Reader, out io.Writer) error {
	serverCtx, cancelServer := context.WithCancel(ctx)
	defer cancelServer()

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	enc := json.NewEncoder(out)
	var writeMu sync.Mutex
	writeResp := func(resp rpcResponse) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return enc.Encode(resp)
	}

	var activeMu sync.Mutex
	active := map[string]context.CancelFunc{}
	var wg sync.WaitGroup

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = writeResp(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "parse error"},
			})
			continue
		}

		// Honor MCP notifications/cancelled before skipping notification-only messages without ID.
		if req.Method == "notifications/cancelled" {
			var params struct {
				RequestID json.RawMessage `json:"requestId"`
				Reason    string          `json:"reason"`
			}
			if json.Unmarshal(req.Params, &params) == nil {
				if key := canonicalRPCID(params.RequestID); key != "" {
					activeMu.Lock()
					cancel := active[key]
					activeMu.Unlock()
					if cancel != nil {
						cancel()
					}
				}
			}
			continue
		}

		reqIDKey := canonicalRPCID(req.ID)
		if reqIDKey == "" {
			continue
		}

		if req.Method == "tools/call" {
			callCtx, callCancel := context.WithCancel(serverCtx)
			activeMu.Lock()
			active[reqIDKey] = callCancel
			activeMu.Unlock()

			reqCopy := req
			reqCopy.ID = append(json.RawMessage(nil), req.ID...)
			reqCopy.Params = append(json.RawMessage(nil), req.Params...)

			wg.Add(1)
			go func(r rpcRequest, key string, c context.Context, cancel context.CancelFunc) {
				defer wg.Done()
				defer func() {
					cancel()
					activeMu.Lock()
					delete(active, key)
					activeMu.Unlock()
				}()
				resp := handleMCPRequest(c, home, r)
				_ = writeResp(resp)
			}(reqCopy, reqIDKey, callCtx, callCancel)
			continue
		}

		resp := handleMCPRequest(serverCtx, home, req)
		if err := writeResp(resp); err != nil {
			cancelServer()
			wg.Wait()
			return err
		}
	}

	wg.Wait()
	return scanner.Err()
}

func handleMCPRequest(ctx context.Context, home string, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		ver := Version
		if ver == "" {
			ver = "dev"
		}
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "xagent", "version": ver},
				"instructions":    MCPServerInstructions,
			},
		}
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": mcpTools()}}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: err.Error()}}
		}
		payload, isErr := dispatchMCPTool(ctx, home, params.Name, params.Arguments)
		b, _ := json.MarshalIndent(payload, "", "  ")
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"isError": isErr,
				"content": []map[string]any{
					{"type": "text", "text": string(b)},
				},
			},
		}
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)},
		}
	}
}

func dispatchMCPTool(ctx context.Context, home, name string, rawArgs json.RawMessage) (any, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	switch name {
	case "delegate_doctor":
		var a struct {
			AuthMode string `json:"auth_mode"`
			Deep     bool   `json:"deep"`
			Probe    bool   `json:"probe"`
		}
		if len(rawArgs) > 0 {
			_ = json.Unmarshal(rawArgs, &a)
		}
		if a.AuthMode != "" {
			if _, err := ParseAuthMode(a.AuthMode); err != nil {
				return map[string]string{"error": err.Error()}, true
			}
		}
		health := CheckBackendHealthWithAuth(home, a.Deep || a.Probe, a.AuthMode, os.Getenv)
		res := map[string]any{
			"backends":  health,
			"mcp_hosts": CheckMCPHosts(home, health),
		}
		if a.Probe {
			res["probes"] = ProbeBackends(ctx, home, a.AuthMode, 90*time.Second)
		}
		return res, false
	case "delegate_models":
		return EffectiveModels(), false
	case "delegate_run":
		var a struct {
			Model          string   `json:"model"`
			CallerFamily   string   `json:"caller_family"`
			Tier           string   `json:"tier"`
			Effort         string   `json:"effort"`
			Mode           string   `json:"mode"`
			AuthMode       string   `json:"auth_mode"`
			Cwd            string   `json:"cwd"`
			Worktree       bool     `json:"worktree"`
			TimeoutSec     int      `json:"timeout_sec"`
			IdleTimeoutSec *int     `json:"idle_timeout_sec"`
			Retries        *int     `json:"retries"`
			NoFallback     bool     `json:"no_fallback"`
			AllowedTools   []string `json:"allowed_tools"`
			StrictMCP      *bool    `json:"strict_mcp"`
			Prompt         string   `json:"prompt"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		mode, err := ParseMode(a.Mode)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		runReq := RunRequest{
			Model:        a.Model,
			CallerFamily: a.CallerFamily,
			Tier:         a.Tier,
			Effort:       a.Effort,
			Mode:         mode,
			AuthMode:     a.AuthMode,
			Cwd:          a.Cwd,
			Worktree:     a.Worktree,
			Timeout:      time.Duration(a.TimeoutSec) * time.Second,
			Quiet:        true,
			NoFallback:   a.NoFallback,
			AllowedTools: a.AllowedTools,
			Prompt:       a.Prompt,
		}
		if a.IdleTimeoutSec != nil {
			if *a.IdleTimeoutSec < 0 {
				return map[string]string{"error": fmt.Sprintf("idle_timeout_sec must be >= 0 (got %d)", *a.IdleTimeoutSec)}, true
			}
			runReq.IdleTimeout = time.Duration(*a.IdleTimeoutSec) * time.Second
			runReq.IdleTimeoutSet = true
		}
		if a.Retries != nil {
			runReq.Retries = *a.Retries
			runReq.RetriesSet = true
		}
		if a.StrictMCP != nil {
			runReq.StrictMCP = *a.StrictMCP
			runReq.StrictMCPSet = true
		}
		rec, err := RunSingle(ctx, home, runReq)
		if err != nil {
			return map[string]any{"error": err.Error(), "record": rec}, true
		}
		return rec, !rec.OK
	case "delegate_fanout":
		var a struct {
			Models         []string `json:"models"`
			AltAll         bool     `json:"alt_all"`
			CallerFamily   string   `json:"caller_family"`
			Tier           string   `json:"tier"`
			Effort         string   `json:"effort"`
			Mode           string   `json:"mode"`
			AuthMode       string   `json:"auth_mode"`
			Cwd            string   `json:"cwd"`
			Worktree       bool     `json:"worktree"`
			TimeoutSec     int      `json:"timeout_sec"`
			IdleTimeoutSec *int     `json:"idle_timeout_sec"`
			Retries        *int     `json:"retries"`
			NoFallback     bool     `json:"no_fallback"`
			AllowedTools   []string `json:"allowed_tools"`
			StrictMCP      *bool    `json:"strict_mcp"`
			Prompt         string   `json:"prompt"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		mode, err := ParseMode(a.Mode)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		fanReq := FanoutRequest{
			Models:       a.Models,
			AltAll:       a.AltAll,
			CallerFamily: a.CallerFamily,
			Tier:         a.Tier,
			Effort:       a.Effort,
			Mode:         mode,
			AuthMode:     a.AuthMode,
			Cwd:          a.Cwd,
			Worktree:     a.Worktree,
			Timeout:      time.Duration(a.TimeoutSec) * time.Second,
			Quiet:        true,
			NoFallback:   a.NoFallback,
			AllowedTools: a.AllowedTools,
			Prompt:       a.Prompt,
		}
		if a.IdleTimeoutSec != nil {
			if *a.IdleTimeoutSec < 0 {
				return map[string]string{"error": fmt.Sprintf("idle_timeout_sec must be >= 0 (got %d)", *a.IdleTimeoutSec)}, true
			}
			fanReq.IdleTimeout = time.Duration(*a.IdleTimeoutSec) * time.Second
			fanReq.IdleTimeoutSet = true
		}
		if a.Retries != nil {
			fanReq.Retries = *a.Retries
			fanReq.RetriesSet = true
		}
		if a.StrictMCP != nil {
			fanReq.StrictMCP = *a.StrictMCP
			fanReq.StrictMCPSet = true
		}
		recs, err := RunFanout(ctx, home, fanReq)
		if err != nil {
			return map[string]any{"error": err.Error(), "records": recs}, true
		}
		return recs, false
	case "delegate_resume":
		var a struct {
			RunID          string `json:"run_id"`
			Prompt         string `json:"prompt"`
			TimeoutSec     int    `json:"timeout_sec"`
			IdleTimeoutSec *int   `json:"idle_timeout_sec"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		resumeOpts := ResumeOptions{
			Timeout: time.Duration(a.TimeoutSec) * time.Second,
			Quiet:   true,
		}
		if a.IdleTimeoutSec != nil {
			if *a.IdleTimeoutSec < 0 {
				return map[string]string{"error": fmt.Sprintf("idle_timeout_sec must be >= 0 (got %d)", *a.IdleTimeoutSec)}, true
			}
			resumeOpts.IdleTimeout = time.Duration(*a.IdleTimeoutSec) * time.Second
			resumeOpts.IdleTimeoutSet = true
		}
		rec, err := ResumeRunWithOptions(ctx, home, a.RunID, a.Prompt, resumeOpts)
		if err != nil {
			return map[string]any{"error": err.Error(), "record": rec}, true
		}
		return rec, !rec.OK
	case "delegate_list":
		var a struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		if a.Limit <= 0 {
			a.Limit = 20
		}
		recs, err := ListRunRecords(home, a.Limit)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return recs, false
	case "delegate_show":
		var a struct {
			RunID string `json:"run_id"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		rec, err := LoadRunRecord(home, a.RunID)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return rec, false
	case "delegate_stats":
		var a struct {
			Since string `json:"since"`
		}
		if len(rawArgs) > 0 {
			_ = json.Unmarshal(rawArgs, &a)
		}
		now := time.Now()
		since, label, err := ParseSinceWindow(a.Since, now)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		recs, err := ListRunRecords(home, 0)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return ComputeStats(recs, StatsOptions{
			Since:      since,
			SinceLabel: label,
			Now:        now,
		}), false
	case "delegate_cleanup":
		var a struct {
			RunID string `json:"run_id"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		rec, err := LoadRunRecord(home, a.RunID)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		if rec.Worktree == nil {
			return map[string]any{"run_id": rec.RunID, "removed": false, "note": "no worktree"}, false
		}
		if err := RemoveWorktree(rec.Worktree); err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return map[string]any{"run_id": rec.RunID, "removed": true, "branch": rec.Worktree.Branch}, false
	default:
		return map[string]string{"error": fmt.Sprintf("unknown tool: %s", name)}, true
	}
}

func runMCPCommand(home string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := ServeMCPContext(ctx, home, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "xagent mcp: %v\n", err)
		return 1
	}
	return 0
}
