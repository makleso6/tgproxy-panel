package agent

import (
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHAProxyDecoyChecksUseLocalTLSFrontend(t *testing.T) {
	sni := make(chan string, 1)
	front := httptest.NewUnstartedServer(http.NotFoundHandler())
	front.Config.ErrorLog = log.New(io.Discard, "", 0)
	front.TLS = &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			sni <- hello.ServerName
			return nil, nil
		},
	}
	front.StartTLS()
	defer front.Close()

	h := &Handler{decoyHTTP: &http.Client{Transport: haProxyDecoyTransport(front.Listener.Addr().String()), Timeout: 3 * time.Second}}
	defer h.decoyHTTP.CloseIdleConnections()
	err := h.probeHTTPWebsite(t.Context(), "https://node.invalid/", "node.invalid")
	var certErr *tls.CertificateVerificationError
	if !errors.As(err, &certErr) {
		t.Fatalf("expected local TLS handshake with an untrusted certificate, got %v", err)
	}
	select {
	case got := <-sni:
		if got != "node.invalid" {
			t.Fatalf("unexpected SNI %q", got)
		}
	default:
		t.Fatal("local frontend did not receive the handshake")
	}

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "HTTP origin")
	}))
	defer origin.Close()
	if err := h.probeLiteralHTTPOrigin(t.Context(), origin.URL); err != nil {
		t.Fatalf("plain HTTP origin must retain its own address: %v", err)
	}
}
