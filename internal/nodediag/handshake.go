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

// The node's cumulative counters can overlap. A WEB handshake timeout also
// counts toward the global total, and ordinary HTTPS can fail FakeTLS auth.
// Keep these readings separate and leave alerts to tls_front_errors.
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
		{"tls_handshake_bad_client", "TLS connections without FakeTLS authentication, including ordinary HTTPS"},
		{"web_mtproto_bad_client", "MTProto handshakes rejected inside WEB before upstream connection"},
		{"web_mtproto_first_byte_timeout", "timeouts waiting for the first MTProto byte inside WEB"},
		{"web_mtproto_handshake_timeout", "MTProto handshake timeouts after the first byte inside WEB"},
		{"web_mtproto_handshake_io", "I/O errors during the MTProto handshake inside WEB"},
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

	addScalar := func(key, name string, samples telemt.LabelCounters, detail string) {
		count, present := samples.Get("")
		switch {
		case unavailable != "":
			g.add(na(key, unavailable))
		case !present:
			g.add(na(key, "the node did not report "+name))
		default:
			g.add(ok(key, formatCount(count), detail+" since Telemt started"))
		}
	}
	addScalar("handshake_timeouts", telemt.MetricHandshakeTimeouts, m.HandshakeTimeouts,
		"handshake timeouts across all stages and transports")
	addScalar("upstream_connect_attempt_total", telemt.MetricUpstreamConnectAttempts, m.UpstreamConnectAttempts,
		"node-wide upstream connection attempts (including retries)")
	addScalar("upstream_connect_success_total", telemt.MetricUpstreamConnectSuccesses, m.UpstreamConnectSuccesses,
		"node-wide upstream connection requests that succeeded")
	addScalar("upstream_connect_fail_total", telemt.MetricUpstreamConnectFailures, m.UpstreamConnectFailures,
		"node-wide upstream connection requests that ultimately failed")
}
