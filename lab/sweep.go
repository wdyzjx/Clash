package clash

import (
	"context"
	"time"
)

// This file is injected only into the simulator test build with go -overlay.
// Calls the same loop, inventory traversal and idle default as BoxService.
func LabRunSweep(ctx context.Context, fast bool) {
	interval := sessionSweepInterval
	if fast {
		interval = 100 * time.Millisecond
	}
	runSessionSweep(ctx, interval, sessionIdlePeriod, nil)
}
