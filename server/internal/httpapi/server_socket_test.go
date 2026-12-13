package httpapi

import (
	"context"
	"encoding/json"
	"testing"
)

func TestSocketV2RejectsUnsupportedOperations(t *testing.T) {
	for _, raw := range []string{`{`, `{"op":"unsupported","data":{}}`, `{"op":"job_state","data":{}}`, `{"op":"telemetry","data":null}`, `{"op":"job_claim","data":null}`, `{"op":"job_claim","data":{"agent_id":"another"}}`, `{"op":"job_state","data":{"target_id":"00000000-0000-0000-0000-000000000001","lease_id":"00000000-0000-0000-0000-000000000002","state":"queued"}}`} {
		reply := (API{}).wsV2(context.Background(), "station", json.RawMessage(raw))
		if reply.OK || reply.Error != "invalid request" {
			t.Fatalf("unexpected response: %+v", reply)
		}
	}
}
