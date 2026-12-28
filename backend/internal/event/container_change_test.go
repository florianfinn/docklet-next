// Source: docklet-next/docs/design/adapter-live-capabilities.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original path from a Docker message to the browser frame.

package event

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/moby/moby/api/types/events"
	"github.com/stretchr/testify/require"

	eventdto "github.com/florianfinn/docklet-next/types/event"
)

func TestContainerEventsMarkTheBrowserFrame(t *testing.T) {
	service := NewEventService(setupEventServiceTestDB(t), nil, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	frames := make(chan eventdto.StreamEvent)
	go service.RunStreamProducer(ctx, frames)
	require.False(t, (<-frames).Containers, "the first frame reports no change")

	docker := func(kind events.Type, action events.Action, id string) {
		service.RecordDockerEvent(t.Context(), events.Message{Type: kind, Action: action, TimeNano: 1, Actor: events.Actor{ID: id, Attributes: map[string]string{"name": id, "exitCode": "137"}}})
	}
	docker(events.ImageEventType, events.ActionPull, "image")
	require.Equal(t, eventdto.StreamEvent{Type: "changed"}, withoutTime(<-frames))
	docker(events.ContainerEventType, events.ActionDie, "local")
	require.Equal(t, eventdto.StreamEvent{Type: "changed", Containers: true}, withoutTime(<-frames))
	_, err := service.IngestAgentEvent(t.Context(), "remote", CreateEventRequest{Type: EventTypeContainerDie, Title: "died on an agent"})
	require.NoError(t, err)
	require.True(t, (<-frames).Containers)
	docker(events.ImageEventType, events.ActionPull, "other")
	require.False(t, (<-frames).Containers, "the mark belongs to one frame")
}

// A container event followed by another change in one coalesced frame must not lose its mark.
func TestCoalescedContainerEventKeepsItsMark(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := NewEventService(nil, nil, nil)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		frames := make(chan eventdto.StreamEvent)
		go service.RunStreamProducer(ctx, frames)
		synctest.Wait()
		service.changes.Publish(EventTypeContainerDie)
		service.changes.Publish(EventTypeImagePull)
		<-frames
		require.True(t, (<-frames).Containers)
	})
}

func withoutTime(frame eventdto.StreamEvent) eventdto.StreamEvent {
	return eventdto.StreamEvent{Type: frame.Type, Containers: frame.Containers}
}
