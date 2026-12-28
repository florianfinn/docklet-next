// Source: docklet-next/issues/435
// Revision: 6b89ee3606392c8b65c6dbd6577ffe0773e581b1
// Retrieved: 2026-11-11
// License: Apache-2.0 AND BSD-3-Clause
// Deviations: Original event subscription and publication boundary; stream producer adopted from getarcaneapp/arcane service.go (BSD-3-Clause) with a mark for container events.

package event

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"go.getarcane.app/streams/agg"

	"github.com/florianfinn/docklet-next/types/event"
)

type eventChangeSignal interface {
	Subscribe(func(EventType)) func()
	Publish(EventType)
}

// RunStreamProducer signals committed event changes so clients can refresh their current query.
func (s *EventService) RunStreamProducer(ctx context.Context, streamEvents chan<- event.StreamEvent) {
	changed := make(chan struct{}, 1)
	var containers atomic.Bool
	unsubscribe := s.changes.Subscribe(func(kind EventType) {
		if strings.HasPrefix(string(kind), "container.") {
			containers.Store(true)
		}
		// One pending invalidation covers all changes, without blocking event persistence.
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer unsubscribe()

	// Subscribe first so connecting and reconnecting clients cannot miss a change.
	if !agg.Send(ctx, streamEvents, event.StreamEvent{Type: "changed", Timestamp: time.Now()}) {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
			if !agg.Send(ctx, streamEvents, event.StreamEvent{Type: "changed", Containers: containers.Swap(false), Timestamp: time.Now()}) {
				return
			}
		}
	}
}
