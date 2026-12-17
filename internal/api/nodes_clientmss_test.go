package api_test

import (
	"net/http"
	"testing"

	"tgwebproxy/internal/api/apitest"
	"tgwebproxy/internal/store/db"
	agentv1 "tgwebproxy/proto/agent/v1"
)

func TestNodeClientMSS(t *testing.T) {
	h := apitest.New(t)
	h.CreateAdmin("root", "pass-123456", "owner")
	c := h.Login("root", "pass-123456")
	n, _ := createEngineNode(t, c, map[string]any{
		"name": "front", "hostname": "front.test", "acme_email": "a@b.co", "classic_port": 443, "behind_haproxy": true,
	})
	path := "/api/v1/nodes/" + n.ID.String()
	check := func(r *http.Response, mode string, supported, dirty bool) {
		t.Helper()
		var got struct {
			ClientMSS          string `json:"client_mss"`
			ClientMSSSupported bool   `json:"client_mss_supported"`
			Dirty              bool   `json:"dirty"`
			ClassicPort        int    `json:"classic_port"`
			BehindHAProxy      bool   `json:"behind_haproxy"`
		}
		c.JSON(r, &got)
		if r.StatusCode != 200 || got.ClientMSS != mode || got.ClientMSSSupported != supported || got.Dirty != dirty ||
			got.ClassicPort != 443 || !got.BehindHAProxy {
			t.Fatalf("status %d, got %+v, want MSS %q supported=%v dirty=%v", r.StatusCode, got, mode, supported, dirty)
		}
	}
	reject := func(url, mode string) {
		t.Helper()
		r := c.Patch(url, map[string]any{"client_mss": mode})
		_ = r.Body.Close()
		if r.StatusCode != 422 {
			t.Fatalf("unexpected status %d for MSS %q", r.StatusCode, mode)
		}
	}
	check(c.Get(path), "", false, false)
	reject(path, "tspu")
	h.Presence.OnHeartbeat(t.Context(), n.ID, &agentv1.HealthReport{
		Capabilities: &agentv1.TelemtCapabilities{Supported: map[string]bool{"ClientMSS": true}},
	})
	check(c.Get(path), "", true, false)
	reject(path, "92")
	check(c.Patch(path, map[string]any{"client_mss": "tspu"}), "tspu", true, true)
	if err := h.Store.Q.SetNodeDirty(t.Context(), db.SetNodeDirtyParams{ID: n.ID, Dirty: false}); err != nil {
		t.Fatal(err)
	}
	check(c.Patch(path, map[string]any{"name": "renamed"}), "tspu", true, false)
	check(c.Patch(path, map[string]any{"client_mss": "tspu"}), "tspu", true, false)
	check(c.Patch(path, map[string]any{"client_mss": "off"}), "off", true, true)
	h.Presence.OnHeartbeat(t.Context(), n.ID, &agentv1.HealthReport{
		Capabilities: &agentv1.TelemtCapabilities{Supported: map[string]bool{"Web": true}},
	})
	reject(path, "tspu")
	check(c.Patch(path, map[string]any{"client_mss": ""}), "", false, true)
	check(c.Get(path), "", false, true)

	old, _ := createEngineNode(t, c, map[string]any{
		"name": "old", "hostname": "old.test", "engine": "tproxy", "acme_email": "a@b.co",
	})
	reject("/api/v1/nodes/"+old.ID.String(), "off")
}
