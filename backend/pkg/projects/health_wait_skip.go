// Source: docklet-next/issues/765
// Revision: 289d713c77785b9a06e54418fc64af4e5188f62e
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original executor-owned health wait control.

package projects

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
)

var errHealthWaitSkipped = errors.New("health wait skipped")

type healthWaitSkipKey struct{}

// HealthWaitSkip belongs to one deploy owner. Its mutex protects decisions only;
// publication, reporter calls and cancellation always happen after unlocking.
type HealthWaitSkip struct {
	mu                 sync.Mutex
	notifyMu           sync.Mutex
	owner              context.Context
	wait               context.Context
	cancel             context.CancelCauseFunc
	invalidated, setup bool
	state              string
	observations       map[string]healthWaitObservation
	frozen             map[string]any
	pending            []string
	changed            func()
}
type healthWaitObservation struct{ service, category string }

func NewHealthWaitSkip(owner context.Context, changed func()) *HealthWaitSkip {
	return &HealthWaitSkip{owner: owner, state: "pending", observations: map[string]healthWaitObservation{}, changed: changed}
}
func WithHealthWaitSkip(ctx context.Context, h *HealthWaitSkip) context.Context {
	return context.WithValue(ctx, healthWaitSkipKey{}, h)
}
func HealthWaitSkipFromContext(ctx context.Context) *HealthWaitSkip {
	h, _ := ctx.Value(healthWaitSkipKey{}).(*HealthWaitSkip)
	return h
}
func (h *HealthWaitSkip) notify() {
	h.notifyMu.Lock()
	defer h.notifyMu.Unlock()
	if h.changed != nil {
		h.changed()
	}
}
func (h *HealthWaitSkip) ConfirmInvalidated() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.invalidated = true
	h.open()
	h.mu.Unlock()
	h.notify()
}
func (h *HealthWaitSkip) open() {
	if h.state == "pending" && h.invalidated && h.setup {
		h.state = "waiting"
	}
}
func (h *HealthWaitSkip) begin(ctx context.Context) context.Context {
	wait, cancel := context.WithCancelCause(ctx)
	h.mu.Lock()
	h.wait, h.cancel = wait, cancel
	h.mu.Unlock()
	return WithHealthWaitSkip(wait, h)
}
func (h *HealthWaitSkip) ready() { h.mu.Lock(); h.setup = true; h.open(); h.mu.Unlock(); h.notify() }
func (h *HealthWaitSkip) Eligible() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state == "waiting" && h.owner.Err() == nil && h.wait != nil && h.wait.Err() == nil && !deadlinePassed(h.wait)
}
func deadlinePassed(ctx context.Context) bool {
	d, ok := ctx.Deadline()
	return ok && !time.Now().Before(d)
}

// Request freezes bounded service-name lists at the first successful decision.
func (h *HealthWaitSkip) Request() string {
	h.mu.Lock()
	reason := "not-waiting"
	switch {
	case h.owner.Err() != nil:
		reason = "cancelled"
	case h.state == "skipped":
		reason = "already-requested"
	case h.state == "healthy" || h.state == "failed":
		reason = "finished"
	case h.wait != nil && (h.wait.Err() != nil || deadlinePassed(h.wait)):
		h.state = "failed"
		reason = "finished"
	case h.state == "waiting":
		h.state = "skipped"
		h.frozen, h.pending = h.lists(), h.unverified()
		reason = "accepted"
	}
	cancel := h.cancel
	h.mu.Unlock()
	h.notify()
	if reason == "accepted" {
		cancel(errHealthWaitSkipped)
	}
	return reason
}
func (h *HealthWaitSkip) finish(err error) bool {
	h.mu.Lock()
	skipped := h.state == "skipped"
	if !skipped {
		if err == nil {
			h.state = "healthy"
		} else {
			h.state = "failed"
		}
	}
	h.mu.Unlock()
	h.notify()
	return skipped
}
func (h *HealthWaitSkip) Skipped() bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state == "skipped"
}

// Pending names every service not verified at acceptance (uncapped, unlike the warning lists); the
// reporter derives the frozen health rows from it, so rows and warning come from one decision.
func (h *HealthWaitSkip) Pending() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.pending)
}
func (h *HealthWaitSkip) unverified() []string {
	names := []string{}
	for _, o := range h.observations {
		if o.category != "" && !slices.Contains(names, o.service) {
			names = append(names, o.service)
		}
	}
	slices.Sort(names)
	return names
}
func (h *HealthWaitSkip) Params() map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	result := map[string]any{}
	for k, v := range h.frozen {
		result[k] = slices.Clone(v.([]string))
	}
	return result
}
func (h *HealthWaitSkip) expect(id, service string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.observations[id] = healthWaitObservation{service, "awaitingVerification"}
}
func (h *HealthWaitSkip) observe(id string, state *container.State, completed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state == "skipped" {
		return
	}
	o, ok := h.observations[id]
	if !ok {
		return
	}
	o.category = "notRunningOrCompleted"
	if state != nil {
		if completed {
			if state.Status == container.StateExited && state.ExitCode == 0 {
				o.category = ""
			}
		} else if state.Status == container.StateRunning {
			o.category = ""
			if state.Health != nil && state.Health.Status == container.Starting {
				o.category = "starting"
			}
		}
	}
	h.observations[id] = o
}
func (h *HealthWaitSkip) lists() map[string]any {
	result := map[string]any{}
	for _, key := range []string{"starting", "notRunningOrCompleted", "awaitingVerification"} {
		names := []string{}
		for _, o := range h.observations {
			if o.category == key && !slices.Contains(names, o.service) {
				names = append(names, o.service)
			}
		}
		slices.Sort(names)
		result[key] = names[:min(len(names), 32)]
	}
	return result
}
