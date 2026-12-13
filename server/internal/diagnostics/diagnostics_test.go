package diagnostics

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestCollect(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("unsupported")
	}
	ctx, c := context.WithTimeout(context.Background(), 3*time.Second)
	defer c()
	s, e := Collect(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if s.CPU < 0 || s.CPU > 100 || s.RAM < 0 || s.RAM > 100 || s.Free > s.Total {
		t.Fatalf("invalid sample: %+v", s)
	}
}
