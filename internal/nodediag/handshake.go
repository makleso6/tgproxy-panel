package nodediag

import (
	"strconv"

	"tgwebproxy/internal/domain"
	"tgwebproxy/internal/telemt"
)

func sendMSSCheck(p publicFacts) domain.DiagnosticCheck {
	const key = "tcp_send_mss"
	if !p.tcpOK() {
		return na(key, "no TCP connection to port 443")
	}
	if p.sendMSS == 0 {
		return na(key, "the panel could not read TCP_MAXSEG from its probe socket")
	}
	return ok(key, strconv.Itoa(p.sendMSS),
		"effective send MSS in bytes from the panel to port 443. TCP options and path MTU can reduce it below the advertised MSS")
}

func clientMSSCheck(t Target) domain.DiagnosticCheck {
	const key = "client_mss"
	if t.ClientMSS == "" {
		return na(key, "the panel leaves the Telemt listener MSS unmanaged")
	}
	mode := t.ClientMSS
	if mode == "tspu" {
		mode = "tspu (92)"
	}
	detail := "desired Telemt listener setting on port " + strconv.Itoa(t.ClassicPort)
	if t.BehindHAProxy {
		detail = "desired Telemt setting behind HAProxy. HAProxy controls the public MSS independently"
	}
	return ok(key, mode, detail)
}

// Telemt reports truncated ClientHellos as bad connections. The handshake
// timeout counter covers the full handshake across transports and can overlap
// a rejection. Keep the counts separate and leave alerts to tls_front_errors.
func addHandshakeCounters(g *builder, n nodeFacts) {
	m := n.metrics
	enabled, known := m.CoreEnabled.Get("")
	var unavailable string
	switch {
	case n.metricsErr != nil || !n.online:
		unavailable = "the panel could not read Telemt metrics"
	case !known:
		unavailable = "the node did not report " + telemt.MetricCoreEnabled
	case enabled != 1:
		unavailable = "Telemt core telemetry is disabled"
	}
	for _, reason := range []struct{ key, detail string }{
		{"tls_clienthello_truncated", "end of stream before the full ClientHello record body arrived"},
		{"tls_clienthello_read_error", "I/O error while reading the ClientHello record body"},
		{"tls_clienthello_len_out_of_bounds", "declared ClientHello record length outside the accepted range"},
	} {
		switch {
		case unavailable != "":
			g.add(na(reason.key, unavailable))
		case !m.BadConnections.Present:
			g.add(na(reason.key, "the node did not report "+telemt.MetricBadConnections))
		default:
			// The enabled exporter creates a class on its first occurrence.
			count, _ := m.BadConnections.Get(reason.key)
			g.add(ok(reason.key, formatCount(count), reason.detail+" since Telemt started"))
		}
	}

	const key = "handshake_timeouts"
	count, present := m.HandshakeTimeouts.Get("")
	switch {
	case unavailable != "":
		g.add(na(key, unavailable))
	case !present:
		g.add(na(key, "the node did not report "+telemt.MetricHandshakeTimeouts))
	default:
		g.add(ok(key, formatCount(count), "all handshake timeouts since Telemt started, including other stages and transports"))
	}
}
