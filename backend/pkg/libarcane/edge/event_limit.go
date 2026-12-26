// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original size and rate limits for events an Edge agent sends to the hub.

package edge

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	// Stored events grow the hub database until the retention job runs.
	maxStoredEventBytes  = 256 << 10
	storedEventBurst     = 300
	storedEventsPerMin   = 120
	maxDispatchBytes     = 1 << 20
	dispatchBurst        = 300
	dispatchesPerMin     = 300
	eventRefusalSize     = "too large"
	eventRefusalTooOften = "rate limit"
)

// eventRate holds one budget for stored events and one for notification dispatches, so a burst of
// events cannot suppress a failure notice. Its zero value is ready to use.
type eventRate struct {
	once     sync.Once
	stored   *rate.Limiter
	dispatch *rate.Limiter
}

func (e *TunnelEvent) size() int {
	return len(e.Type) + len(e.Severity) + len(e.Title) + len(e.Description) + len(e.ResourceType) +
		len(e.ResourceID) + len(e.ResourceName) + len(e.UserID) + len(e.Username) + len(e.MetadataJSON)
}

// refuseEvent returns why an event is dropped, or "" when it may pass.
func (t *AgentTunnel) refuseEvent(event *TunnelEvent) string {
	t.eventRate.once.Do(func() {
		t.eventRate.stored = rate.NewLimiter(rate.Every(time.Minute/storedEventsPerMin), storedEventBurst)
		t.eventRate.dispatch = rate.NewLimiter(rate.Every(time.Minute/dispatchesPerMin), dispatchBurst)
	})
	limiter, size := t.eventRate.stored, maxStoredEventBytes
	if event.Type == TunnelEventTypeNotificationDispatch {
		limiter, size = t.eventRate.dispatch, maxDispatchBytes
	}
	if event.size() > size {
		return eventRefusalSize
	}
	if !limiter.Allow() {
		return eventRefusalTooOften
	}
	return ""
}
