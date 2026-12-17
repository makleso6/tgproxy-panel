package api_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"

	"tgwebproxy/internal/api"
	"tgwebproxy/internal/api/apitest"
	"tgwebproxy/internal/nodedriver"
)

func TestNodeLogSummaryPermissions(t *testing.T) {
	h := apitest.New(t)
	for _, role := range []string{"owner", "admin", "viewer"} {
		h.CreateAdmin(role, "pass-123456", role)
	}
	owner := h.Login("owner", "pass-123456")
	admin := h.Login("admin", "pass-123456")
	viewer := h.Login("viewer", "pass-123456")
	n, _ := createNode(t, owner, "logs.test")
	path := "/api/v1/nodes/" + n.ID.String() + "/logs"
	summary := path + "?format=summary"
	tokenStatus(t, owner.Get(summary), 503)
	h.Mock.SetOnline(n.ID, true)
	tokenStatus(t, viewer.Get(path), 403)
	tokenStatus(t, viewer.Get(summary), 403)
	read := issueToken(t, owner, "nodes:read")
	write := issueToken(t, owner, "nodes:write")
	tokenStatus(t, h.Anonymous().SetHeader("Authorization", "Bearer "+read.Token).Get(summary), 403)
	tokenStatus(t, h.Anonymous().SetHeader("Authorization", "Bearer "+write.Token).Get(summary), 200)
	for _, service := range []string{"telemt", "caddy", "tgwp-agent"} {
		resp := admin.Get(summary + "&lines=500&services=" + service)
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("bad summary response: %d %v", resp.StatusCode, resp.Header)
		}
		var result struct {
			Items []map[string]any `json:"items"`
			Total int              `json:"total"`
		}
		admin.JSON(resp, &result)
		if result.Total != 1 || len(result.Items) != 1 || len(result.Items[0]) != 3 || result.Items[0]["level"] != "info" || result.Items[0]["event"] != "started" || result.Items[0]["time"] != nil {
			t.Fatalf("unexpected event: %+v", result)
		}
	}
	for _, invalid := range []string{"services=telemt,caddy", "services=ssh", "services=,ssh", "services=mtproxy", "services=telemt&services=caddy", "follow=1", "lines=501", "lines=0"} {
		tokenStatus(t, owner.Get(summary+"&"+invalid), 422)
	}
	tokenStatus(t, owner.Get(summary+"&format=sse"), 400)
	tokenStatus(t, owner.Get(path+"?format=invalid"), 422)
}

type unavailableJournal struct{ nodedriver.Driver }

func (d unavailableJournal) LogSummary(_ context.Context, _ uuid.UUID, service string, _ int) ([]nodedriver.LogEvent, error) {
	if service == "caddy" {
		return nil, nodedriver.ErrLogSummaryUnavailable
	}
	return nil, errors.New("journalctl /private/path: secret")
}

func TestNodeLogSummaryErrorsArePrivate(t *testing.T) {
	h := apitest.New(t, func(d *api.Deps) { d.Driver = unavailableJournal{d.Driver} })
	h.CreateAdmin("owner", "pass-123456", "owner")
	owner := h.Login("owner", "pass-123456")
	n, _ := createNode(t, owner, "n1.test")
	for service, want := range map[string]int{"caddy": 503, "telemt": 502} {
		resp := owner.Get("/api/v1/nodes/" + n.ID.String() + "/logs?format=summary&services=" + service)
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != want || strings.Contains(string(body), "secret") || strings.Contains(string(body), "/private") {
			t.Fatalf("unexpected error response: %d %s", resp.StatusCode, body)
		}
	}
}
