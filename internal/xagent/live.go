package xagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultIdleTimeout kills genuinely stalled subprocesses that emit 0 bytes
	// on stdout and stderr for this duration. Set to 0 to disable.
	DefaultIdleTimeout = 3 * time.Minute

	defaultProgressThrottle  = 5 * time.Second
	defaultProgressHeartbeat = 10 * time.Second
)

// ErrIdleTimeout indicates a subprocess was killed by the idle-stall watchdog
// after emitting 0 bytes on stdout and stderr for the configured idle timeout.
var ErrIdleTimeout = errors.New("idle stall")

// LiveEvent is a normalized activity event parsed from a line of live.jsonl.
type LiveEvent struct {
	Kind    string // attempt, init, turn, tool_use, tool_result, text, result, error, stderr, stdout
	Tool    string
	Detail  string
	IsError bool
}

// isTerminalRunStatus reports whether a RunRecord status is terminal.
func isTerminalRunStatus(status string) bool {
	switch status {
	case "completed", "failed", "timed_out", "interrupted":
		return true
	default:
		return false
	}
}

func stderrIsTerminal() bool {
	fi, err := os.Stderr.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// LiveLogPath returns the path to a run's live JSONL stream file.
func LiveLogPath(runDir string) string {
	return filepath.Join(runDir, "live.jsonl")
}

// commandObserver captures live stdout/stderr activity, writes lines to live.jsonl,
// tracks the last activity timestamp for the idle watchdog, and forwards parsed events.
type commandObserver struct {
	mu           sync.Mutex
	file         *os.File
	lastActivity atomic.Int64
	onEvent      func(LiveEvent)
}

func newCommandObserver(livePath string, onEvent func(LiveEvent)) *commandObserver {
	obs := &commandObserver{onEvent: onEvent}
	obs.lastActivity.Store(time.Now().UnixNano())
	if livePath != "" {
		if f, err := os.OpenFile(livePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			obs.file = f
		}
	}
	return obs
}

func (o *commandObserver) Close() {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.file != nil {
		_ = o.file.Close()
		o.file = nil
	}
}

func (o *commandObserver) Touch() {
	if o == nil {
		return
	}
	o.lastActivity.Store(time.Now().UnixNano())
}

func (o *commandObserver) LastActivity() time.Time {
	if o == nil {
		return time.Now()
	}
	return time.Unix(0, o.lastActivity.Load())
}

func (o *commandObserver) WriteAttemptMarker(attempt int, backend Backend, canonical string) {
	if o == nil {
		return
	}
	rec := map[string]any{
		"type":    "xagent.attempt",
		"attempt": attempt,
		"backend": string(backend),
		"model":   canonical,
		"ts":      time.Now().UTC().Format(time.RFC3339),
	}
	if b, err := json.Marshal(rec); err == nil {
		o.appendRawLine(b)
	}
}

func (o *commandObserver) appendRawLine(line []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.file == nil {
		return
	}
	_, _ = o.file.Write(line)
	_, _ = o.file.Write([]byte{'\n'})
}

func (o *commandObserver) handleLine(stream string, raw []byte) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return
	}
	var jsonLine []byte
	if stream == "stdout" && trimmed[0] == '{' && json.Valid(trimmed) {
		jsonLine = trimmed
	} else {
		kind := "xagent.stdout"
		if stream == "stderr" {
			kind = "xagent.stderr"
		}
		wrapped := map[string]any{
			"type": kind,
			"ts":   time.Now().UTC().Format(time.RFC3339),
			"text": string(trimmed),
		}
		if b, err := json.Marshal(wrapped); err == nil {
			jsonLine = b
		}
	}
	if len(jsonLine) > 0 {
		o.appendRawLine(jsonLine)
		if o.onEvent != nil {
			for _, ev := range ParseLiveLine(jsonLine) {
				o.onEvent(ev)
			}
		}
	}
}

// streamCaptureWriter tees bytes into a memory buffer while updating the observer's
// activity timestamp and forwarding newline-delimited lines to live.jsonl.
type streamCaptureWriter struct {
	stream  string
	buf     *bytes.Buffer
	obs     *commandObserver
	pending bytes.Buffer
}

func (w *streamCaptureWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if w.obs != nil {
		w.obs.Touch()
	}
	_, _ = w.buf.Write(p)
	if w.obs != nil {
		_, _ = w.pending.Write(p)
		for {
			data := w.pending.Bytes()
			idx := bytes.IndexByte(data, '\n')
			if idx < 0 {
				break
			}
			line := append([]byte(nil), data[:idx]...)
			w.pending.Next(idx + 1)
			w.obs.handleLine(w.stream, line)
		}
	}
	return len(p), nil
}

func (w *streamCaptureWriter) Flush() {
	if w.obs == nil || w.pending.Len() == 0 {
		return
	}
	line := append([]byte(nil), w.pending.Bytes()...)
	w.pending.Reset()
	w.obs.handleLine(w.stream, line)
}

// ParseLiveLine parses one JSONL line from live.jsonl (Claude stream-json, Codex --json,
// AGY JSON, or xagent.* synthetic events) into zero or more normalized LiveEvents.
func ParseLiveLine(raw []byte) []LiveEvent {
	line := bytes.TrimSpace(raw)
	if len(line) == 0 {
		return nil
	}
	if line[0] != '{' {
		return []LiveEvent{{Kind: "stdout", Detail: singleLineSnippet(string(line), 140)}}
	}

	var envelope struct {
		Type           string          `json:"type"`
		Subtype        string          `json:"subtype"`
		Attempt        int             `json:"attempt"`
		Backend        string          `json:"backend"`
		Model          string          `json:"model"`
		Text           string          `json:"text"`
		SessionID      string          `json:"session_id"`
		ThreadID       string          `json:"thread_id"`
		ConversationID string          `json:"conversation_id"`
		Status         string          `json:"status"`
		Response       string          `json:"response"`
		Error          string          `json:"error"`
		Result         string          `json:"result"`
		IsError        bool            `json:"is_error"`
		NumTurns       int             `json:"num_turns"`
		TotalCostUSD   float64         `json:"total_cost_usd"`
		MessageText    string          `json:"message_text"`
		MessageRaw     json.RawMessage `json:"message"`
		Item           struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Command  string `json:"command"`
			Tool     string `json:"tool"`
			Server   string `json:"server"`
			Status   string `json:"status"`
			ExitCode *int   `json:"exit_code"`
		} `json:"item"`
		Usage struct {
			InputTokens       int `json:"input_tokens"`
			CachedInputTokens int `json:"cached_input_tokens"`
			OutputTokens      int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(line, &envelope); err != nil {
		return nil
	}

	switch envelope.Type {
	case "xagent.attempt":
		return []LiveEvent{{
			Kind:   "attempt",
			Detail: fmt.Sprintf("attempt %d: %s (%s)", envelope.Attempt, envelope.Model, envelope.Backend),
		}}
	case "xagent.stderr":
		s := singleLineSnippet(envelope.Text, 140)
		if s == "" {
			return nil
		}
		return []LiveEvent{{Kind: "stderr", Tool: "stderr", Detail: s}}
	case "xagent.stdout":
		s := singleLineSnippet(envelope.Text, 140)
		if s == "" {
			return nil
		}
		return []LiveEvent{{Kind: "stdout", Detail: s}}

	// Claude stream-json events
	case "system":
		if envelope.Subtype == "init" {
			detail := "session started"
			if envelope.SessionID != "" {
				detail = "session=" + truncateRunes(envelope.SessionID, 24)
			}
			return []LiveEvent{{Kind: "init", Tool: "init", Detail: detail}}
		}
		return nil
	case "assistant":
		return parseClaudeAssistantMessage(envelope.MessageRaw)
	case "user":
		return parseClaudeUserMessage(envelope.MessageRaw)
	case "result":
		var parts []string
		if envelope.Subtype != "" {
			parts = append(parts, envelope.Subtype)
		} else if envelope.IsError {
			parts = append(parts, "error")
		} else {
			parts = append(parts, "success")
		}
		if envelope.NumTurns > 0 {
			parts = append(parts, fmt.Sprintf("%d turns", envelope.NumTurns))
		}
		if envelope.TotalCostUSD > 0 {
			parts = append(parts, fmt.Sprintf("list~$%.4f", envelope.TotalCostUSD))
		}
		if snip := singleLineSnippet(envelope.Result, 100); snip != "" {
			parts = append(parts, snip)
		}
		return []LiveEvent{{
			Kind:    "result",
			Tool:    "result",
			Detail:  strings.Join(parts, " | "),
			IsError: envelope.IsError,
		}}

	// Codex --json events
	case "thread.started":
		detail := "thread started"
		if envelope.ThreadID != "" {
			detail = "thread=" + truncateRunes(envelope.ThreadID, 24)
		}
		return []LiveEvent{{Kind: "init", Tool: "init", Detail: detail}}
	case "turn.started":
		return []LiveEvent{{Kind: "turn", Tool: "thinking", Detail: "turn started"}}
	case "item.started":
		switch envelope.Item.Type {
		case "command_execution":
			return []LiveEvent{{Kind: "tool_use", Tool: "Bash", Detail: singleLineSnippet(envelope.Item.Command, 120)}}
		case "mcp_tool_call":
			toolName := envelope.Item.Tool
			if toolName == "" {
				toolName = "mcp"
			}
			return []LiveEvent{{Kind: "tool_use", Tool: toolName, Detail: envelope.Item.Server}}
		case "file_change":
			return []LiveEvent{{Kind: "tool_use", Tool: "Edit", Detail: "file change"}}
		}
		return nil
	case "item.completed":
		switch envelope.Item.Type {
		case "agent_message":
			if s := singleLineSnippet(envelope.Item.Text, 140); s != "" {
				return []LiveEvent{{Kind: "text", Tool: "reply", Detail: s}}
			}
		case "reasoning":
			if s := singleLineSnippet(envelope.Item.Text, 120); s != "" {
				return []LiveEvent{{Kind: "turn", Tool: "reasoning", Detail: s}}
			}
		case "command_execution":
			if envelope.Item.ExitCode != nil && *envelope.Item.ExitCode != 0 {
				return []LiveEvent{{
					Kind:    "tool_result",
					Tool:    "Bash",
					Detail:  fmt.Sprintf("exit=%d (%s)", *envelope.Item.ExitCode, singleLineSnippet(envelope.Item.Command, 80)),
					IsError: true,
				}}
			}
		case "file_change":
			return []LiveEvent{{Kind: "tool_use", Tool: "Edit", Detail: "applied file change"}}
		}
		return nil
	case "turn.completed":
		return []LiveEvent{{
			Kind: "result",
			Tool: "result",
			Detail: fmt.Sprintf("turn complete | in=%d cached=%d out=%d",
				envelope.Usage.InputTokens, envelope.Usage.CachedInputTokens, envelope.Usage.OutputTokens),
		}}
	case "error", "turn.failed":
		msg := ""
		if len(envelope.MessageRaw) > 0 {
			_ = json.Unmarshal(envelope.MessageRaw, &msg)
		}
		if msg == "" {
			msg = envelope.Error
		}
		return []LiveEvent{{
			Kind:    "error",
			Tool:    "error",
			Detail:  singleLineSnippet(msg, 140),
			IsError: true,
		}}
	}

	// AGY final JSON payload (no "type" field, has conversation_id / response / error).
	if envelope.ConversationID != "" || envelope.Response != "" || envelope.Error != "" {
		isErr := strings.EqualFold(envelope.Status, "ERROR") || strings.EqualFold(envelope.Status, "FAILED") || envelope.Error != ""
		detail := singleLineSnippet(envelope.Response, 120)
		if detail == "" {
			detail = singleLineSnippet(envelope.Error, 120)
		}
		if detail == "" {
			detail = strings.ToLower(envelope.Status)
		}
		return []LiveEvent{{
			Kind:    "result",
			Tool:    "result",
			Detail:  detail,
			IsError: isErr,
		}}
	}
	return nil
}

func parseClaudeAssistantMessage(raw json.RawMessage) []LiveEvent {
	if len(raw) == 0 {
		return nil
	}
	var msg struct {
		Content []struct {
			Type  string         `json:"type"`
			Name  string         `json:"name"`
			Text  string         `json:"text"`
			Input map[string]any `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil
	}
	var out []LiveEvent
	for _, block := range msg.Content {
		switch block.Type {
		case "tool_use":
			toolName := strings.TrimSpace(block.Name)
			if toolName == "" {
				toolName = "tool"
			}
			out = append(out, LiveEvent{
				Kind:   "tool_use",
				Tool:   toolName,
				Detail: summarizeToolInput(toolName, block.Input),
			})
		case "text":
			if s := singleLineSnippet(block.Text, 140); s != "" {
				out = append(out, LiveEvent{
					Kind:   "text",
					Tool:   "reply",
					Detail: s,
				})
			}
		}
	}
	return out
}

func parseClaudeUserMessage(raw json.RawMessage) []LiveEvent {
	if len(raw) == 0 {
		return nil
	}
	var msg struct {
		Content []struct {
			Type    string `json:"type"`
			IsError bool   `json:"is_error"`
			Content any    `json:"content"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil
	}
	var out []LiveEvent
	for _, block := range msg.Content {
		if block.Type == "tool_result" && block.IsError {
			detail := "tool error"
			if s, ok := block.Content.(string); ok && strings.TrimSpace(s) != "" {
				detail = singleLineSnippet(s, 120)
			}
			out = append(out, LiveEvent{
				Kind:    "tool_result",
				Tool:    "tool_result",
				Detail:  detail,
				IsError: true,
			})
		}
	}
	return out
}

func summarizeToolInput(toolName string, input map[string]any) string {
	if len(input) == 0 {
		return ""
	}
	keys := []string{"command", "file_path", "path", "pattern", "query", "url", "description", "prompt"}
	for _, k := range keys {
		if v, ok := input[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return singleLineSnippet(s, 100)
			}
		}
	}
	_ = toolName
	b, err := json.Marshal(input)
	if err != nil {
		return ""
	}
	return singleLineSnippet(string(b), 100)
}

func singleLineSnippet(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.Join(strings.Fields(s), " ")
	return truncateRunes(s, maxLen)
}

// FormatLiveEvent renders a LiveEvent into a concise human-readable log line.
func FormatLiveEvent(ev LiveEvent, turnNum int) string {
	switch ev.Kind {
	case "attempt":
		return "--- " + ev.Detail + " ---"
	case "init":
		return "[init] " + ev.Detail
	case "turn":
		if ev.Detail != "" {
			return fmt.Sprintf("[turn %d] %s", turnNum, ev.Detail)
		}
		return fmt.Sprintf("[turn %d]", turnNum)
	case "tool_use":
		if ev.Detail != "" {
			return fmt.Sprintf("[turn %d] tool: %s (%s)", turnNum, ev.Tool, ev.Detail)
		}
		return fmt.Sprintf("[turn %d] tool: %s", turnNum, ev.Tool)
	case "tool_result":
		if ev.IsError {
			return fmt.Sprintf("[turn %d] tool_error: %s", turnNum, ev.Detail)
		}
		return ""
	case "text":
		return fmt.Sprintf("[turn %d] text: %s", turnNum, ev.Detail)
	case "result":
		if ev.IsError {
			return "[result:error] " + ev.Detail
		}
		return "[result] " + ev.Detail
	case "error":
		return "[error] " + ev.Detail
	case "stderr":
		return "[stderr] " + ev.Detail
	case "stdout":
		return "[stdout] " + ev.Detail
	default:
		return ""
	}
}

// ProgressTracker emits throttled, concise stderr progress heartbeats for active runs.
type ProgressTracker struct {
	mu        sync.Mutex
	out       io.Writer
	model     string
	start     time.Time
	throttle  time.Duration
	heartbeat time.Duration
	turns     int
	lastLabel string
	lastEmit  time.Time
	stopped   bool
	stopCh    chan struct{}
	doneCh    chan struct{}
}

// NewProgressTracker creates and starts a throttled progress reporter.
func NewProgressTracker(out io.Writer, model string, throttle, heartbeat time.Duration) *ProgressTracker {
	if out == nil {
		out = os.Stderr
	}
	if throttle <= 0 {
		throttle = defaultProgressThrottle
	}
	if heartbeat <= 0 {
		heartbeat = defaultProgressHeartbeat
	}
	pt := &ProgressTracker{
		out:       out,
		model:     model,
		start:     time.Now(),
		throttle:  throttle,
		heartbeat: heartbeat,
		lastLabel: "starting",
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}
	go pt.loop()
	return pt
}

func (p *ProgressTracker) loop() {
	defer close(p.doneCh)
	ticker := time.NewTicker(p.heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-p.stopCh:
			return
		case <-ticker.C:
			p.mu.Lock()
			if !p.stopped && (p.lastEmit.IsZero() || time.Since(p.lastEmit) >= p.throttle) {
				p.emitLocked()
			}
			p.mu.Unlock()
		}
	}
}

// SetModel updates the displayed model name (e.g., after fallback to a sibling model).
func (p *ProgressTracker) SetModel(model string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.model = model
	p.mu.Unlock()
}

// Observe processes a live event and emits a throttled progress line when due.
func (p *ProgressTracker) Observe(ev LiveEvent) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return
	}
	significant := false
	switch ev.Kind {
	case "tool_use":
		p.turns++
		if ev.Tool != "" {
			p.lastLabel = ev.Tool
		} else {
			p.lastLabel = "tool"
		}
		significant = true
	case "turn":
		p.turns++
		if ev.Tool != "" {
			p.lastLabel = ev.Tool
		} else {
			p.lastLabel = "thinking"
		}
		significant = true
	case "text":
		if p.turns == 0 {
			p.turns = 1
		}
		p.lastLabel = "reply"
		significant = true
	case "init":
		p.lastLabel = "init"
	case "result":
		p.lastLabel = "done"
		significant = true
	case "error":
		p.lastLabel = "error"
		significant = true
	}

	if significant && (p.lastEmit.IsZero() || time.Since(p.lastEmit) >= p.throttle) {
		p.emitLocked()
	}
}

func (p *ProgressTracker) emitLocked() {
	line := FormatProgressLine(time.Since(p.start), p.model, p.turns, p.lastLabel)
	_, _ = fmt.Fprintln(p.out, line)
	p.lastEmit = time.Now()
}

// Stop terminates the background heartbeat goroutine cleanly.
func (p *ProgressTracker) Stop() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	p.stopped = true
	close(p.stopCh)
	p.mu.Unlock()
	<-p.doneCh
}

// FormatProgressLine formats a single concise stderr heartbeat line.
func FormatProgressLine(elapsed time.Duration, model string, turns int, last string) string {
	unit := "turns"
	if turns == 1 {
		unit = "turn"
	}
	if last == "" {
		last = "working"
	}
	return fmt.Sprintf("[%s] %s | %d %s | last: %s", formatHeartbeatElapsed(elapsed), model, turns, unit, last)
}

func formatHeartbeatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Seconds())
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	return fmt.Sprintf("%dm%02ds", sec/60, sec%60)
}

// StreamRunLogs reads and formats live.jsonl for a run, optionally following (-f)
// until meta.json reaches a terminal status or ctx is cancelled.
func StreamRunLogs(ctx context.Context, home, runID string, follow, raw bool, out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	rec, err := LoadRunRecord(home, runID)
	if err != nil {
		return err
	}
	runDir := rec.ArtifactsDir
	if runDir == "" {
		runDir = filepath.Join(RunsDir(home), runID)
	}
	livePath := LiveLogPath(runDir)

	var (
		offset    int64
		partial   []byte
		turnCount int
		printed   bool
	)

	drainFile := func(path string) error {
		f, openErr := os.Open(path)
		if openErr != nil {
			if os.IsNotExist(openErr) {
				return nil
			}
			return openErr
		}
		defer func() { _ = f.Close() }()

		if offset > 0 {
			if _, seekErr := f.Seek(offset, io.SeekStart); seekErr != nil {
				return seekErr
			}
		}
		chunk, readErr := io.ReadAll(f)
		if readErr != nil {
			return readErr
		}
		if len(chunk) == 0 {
			return nil
		}
		offset += int64(len(chunk))
		partial = append(partial, chunk...)

		for {
			idx := bytes.IndexByte(partial, '\n')
			if idx < 0 {
				break
			}
			line := append([]byte(nil), partial[:idx]...)
			partial = partial[idx+1:]
			printed = emitLogLine(line, raw, &turnCount, out) || printed
		}
		return nil
	}

	flushPartial := func() {
		if len(bytes.TrimSpace(partial)) == 0 {
			return
		}
		line := append([]byte(nil), partial...)
		partial = nil
		printed = emitLogLine(line, raw, &turnCount, out) || printed
	}

	// Non-follow mode: read live.jsonl if present, else fall back to raw.stdout for older runs.
	if !follow {
		if _, statErr := os.Stat(livePath); statErr == nil {
			if err := drainFile(livePath); err != nil {
				return err
			}
			flushPartial()
			if !printed {
				_, _ = fmt.Fprintf(out, "no activity events recorded for %s (status=%s)\n", runID, rec.Status)
			}
			return nil
		}
		rawStdoutPath := filepath.Join(runDir, "raw.stdout")
		if _, statErr := os.Stat(rawStdoutPath); statErr == nil {
			if err := drainFile(rawStdoutPath); err != nil {
				return err
			}
			flushPartial()
			if !printed {
				_, _ = fmt.Fprintf(out, "no activity events recorded for %s (status=%s)\n", runID, rec.Status)
			}
			return nil
		}
		_, _ = fmt.Fprintf(out, "no live logs recorded for %s (status=%s)\n", runID, rec.Status)
		return nil
	}

	// Follow mode: poll live.jsonl and meta.json until terminal status + final drain or ctx cancel.
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		if err := drainFile(livePath); err != nil {
			return err
		}
		latest, loadErr := LoadRunRecord(home, runID)
		if loadErr == nil && isTerminalRunStatus(latest.Status) {
			// Final drain to guarantee the closing result event is printed before exit.
			if err := drainFile(livePath); err != nil {
				return err
			}
			flushPartial()
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func emitLogLine(line []byte, raw bool, turnCount *int, out io.Writer) bool {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return false
	}
	if raw {
		_, _ = out.Write(trimmed)
		_, _ = out.Write([]byte{'\n'})
		return true
	}
	events := ParseLiveLine(trimmed)
	anyPrinted := false
	for _, ev := range events {
		if ev.Kind == "tool_use" || ev.Kind == "turn" {
			*turnCount++
		} else if ev.Kind == "text" && *turnCount == 0 {
			*turnCount = 1
		}
		if formatted := FormatLiveEvent(ev, *turnCount); formatted != "" {
			_, _ = fmt.Fprintln(out, formatted)
			anyPrinted = true
		}
	}
	return anyPrinted
}
