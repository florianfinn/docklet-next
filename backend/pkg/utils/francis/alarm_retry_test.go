// Source: docklet-next/docs/design/sqlite-database.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original retry delay regression on a real actor host.

package francis

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/italypaleale/francis/actor"
	"github.com/italypaleale/francis/host/local"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
)

type failingAlarmActor struct{ attempts chan time.Time }

func (a failingAlarmActor) Alarm(context.Context, string, actor.Envelope) error {
	a.attempts <- time.Now()
	return errors.New("still failing")
}

// The second retry waits 1.5 times the base delay with ten percent jitter. A
// multiplier cut to whole numbers waits only once the base delay.
func TestAlarmRetryKeepsTheFractionOfItsDelay(t *testing.T) {
	const base = time.Second
	runtime, err := New(sqlitestore.URL(filepath.Join(t.TempDir(), "hub.db")), "test-encryption-key", "test-instance", freePortInternal(t))
	require.NoError(t, err)
	attempts := make(chan time.Time, 8)
	require.NoError(t, runtime.RegisterActor("failing", func(string, *actor.Service) actor.Actor { return failingAlarmActor{attempts} }, local.WithInitialRetryDelay(base)))
	require.NoError(t, runtime.Start(t.Context(), t.Context(), nil))
	t.Cleanup(func() { require.NoError(t, runtime.Stop(context.WithoutCancel(t.Context()))) })
	require.NoError(t, runtime.Service().SetAlarm(t.Context(), "failing", "one", "due", actor.AlarmProperties{DueTime: time.Now()}))
	first, second, third := <-attempts, <-attempts, <-attempts
	require.GreaterOrEqual(t, second.Sub(first), base*85/100)
	require.GreaterOrEqual(t, third.Sub(second), base*130/100)
}
