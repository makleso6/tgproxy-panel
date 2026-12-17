package agent

import (
	"context"
	"strings"
	"testing"

	agentv1 "tgwebproxy/proto/agent/v1"
)

func TestCaddyUnitConfigAndHealth(t *testing.T) {
	env := map[string]string{"TGWP_PANEL_URL": "https://panel.test", "TGWP_TOKEN": "test"}
	load := func(unit string) (Config, error) {
		env["TGWP_CADDY_UNIT"] = unit
		return LoadConfig(func(key string) string { return env[key] })
	}
	for _, invalid := range []string{"*", "-h", "--all", "a.service.service", "a.socket", "host/other", "x y", "x\ny", ".service", "a@b", strings.Repeat("x", 248)} {
		if _, err := load(invalid); err == nil {
			t.Errorf("accepted unit %q", invalid)
		}
	}
	if cfg, err := load(""); err != nil || cfg.CaddyUnit != "caddy" {
		t.Fatal("default unit changed")
	}
	cfg, err := load("proxy-front.service")
	if err != nil || cfg.CaddyUnit != "proxy-front" {
		t.Fatal("did not normalize the service name")
	}
	for _, isTelemt := range []bool{false, true} {
		ex := &fakeExec{active: map[string]bool{"proxy-front": true}}
		var h *Handler
		if isTelemt {
			h, _, _ = telemtHandler(t, ex)
		} else {
			h, _ = testHandler(t, ex, true)
		}
		h.cfg.CaddyUnit = cfg.CaddyUnit
		if !h.Health(t.Context()).CaddyActive || !ex.has("systemctl is-active proxy-front") || ex.has("systemctl is-active caddy") {
			t.Fatalf("checked wrong unit: %v", ex.list())
		}
	}
}

type journalExec struct {
	*fakeExec
	data string
}

func (e *journalExec) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	_, err := e.fakeExec.Run(ctx, name, args...)
	return []byte(e.data), err
}

func summaryRequest(service string, lines uint32) *agentv1.Request {
	return &agentv1.Request{Body: &agentv1.Request_LogSummary{
		LogSummary: &agentv1.LogSummaryRequest{Service: service, Lines: lines},
	}}
}

func TestJournalSummaryPrivacyAndTime(t *testing.T) {
	// Third entry is a binary journal MESSAGE containing a colorized "WARN timeout".
	ex := &journalExec{fakeExec: &fakeExec{}, data: `
{"__REALTIME_TIMESTAMP":"1735000001123456","PRIORITY":"6","MESSAGE":"{\"level\":\"error\",\"msg\":\"connection refused\",\"uri\":\"/private/key\",\"ip\":\"192.0.2.1\"}"}
{"__REALTIME_TIMESTAMP":"1735000002000000","PRIORITY":"4","MESSAGE":"https://host.test/private/credential"}
{"__REALTIME_TIMESTAMP":"1735000003000000","PRIORITY":"6","MESSAGE":[27,91,51,51,109,87,65,82,78,27,91,48,109,32,116,105,109,101,111,117,116]}
{"__REALTIME_TIMESTAMP":"1735000004000000","PRIORITY":"6","MESSAGE":null}
`}
	h := NewHandler(Config{Engine: EngineTelemt, BehindHAProxy: true, CaddyUnit: "proxy-front"}, ex, nil)
	resp := h.Handle(t.Context(), summaryRequest("caddy", 50))
	items := resp.GetLogSummary().GetItems()
	if len(items) != 4 || !ex.has("journalctl --quiet --no-pager -o json --output-fields=MESSAGE,PRIORITY -u proxy-front.service -n 50") {
		t.Fatalf("unexpected result %+v, calls %v", resp, ex.list())
	}
	if items[0].UnixMs != 1735000001123 || items[0].Level != agentv1.LogEvent_ERROR || items[0].Kind != agentv1.LogEvent_REFUSED {
		t.Fatalf("wrong journal metadata: %+v", items[0])
	}
	if items[1].Level != agentv1.LogEvent_WARNING || items[1].Kind != agentv1.LogEvent_OTHER ||
		items[2].Level != agentv1.LogEvent_WARNING || items[2].Kind != agentv1.LogEvent_TIMEOUT ||
		items[3].Level != agentv1.LogEvent_INFO || items[3].Kind != agentv1.LogEvent_OTHER {
		t.Fatalf("wrong classifications: %+v", items)
	}
	for _, forbidden := range []string{"private", "credential", "192.0.2.1", "proxy-front"} {
		if strings.Contains(resp.String(), forbidden) {
			t.Fatal("raw journal data left the agent")
		}
	}
	ex.data = ""
	if result := h.Handle(t.Context(), summaryRequest("tgwp-agent", 10)); result.GetLogSummary() == nil || len(result.GetLogSummary().Items) != 0 {
		t.Fatalf("empty journal: %v", result)
	}
	for _, data := range []string{"not valid: /private/key", `{"MESSAGE":"private"`} {
		ex.data = data
		if result := h.Handle(t.Context(), summaryRequest("telemt", 10)); result.GetError() == "" || strings.Contains(result.GetError(), "private") {
			t.Fatal("returned malformed journal data")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if result := h.Handle(ctx, summaryRequest("telemt", 10)); result.GetError() == "" {
		t.Fatal("cancelled summary reported as successful")
	}
}

func TestTelemtJournalEvents(t *testing.T) {
	for msg, want := range map[string]agentv1.LogEvent_Kind{
		"TLS handshake rejected by unknown SNI policy":     agentv1.LogEvent_UNKNOWN_SNI,
		"connection closed with error":                     agentv1.LogEvent_CONNECTION_ERROR,
		"connection closed with error: timed out":          agentv1.LogEvent_TIMEOUT,
		"connection closed with error: connection refused": agentv1.LogEvent_REFUSED,
		"client-facing TCP MSS configured":                 agentv1.LogEvent_MSS_CONFIGURED,
		"HTTP endpoint ready":                              agentv1.LogEvent_READY,
		"Telemt MTProxy v3":                                agentv1.LogEvent_STARTED,
		"received shutdown signal":                         agentv1.LogEvent_STOPPED,
		"Telegram DC connectivity":                         agentv1.LogEvent_UPSTREAM,
		"poll watcher active":                              agentv1.LogEvent_CONFIG,
	} {
		entry := classifyLogEntry(0, "6", "2026-01-03T10:00:02Z  \x1b[33mWARN\x1b[0m telemt: "+msg)
		if entry.Level != agentv1.LogEvent_WARNING || entry.Kind != want {
			t.Errorf("%s: got %v, want %v", msg, entry, want)
		}
	}
}

func TestJournalSummaryScope(t *testing.T) {
	ex := &fakeExec{}
	h := NewHandler(Config{Engine: EngineTelemt, BehindHAProxy: true}, ex, nil)
	for _, req := range []*agentv1.Request{
		summaryRequest("caddy", 10), summaryRequest("other", 10), summaryRequest("", 10),
		summaryRequest("mtproxy", 10), summaryRequest("telemt", 0), summaryRequest("telemt", 501),
	} {
		if resp := h.Handle(t.Context(), req); resp.GetError() == "" {
			t.Fatalf("unsafe request accepted: %v", req)
		}
	}
	for _, shared := range []bool{true, false} {
		h.cfg.BehindHAProxy = shared
		h.cfg.CaddyUnit = "proxy-front"
		if h.Handle(t.Context(), summaryRequest("proxy-front", 50)).GetError() == "" {
			t.Fatal("caller selected physical unit")
		}
		for _, services := range [][]string{nil, {"proxy-front"}, {"caddy"}, {"telemt", "caddy"}} {
			rejected := false
			h.TailLogs(t.Context(), &agentv1.TailLogsRequest{Services: services}, func(chunk *agentv1.LogChunk) error {
				rejected = chunk.Done && chunk.Error != ""
				return nil
			})
			if !rejected {
				t.Fatalf("raw custom unit accessible for %v", services)
			}
		}
	}
	if len(ex.list()) != 0 {
		t.Fatalf("rejected request ran command %v", ex.list())
	}
}
