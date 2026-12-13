package jobs

import "time"

type State string

const (
	Queued    State = "queued"
	Leased    State = "leased"
	Running   State = "running"
	Succeeded State = "succeeded"
	Failed    State = "failed"
	TimedOut  State = "timed_out"
	Cancelled State = "cancelled"
)

func CanTransition(from, to State) bool {
	switch from {
	case Queued:
		return to == Leased || to == Cancelled
	case Leased:
		return to == Running || to == Succeeded || to == Failed || to == TimedOut
	case Running:
		return to == Succeeded || to == Failed || to == TimedOut
	}
	return false
}
func ValidKind(k string) bool {
	return k == "collect_telemetry" || k == "inventory_summary" || k == "health_check"
}

type Create struct {
	Kind     string     `json:"kind"`
	AgentIDs []string   `json:"agent_ids"`
	GroupIDs []string   `json:"group_ids"`
	RunAt    *time.Time `json:"run_at"`
}
type Lease struct {
	ID      string    `json:"target_id"`
	JobID   string    `json:"job_id"`
	Kind    string    `json:"kind"`
	LeaseID string    `json:"lease_id"`
	Until   time.Time `json:"lease_until"`
}
