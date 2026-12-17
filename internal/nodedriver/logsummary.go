package nodedriver

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	agentv1 "tgwebproxy/proto/agent/v1"
)

var ErrLogSummaryUnavailable = errors.New("log summary unavailable")

type LogEvent struct {
	Time  *time.Time `json:"time"`
	Level string     `json:"level"`
	Event string     `json:"event"`
}

func (g *Gateway) LogSummary(ctx context.Context, id uuid.UUID, service string, lines int) ([]LogEvent, error) {
	req := &agentv1.LogSummaryRequest{Service: service, Lines: uint32(lines)}
	resp, err := g.call(ctx, id, &agentv1.Request{Body: &agentv1.Request_LogSummary{LogSummary: req}}, g.timeout)
	return logSummaryFrom(resp, err)
}

func logSummaryFrom(resp *agentv1.Response, err error) ([]LogEvent, error) {
	// Older agents reject the new request. Never fall back to raw tailing.
	if resp.GetError() == "unsupported request" || resp.GetError() == ErrLogSummaryUnavailable.Error() {
		return nil, ErrLogSummaryUnavailable
	}
	if err != nil {
		return nil, err
	}
	if resp.GetLogSummary() == nil {
		return nil, ErrLogSummaryUnavailable
	}
	items := resp.GetLogSummary().Items
	out := make([]LogEvent, len(items))
	for i, item := range items {
		level, ok := agentv1.LogEvent_Level_name[int32(item.GetLevel())]
		if !ok {
			level = "UNKNOWN"
		}
		event, ok := agentv1.LogEvent_Kind_name[int32(item.GetKind())]
		if !ok {
			event = "OTHER"
		}
		out[i] = LogEvent{Level: strings.ToLower(level), Event: strings.ToLower(event)}
		if ms := item.GetUnixMs(); ms > 0 {
			t := time.UnixMilli(ms).UTC()
			if t.Year() <= 9999 {
				out[i].Time = &t
			}
		}
	}
	return out, nil
}

func (m *Mock) LogSummary(_ context.Context, id uuid.UUID, _ string, _ int) ([]LogEvent, error) {
	if !m.Online(id) {
		return nil, ErrOffline
	}
	return []LogEvent{{Level: "info", Event: "started"}}, nil
}
