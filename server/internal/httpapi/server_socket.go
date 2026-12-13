package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"rmm.local/server/internal/jobs"
	"rmm.local/server/internal/platform"
)

type socketReply struct {
	Type  string `json:"type"`
	OK    bool   `json:"ok"`
	Data  any    `json:"data"`
	Error string `json:"error,omitempty"`
}

// Only fixed v2 diagnostics use this transport. The authenticated ID is
// supplied by the existing WS session, never by the message payload.
func (a API) wsV2(ctx context.Context, id string, raw json.RawMessage) socketReply {
	reply := socketReply{Type: "v2_response"}
	var request struct {
		Op   string          `json:"op"`
		Data json.RawMessage `json:"data"`
	}
	var err error
	if err = json.Unmarshal(raw, &request); err != nil {
		reply.Error = "invalid request"
		return reply
	}
	switch request.Op {
	case "telemetry":
		if len(request.Data) == 0 || !json.Valid(request.Data) || string(request.Data) == "null" {
			err = platform.ErrInvalid
			break
		}
		err = a.Agents.Touch(ctx, id)
		if err == nil {
			err = a.Telemetry.Ingest(ctx, id, request.Data)
		}
	case "job_claim":
		var empty map[string]json.RawMessage
		if json.Unmarshal(request.Data, &empty) != nil || empty == nil || len(empty) != 0 {
			err = platform.ErrInvalid
			break
		}
		reply.Data, err = a.Jobs.Claim(ctx, id)
	case "job_state":
		var update struct {
			Target string          `json:"target_id"`
			Lease  string          `json:"lease_id"`
			State  jobs.State      `json:"state"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(request.Data, &update) != nil || len(update.Target) != 36 || len(update.Lease) != 36 ||
			(update.State != jobs.Running && update.State != jobs.Succeeded && update.State != jobs.Failed) || len(update.Result) > 65536 {
			err = platform.ErrInvalid
			break
		}
		err = a.Jobs.Update(ctx, id, update.Target, update.Lease, update.State, update.Result)
	default:
		err = platform.ErrInvalid
	}
	if err == nil {
		reply.OK = true
		return reply
	}
	reply.Data = nil
	switch {
	case errors.Is(err, platform.ErrInvalid):
		reply.Error = "invalid request"
	case errors.Is(err, platform.ErrUnauthorized):
		reply.Error = "unauthorized"
	case errors.Is(err, platform.ErrNotFound):
		reply.Error = "not found"
	case errors.Is(err, platform.ErrConflict):
		reply.Error = "conflict"
	default:
		reply.Error = "internal error"
		slog.Warn("agent WebSocket operation failed", "operation", request.Op, "error", err)
	}
	return reply
}
