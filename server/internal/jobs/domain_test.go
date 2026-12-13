package jobs

import "testing"

func TestTransitions(t *testing.T) {
	for _, s := range []State{Succeeded, Failed, Cancelled, TimedOut} {
		for _, to := range []State{Queued, Leased, Running, Succeeded, Failed, Cancelled, TimedOut} {
			if CanTransition(s, to) {
				t.Fatalf("terminal %s -> %s", s, to)
			}
		}
	}
	if !CanTransition(Queued, Leased) || !CanTransition(Leased, Running) || !CanTransition(Running, Succeeded) || CanTransition(Queued, Succeeded) {
		t.Fatal("wrong transitions")
	}
}
func TestKinds(t *testing.T) {
	if !ValidKind("health_check") || ValidKind("shell") || ValidKind("powershell") {
		t.Fatal("unexpected job kind")
	}
}
