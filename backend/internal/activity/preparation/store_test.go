// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 preparation store bounds, lifetime and copy proofs (B1.1, B1.2, B1.7).

package preparation

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

const testKey = "0b7c6f2e-5d1a-4c3b-9a8e-1f2d3c4b5a69"

var hub = Binding{Environment: "0", Project: "stack-a", Actor: "user-a"}

func requireAbsent(t *testing.T, got dto.UpdatePreparation) {
	t.Helper()
	require.False(t, got.Available)
	require.NotNil(t, got.Services)
	require.Empty(t, got.Services)
}

// B1.1: a restarted process starts with a cold store and answers the absent shape.
func TestColdStoreAnswersAbsent(t *testing.T) {
	got, forward := NewStore(nil).Get(testKey, hub)
	require.Nil(t, forward)
	requireAbsent(t, got)
}

// B1.2: the 65th record evicts the oldest one.
func TestStoreEvictsTheOldestRecord(t *testing.T) {
	s := NewStore(nil)
	keys := make([]string, MaxRecords+1)
	for i := range keys {
		keys[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		require.NotNil(t, s.Begin(t.Context(), keys[i], hub, nil))
	}
	first, _ := s.Get(keys[0], hub)
	requireAbsent(t, first)
	for _, key := range keys[1:] {
		got, _ := s.Get(key, hub)
		require.True(t, got.Available, key)
	}
}

// B1.2: a record holds at most PreparationMaxServices rows.
func TestStoreCapsRows(t *testing.T) {
	s := NewStore(nil)
	h := s.Begin(t.Context(), testKey, hub, nil)
	names := make([]string, dto.PreparationMaxServices+1)
	for i := range names {
		names[i] = fmt.Sprintf("svc-%03d", i)
	}
	h.Seed(names)
	h.Report(names[dto.PreparationMaxServices], dto.PreparationChecking)
	got, _ := s.Get(testKey, hub)
	require.Len(t, got.Services, dto.PreparationMaxServices)
	require.Equal(t, names[dto.PreparationMaxServices-1], got.Services[dto.PreparationMaxServices-1].Name)
	for _, row := range got.Services {
		require.Equal(t, dto.PreparationWaiting, row.State)
	}
}

// Rows are seeded waiting; only seeded names change and only to known states.
func TestStoreReportsSeededRowsOnly(t *testing.T) {
	s := NewStore(nil)
	h := s.Begin(t.Context(), testKey, hub, nil)
	h.Seed([]string{"web", "db"})
	h.Report("web", dto.PreparationChecking)
	h.Report("cache", dto.PreparationFailed)
	h.Report("db", "pulling")
	got, _ := s.Get(testKey, hub)
	require.True(t, got.Available)
	require.Equal(t, []dto.PreparationService{{Name: "web", State: dto.PreparationChecking}, {Name: "db", State: dto.PreparationWaiting}}, got.Services)
}

// A foreign binding reads the same absent shape as an unknown key and cannot take the key over.
func TestStoreBindingIsExact(t *testing.T) {
	s := NewStore(nil)
	require.NotNil(t, s.Begin(t.Context(), testKey, hub, nil))
	for _, other := range []Binding{{Environment: "1", Project: "stack-a", Actor: "user-a"}, {Environment: "0", Project: "stack-b", Actor: "user-a"}, {Environment: "0", Project: "stack-a", Actor: "user-b"}} {
		got, _ := s.Get(testKey, other)
		requireAbsent(t, got)
		require.Nil(t, s.Begin(t.Context(), testKey, other, nil))
	}
	got, _ := s.Get(testKey, hub)
	require.True(t, got.Available)
}

// A remote hub record answers absent itself and names the executor identity to read from.
func TestStoreRemoteRecordForwards(t *testing.T) {
	s := NewStore(nil)
	peer := Binding{ManagerID: "manager", RegistrationID: "registration", ExecutorGeneration: "generation", Target: "stack-a"}
	require.NotNil(t, s.Begin(t.Context(), testKey, hub, &peer))
	got, forward := s.Get(testKey, hub)
	requireAbsent(t, got)
	require.Equal(t, &peer, forward)
}

// A record lives with its admission context and Grace after the preflight ends.
func TestStoreLifetime(t *testing.T) {
	c := &clock{now: time.Now()}
	s := NewStore(c.Now)
	ctx, cancel := context.WithDeadline(t.Context(), c.Now().Add(ActiveLimit))
	defer cancel()
	h := s.Begin(ctx, testKey, hub, nil)
	c.Add(4 * time.Minute)
	got, _ := s.Get(testKey, hub)
	require.True(t, got.Available, "active while the admission runs")
	h.Finish()
	c.Add(Grace - time.Second)
	got, _ = s.Get(testKey, hub)
	require.True(t, got.Available, "readable during the grace period")
	c.Add(time.Second)
	got, _ = s.Get(testKey, hub)
	requireAbsent(t, got)

	// Without Finish the record ends at the admission deadline plus Grace.
	c2 := &clock{now: time.Now()}
	s2 := NewStore(c2.Now)
	ctx2, cancel2 := context.WithDeadline(context.WithoutCancel(t.Context()), c2.Now().Add(time.Minute))
	defer cancel2()
	require.NotNil(t, s2.Begin(ctx2, testKey, hub, nil))
	c2.Add(time.Minute + Grace - time.Second)
	got, _ = s2.Get(testKey, hub)
	require.True(t, got.Available)
	c2.Add(time.Second)
	got, _ = s2.Get(testKey, hub)
	requireAbsent(t, got)
}

// B1.7: readers get copies; a mutated answer leaves the record intact. Run with -race.
func TestStoreReadsAreCopies(t *testing.T) {
	s := NewStore(nil)
	h := s.Begin(t.Context(), testKey, hub, nil)
	h.Seed([]string{"web", "db"})
	got, _ := s.Get(testKey, hub)
	got.Services[0].State = dto.PreparationFailed
	got.Services[1].Name = "changed"
	again, _ := s.Get(testKey, hub)
	require.Equal(t, []dto.PreparationService{{Name: "web", State: dto.PreparationWaiting}, {Name: "db", State: dto.PreparationWaiting}}, again.Services)

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for i := range 200 {
				h.Report("web", []string{dto.PreparationChecking, dto.PreparationUpdate}[i%2])
				h.Seed([]string{"web", "db"})
			}
		})
		wg.Go(func() {
			for range 200 {
				read, _ := s.Get(testKey, hub)
				for i := range read.Services {
					read.Services[i].State = dto.PreparationFailed
				}
			}
		})
	}
	wg.Wait()
	final, _ := s.Get(testKey, hub)
	for _, row := range final.Services {
		require.NotEqual(t, dto.PreparationFailed, row.State)
	}
}
