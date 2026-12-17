package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"tgwebproxy/internal/domain"
	agentv1 "tgwebproxy/proto/agent/v1"
)

// Only a node operator can assign a dedicated Caddy unit. On shared hosts the
// system-wide Caddy journal stays off limits even for summaries.
func (h *Handler) logSummary(ctx context.Context, req *agentv1.LogSummaryRequest) *agentv1.Response {
	unit := req.GetService()
	if !domain.Engine(h.cfg.Engine).LogService(unit) || req.GetLines() < 1 || req.GetLines() > domain.MaxLogSummaryLines {
		return errResp(errorf("invalid log summary request"))
	}
	if unit == "caddy" {
		unit = h.cfg.CaddyUnit
		if h.cfg.BehindHAProxy && unit == "caddy" {
			return errResp(errorf("log summary unavailable"))
		}
	}

	// Unary calls on the long-lived agent session don't carry the caller's
	// deadline. Bound the journal process itself as well as the number of events.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	raw, err := h.exec.Run(ctx, "journalctl", "--quiet", "--no-pager", "-o", "json",
		"--output-fields=MESSAGE,PRIORITY", "-u", unit+".service", "-n", strconv.Itoa(int(req.Lines)))
	if err != nil {
		return errResp(errorf("journal read failed"))
	}
	summary := &agentv1.LogSummary{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var row struct {
			Timestamp string          `json:"__REALTIME_TIMESTAMP"`
			Priority  string          `json:"PRIORITY"`
			Message   json.RawMessage `json:"MESSAGE"`
		}
		err := dec.Decode(&row)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return errResp(errorf("journal data unavailable"))
		}
		// journald JSON represents ANSI-colored output as a byte array and
		// long fields as null. Keep the priority and time for invisible text.
		var msg string
		if len(row.Message) > 0 && row.Message[0] == '[' {
			var b []byte
			if json.Unmarshal(row.Message, &b) == nil {
				msg = string(b)
			}
		} else {
			_ = json.Unmarshal(row.Message, &msg)
		}
		us, _ := strconv.ParseInt(row.Timestamp, 10, 64)
		summary.Items = append(summary.Items, classifyLogEntry(us/1000, row.Priority, msg))
	}
	return &agentv1.Response{Body: &agentv1.Response_LogSummary{LogSummary: summary}}
}

// systemd captures stdout at info priority. Prefer the application's structured
// severity (Caddy and the agent) or tracing prefix (Telemt) when present.
var tracingLevel = regexp.MustCompile(`^(?:\S+T\S+\s+)?(ERROR|WARN|INFO|DEBUG|TRACE)\s+`)

var ansiEscape = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

func classifyLogEntry(ms int64, priority, message string) *agentv1.LogEvent {
	message = strings.TrimSpace(ansiEscape.ReplaceAllString(message, ""))
	var structured struct {
		Level string `json:"level"`
		Msg   string `json:"msg"`
	}
	if strings.HasPrefix(message, "{") && json.Unmarshal([]byte(message), &structured) == nil {
		message = structured.Msg
	} else if m := tracingLevel.FindStringSubmatch(message); m != nil {
		structured.Level = m[1]
	}
	level := agentv1.LogEvent_UNKNOWN
	switch strings.ToLower(structured.Level) {
	case "error", "fatal", "panic":
		level = agentv1.LogEvent_ERROR
	case "warn", "warning":
		level = agentv1.LogEvent_WARNING
	case "info", "debug", "trace":
		level = agentv1.LogEvent_INFO
	default:
		switch priority {
		case "0", "1", "2", "3":
			level = agentv1.LogEvent_ERROR
		case "4":
			level = agentv1.LogEvent_WARNING
		case "5", "6", "7":
			level = agentv1.LogEvent_INFO
		}
	}
	return &agentv1.LogEvent{UnixMs: ms, Level: level, Kind: logEventKind(strings.ToLower(message))}
}

// First match wins. No message, captured substring, identifier or address goes
// on the wire, including for an unknown message.
func logEventKind(message string) agentv1.LogEvent_Kind {
	for _, rule := range logKeywords {
		for _, word := range rule.words {
			if strings.Contains(message, word) {
				return rule.kind
			}
		}
	}
	return agentv1.LogEvent_OTHER
}

var logKeywords = []struct {
	kind  agentv1.LogEvent_Kind
	words []string
}{
	{agentv1.LogEvent_UNKNOWN_SNI, []string{"tls handshake rejected by unknown sni policy"}},
	{agentv1.LogEvent_MSS_CONFIGURED, []string{"client-facing tcp mss configured"}},
	{agentv1.LogEvent_TIMEOUT, []string{"timeout", "timed out", "deadline exceeded"}},
	{agentv1.LogEvent_REFUSED, []string{"connection refused"}},
	{agentv1.LogEvent_RESET, []string{"connection reset", "broken pipe"}},
	{agentv1.LogEvent_BIND, []string{"address already in use", "failed to bind", "bind:"}},
	{agentv1.LogEvent_RESOURCE, []string{"out of memory", "too many open files", "no space left", "oom-kill"}},
	{agentv1.LogEvent_PERMISSION, []string{"permission denied", "operation not permitted"}},
	{agentv1.LogEvent_DNS, []string{"no such host", "dns", "name resolution"}},
	{agentv1.LogEvent_CERTIFICATE, []string{"certificate", "x509", "acme:"}},
	{agentv1.LogEvent_AUTH, []string{"unauthorized", "authentication", "access denied", "invalid token"}},
	{agentv1.LogEvent_CONNECTION_ERROR, []string{"connection closed with error"}},
	{agentv1.LogEvent_DISCONNECTED, []string{"disconnected", "session ended", "connection closed"}},
	{agentv1.LogEvent_RELOADED, []string{"reloaded", "reload complete"}},
	{agentv1.LogEvent_STOPPED, []string{"stopped", "shutting down", "deactivated", "process exited", "received shutdown signal"}},
	{agentv1.LogEvent_STARTED, []string{"started", "starting", "server running", "telemt mtproxy v", "telegram startup"}},
	{agentv1.LogEvent_CONNECTED, []string{"connected to", "connection established"}},
	{agentv1.LogEvent_READY, []string{"ready to", "listening on", "serving initial configuration", "endpoint ready", "network capabilities resolved"}},
	{agentv1.LogEvent_UPSTREAM, []string{"upstream", "datacenter", "telegram dc connectivity"}},
	{agentv1.LogEvent_CONFIG, []string{"config", "poll watcher active", "inotify active on"}},
	{agentv1.LogEvent_TLS, []string{"tls", "handshake"}},
}
