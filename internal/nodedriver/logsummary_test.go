package nodedriver

import (
	"errors"
	"testing"

	agentv1 "tgwebproxy/proto/agent/v1"
)

func TestLogSummaryContract(t *testing.T) {
	old := &agentv1.Response{Error: "unsupported request"}
	if _, err := logSummaryFrom(old, errors.New(old.Error)); !errors.Is(err, ErrLogSummaryUnavailable) {
		t.Fatal("expected unavailable result for legacy agents")
	}
	summary := &agentv1.LogSummary{}
	reply := &agentv1.Response{Body: &agentv1.Response_LogSummary{LogSummary: summary}}
	if empty, err := logSummaryFrom(reply, nil); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty journal must be an empty array: %#v, %v", empty, err)
	}
	summary.Items = []*agentv1.LogEvent{
		{UnixMs: 1735000001123, Level: agentv1.LogEvent_WARNING, Kind: agentv1.LogEvent_UNKNOWN_SNI},
		{Level: 4242, Kind: 4242},
	}
	items, err := logSummaryFrom(reply, nil)
	if err != nil || len(items) != 2 || items[0].Time == nil || items[0].Time.UnixMilli() != 1735000001123 ||
		items[0].Event != "unknown_sni" || items[0].Level != "warning" ||
		items[1].Time != nil || items[1].Event != "other" || items[1].Level != "unknown" {
		t.Fatalf("unexpected summary: %+v, %v", items, err)
	}
}
