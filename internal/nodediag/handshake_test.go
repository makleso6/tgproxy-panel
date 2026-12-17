package nodediag

import (
	"runtime"
	"strconv"
	"strings"
	"testing"

	"tgwebproxy/internal/domain"
	"tgwebproxy/internal/telemt"
)

func TestTelemtMSSAndHandshakeCounters(t *testing.T) {
	_, checker := frontServer(t)
	const metrics = `telemt_telemetry_core_enabled 1
# TYPE telemt_connections_bad_by_class_total counter
telemt_connections_bad_by_class_total{class="tls_clienthello_truncated"} 9
telemt_connections_bad_by_class_total{class="tls_clienthello_read_error"} 5
telemt_connections_bad_by_class_total{class="tls_clienthello_len_out_of_bounds"} 4
telemt_connections_bad_by_class_total{class="tls_handshake_bad_client"} 120
telemt_connections_bad_by_class_total{class="web_mtproto_bad_client"} 45
telemt_connections_bad_by_class_total{class="web_mtproto_first_byte_timeout"} 6
telemt_connections_bad_by_class_total{class="web_mtproto_handshake_timeout"} 2
telemt_connections_bad_by_class_total{class="web_mtproto_handshake_io"} 8
telemt_upstream_connect_attempt_total 251
telemt_upstream_connect_success_total 141
telemt_upstream_connect_fail_total 39
telemt_handshake_timeouts_total 3
telemt_handshake_failures_by_class_total{class="timeout"} 3
`
	e := &Engine{Checker: checker, Node: fakeNode{online: true, health: healthyHealth(), metrics: metrics}}
	target := telemtTarget()
	target.ClassicPort, target.ClientMSS, target.BehindHAProxy = 443, "tspu", true
	run := e.Run(t.Context(), target, domain.TriggerManual)
	if run.Status != domain.DiagnosticsHealthy {
		t.Fatalf("historical counts alone should not degrade the node: %+v", run.Groups)
	}
	for key, want := range map[string]string{
		"client_mss":                        "tspu (92)",
		"tls_clienthello_truncated":         "9",
		"tls_clienthello_read_error":        "5",
		"tls_clienthello_len_out_of_bounds": "4",
		"tls_handshake_bad_client":          "120",
		"web_mtproto_bad_client":            "45",
		"web_mtproto_first_byte_timeout":    "6",
		"web_mtproto_handshake_timeout":     "2",
		"web_mtproto_handshake_io":          "8",
		"upstream_connect_attempt_total":    "251",
		"upstream_connect_success_total":    "141",
		"upstream_connect_fail_total":       "39",
		"handshake_timeouts":                "3",
		"tls_front_errors":                  "3",
	} {
		got := checkIn(t, run, domain.GroupTelemt, key)
		if got.Status != domain.CheckOK || got.Value == nil || *got.Value != want {
			t.Errorf("%s = %+v, want %s", key, got, want)
		}
	}
	if !strings.Contains(detailOf(checkIn(t, run, domain.GroupTelemt, "client_mss")), "HAProxy") {
		t.Error("shared node should distinguish its external listener")
	}
	sock := checkIn(t, run, domain.GroupTransport, "tcp_send_mss")
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if sock.Status != domain.CheckOK || sock.Value == nil {
			t.Fatalf("loopback TCP socket should have an MSS: %+v", sock)
		}
		if mss, err := strconv.Atoi(*sock.Value); err != nil || mss <= 0 {
			t.Fatalf("expected the loopback socket reading, got %q", *sock.Value)
		}
	} else if sock.Status != domain.CheckNotAvailable {
		t.Fatalf("unexpected socket result: %+v", sock)
	}
}

func TestStandaloneMSSWithoutConnection(t *testing.T) {
	target := telemtTarget()
	if c := clientMSSCheck(target); c.Status != domain.CheckNotAvailable {
		t.Fatalf("unmanaged MSS: %+v", c)
	}
	target.ClientMSS = "off"
	if c := clientMSSCheck(target); c.Value == nil || *c.Value != "off" || !strings.Contains(detailOf(c), "8443") {
		t.Fatalf("standalone MSS: %+v", c)
	}
	if c := sendMSSCheck(publicFacts{}); c.Status != domain.CheckNotAvailable || c.Value != nil {
		t.Fatalf("unreachable node has no send MSS: %+v", c)
	}
}

func TestTelemtSparseHandshakeCounters(t *testing.T) {
	const (
		enabled  = "telemt_telemetry_core_enabled 1\n"
		disabled = "telemt_telemetry_core_enabled 0\n"
		classes  = "# TYPE telemt_connections_bad_by_class_total counter\n"
		scalars  = "telemt_handshake_timeouts_total 0\n" +
			"telemt_upstream_connect_attempt_total 0\n" +
			"telemt_upstream_connect_success_total 0\n" +
			"telemt_upstream_connect_fail_total 0\n"
	)
	for _, tt := range []struct {
		name, metrics string
		bad, scalar   domain.CheckStatus
	}{
		{"empty classes", enabled + classes + scalars, domain.CheckOK, domain.CheckOK},
		{"missing bad family", enabled + scalars, domain.CheckNotAvailable, domain.CheckOK},
		{"missing scalar samples", enabled + classes + "# TYPE telemt_handshake_timeouts_total counter\n# TYPE telemt_upstream_connect_attempt_total counter", domain.CheckOK, domain.CheckNotAvailable},
		{"disabled", disabled + classes + scalars, domain.CheckNotAvailable, domain.CheckNotAvailable},
		{"unknown core status", classes + scalars, domain.CheckNotAvailable, domain.CheckNotAvailable},
		{"no metrics", "", domain.CheckNotAvailable, domain.CheckNotAvailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newGroup(domain.GroupTelemt)
			addHandshakeCounters(g, nodeFacts{online: true, metrics: telemt.ParseWebMetrics(tt.metrics)})
			if len(g.checks) != 12 {
				t.Fatalf("unexpected counter count %d", len(g.checks))
			}
			for _, c := range g.checks {
				want := tt.bad
				if c.Key == "handshake_timeouts" || strings.HasPrefix(c.Key, "upstream_connect_") {
					want = tt.scalar
				}
				if c.Status != want ||
					(want == domain.CheckOK && (c.Value == nil || *c.Value != "0")) ||
					(want == domain.CheckNotAvailable && c.Value != nil) {
					t.Errorf("check %+v, want %s", c, want)
				}
			}
		})
	}
}
