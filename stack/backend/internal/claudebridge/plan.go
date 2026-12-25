package claudebridge

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrPlanLimit reports that the share of the subscription left to the bridge is
// used up.
var ErrPlanLimit = errors.New("claude subscription limit reached")

// rateLimit is the subscription usage the CLI reports with each call.
type rateLimit struct {
	Status   string                 `json:"status"`
	ResetsAt int64                  `json:"resetsAt"`
	Windows  map[string]usageWindow `json:"unifiedWindows"`
}

// usageWindow is how much of one subscription window (five hours, seven days) is
// used, from 0 to 1, and when it resets.
type usageWindow struct {
	Utilization float64 `json:"utilization"`
	ResetsAt    int64   `json:"resetsAt"`
}

// pauseEnd is when questions may start again, in Unix seconds: 0 while every window
// is under maxUse.
func (l rateLimit) pauseEnd(maxUse float64) int64 {
	var until int64
	if l.Status == "rejected" {
		until = l.ResetsAt
	}
	for _, window := range l.Windows {
		if window.Utilization >= maxUse {
			until = max(until, window.ResetsAt)
		}
	}
	return until
}

// planGuard keeps part of the subscription free for the operator's own work: it
// blocks new questions from the moment a usage window reaches maxUse until that
// window resets.
type planGuard struct {
	maxUse float64

	mu           sync.Mutex
	blockedUntil time.Time
}

func (g *planGuard) check(now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if now.Before(g.blockedUntil) {
		return fmt.Errorf("%w: paused until %s", ErrPlanLimit, g.blockedUntil.Format(time.DateTime))
	}
	return nil
}

func (g *planGuard) record(limit rateLimit) {
	until := time.Unix(limit.pauseEnd(g.maxUse), 0)
	g.mu.Lock()
	defer g.mu.Unlock()
	if until.After(g.blockedUntil) {
		g.blockedUntil = until
	}
}
