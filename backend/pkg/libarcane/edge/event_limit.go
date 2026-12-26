// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original size and rate limits for events an Edge agent sends to the hub.

package edge

import (
	"strings"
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
	refusalLogsPerMin    = 6
	refusalLogBurst      = 20
	eventRefusalSize     = "too large"
	eventRefusalTooOften = "rate limit"
)

// eventRate holds one budget for stored events and one for notification dispatches, so a burst of
// events cannot suppress a failure notice. It belongs to an environment and outlives its sessions.
type eventRate struct {
	stored   *rate.Limiter
	dispatch *rate.Limiter
	refusals *rate.Limiter
}

func newEventRate() *eventRate {
	return &eventRate{
		stored:   rate.NewLimiter(rate.Every(time.Minute/storedEventsPerMin), storedEventBurst),
		dispatch: rate.NewLimiter(rate.Every(time.Minute/dispatchesPerMin), dispatchBurst),
		refusals: rate.NewLimiter(rate.Every(time.Minute/refusalLogsPerMin), refusalLogBurst),
	}
}

func (s *TunnelServer) eventRateFor(environmentID string) *eventRate {
	if held, ok := s.eventRates.Load(environmentID); ok {
		return held.(*eventRate)
	}
	held, _ := s.eventRates.LoadOrStore(environmentID, newEventRate())
	return held.(*eventRate)
}

func (e *TunnelEvent) size() int {
	return len(e.Type) + len(e.Severity) + len(e.Title) + len(e.Description) + len(e.ResourceType) +
		len(e.ResourceID) + len(e.ResourceName) + len(e.UserID) + len(e.Username) + len(e.MetadataJSON)
}

// refuse returns why an event is dropped, or "" when it may pass.
func (r *eventRate) refuse(event *TunnelEvent) string {
	limiter, size := r.stored, maxStoredEventBytes
	if event.Type == TunnelEventTypeNotificationDispatch {
		limiter, size = r.dispatch, maxDispatchBytes
	}
	if event.size() > size {
		return eventRefusalSize
	}
	if !limiter.Allow() {
		return eventRefusalTooOften
	}
	return ""
}

// refusedEventLabel shortens text that the agent controls before it reaches the log. The title of a
// dispatch is its notification kind.
func refusedEventLabel(text string) string {
	if len(text) > 64 {
		text = text[:64]
	}
	return strings.ToValidUTF8(text, "")
}
