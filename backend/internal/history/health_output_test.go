// Source: docklet-next/issues/901
// Revision: f93a1614fa6f1ec8c0e4ee8a6ac1d8b6be5d0ae2
// Retrieved: 2026-12-20
// License: Apache-2.0
// Deviations: Original healthcheck output and recovery notice producer tests.

package history

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/backend/internal/notification/notificationoutbox"
	dto "github.com/florianfinn/docklet-next/types/history"
	"github.com/stretchr/testify/require"
)

func notices(t *testing.T, s *Service) []notificationoutbox.Row {
	t.Helper()
	rows := []notificationoutbox.Row{}
	require.NoError(t, s.db.Where("event='container_unhealthy'").Order("created_at").Find(&rows).Error)
	return rows
}

// runUnhealthy samples an unhealthy container through SampleHost each listed minute.
func runUnhealthy(t *testing.T, s *Service, host environment.Environment, now time.Time, sample dto.Sample, minutes ...int) {
	t.Helper()
	s.fetch = func(context.Context, environment.Environment) (dto.Sample, error) { return sample, nil }
	for _, minute := range minutes {
		require.NoError(t, s.SampleHost(t.Context(), host, now.Add(time.Duration(minute)*time.Minute)))
	}
}

func TestHealthOutputInUnhealthyNotice(t *testing.T) {
	long := strings.Repeat("x", 150) + " " + strings.Repeat("y", 150)
	for _, c := range []struct {
		name, raw, want string
	}{
		{"present", "check failed: status 503", "check failed: status 503"},
		{"empty", "", ""},
		{"whitespace only", " \n\t\r\n", ""},
		{"too long", long, strings.Repeat("x", 150) + " " + strings.Repeat("y", 48) + "…"},
		{"multi-line", "first line\r\nsecond\tline\n\n  third\x1b[0m\n", "first line second line third [0m"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, host, now := samplerFixture(t)
			calls := []string{}
			s.healthOutput = func(_ context.Context, _ environment.Environment, id string) string {
				calls = append(calls, id)
				return c.raw
			}
			sample := fixtureSample()
			sample.Containers[0].Health = "unhealthy"
			runUnhealthy(t, s, host, now, sample, 0, 7, 9)
			require.Empty(t, calls, "no inspect before a notice is due")
			runUnhealthy(t, s, host, now, sample, 10)
			require.Equal(t, []string{"first"}, calls, "one inspect of the affected container when the notice is due")
			runUnhealthy(t, s, host, now, sample, 11, 12)
			require.Len(t, calls, 1, "no inspect after the notice was sent")
			rows := notices(t, s)
			require.Len(t, rows, 1)
			output, present := rows[0].Payload["output"]
			if c.want == "" {
				require.False(t, present, "an empty output adds no payload field")
				return
			}
			require.Equal(t, c.want, output)
			require.LessOrEqual(t, len([]rune(output.(string))), healthOutputLimit)
			require.NotContains(t, output, "\n")
		})
	}
}

// Containers that are healthy, unhealthy for a restart loop, or not yet due are never inspected.
func TestHealthOutputInspectsOnlyDueHealthNotices(t *testing.T) {
	s, host, now := samplerFixture(t)
	calls := 0
	s.healthOutput = func(context.Context, environment.Environment, string) string { calls++; return "output" }
	runUnhealthy(t, s, host, now, fixtureSample(), 0, 10, 20)
	sample := fixtureSample()
	sample.Containers[0].State = "restarting"
	runUnhealthy(t, s, host, now, sample, 21, 31)
	require.Zero(t, calls)
	rows := notices(t, s)
	require.Len(t, rows, 1)
	require.NotContains(t, rows[0].Payload, "output")
}

func TestUnhealthyRecoveryNotice(t *testing.T) {
	t.Run("after a notice", func(t *testing.T) {
		s, host, now := samplerFixture(t)
		sample := fixtureSample()
		sample.Containers[0].Health = "unhealthy"
		runUnhealthy(t, s, host, now, sample, 0, 10, 14)
		runUnhealthy(t, s, host, now, fixtureSample(), 15, 16)
		rows := notices(t, s)
		require.Len(t, rows, 2)
		require.Equal(t, "recovered", rows[1].Payload["outcome"])
		require.Equal(t, "health", rows[1].Payload["reason"])
		require.EqualValues(t, 15, rows[1].Payload["minutes"])
		require.Equal(t, rows[0].DedupKey+":recovered", rows[1].DedupKey)
	})
	t.Run("survives a hub restart", func(t *testing.T) {
		s, host, now := samplerFixture(t)
		sample := fixtureSample()
		sample.Containers[0].State = "restarting"
		runUnhealthy(t, s, host, now, sample, 0, 10)
		s = NewService(s.db, nil, nil, nil, nil)
		runUnhealthy(t, s, host, now, fixtureSample(), 11)
		rows := notices(t, s)
		require.Len(t, rows, 2)
		require.Equal(t, "restart-loop", rows[1].Payload["reason"])
	})
	t.Run("none without a notice", func(t *testing.T) {
		s, host, now := samplerFixture(t)
		sample := fixtureSample()
		sample.Containers[0].Health = "unhealthy"
		runUnhealthy(t, s, host, now, sample, 0, 9)
		runUnhealthy(t, s, host, now, fixtureSample(), 10)
		require.Empty(t, notices(t, s))
	})
	t.Run("none for a quiet-time period", func(t *testing.T) {
		s, host, now := samplerFixture(t)
		sample := fixtureSample()
		sample.Containers[0].Health = "unhealthy"
		runUnhealthy(t, s, host, now, sample, 0, 10)
		runUnhealthy(t, s, host, now, fixtureSample(), 11)
		runUnhealthy(t, s, host, now, sample, 12, 30)
		runUnhealthy(t, s, host, now, fixtureSample(), 31)
		require.Len(t, notices(t, s), 2, "the second period got no notice, so it gets no recovery notice")
	})
	t.Run("none when the container stops", func(t *testing.T) {
		s, host, now := samplerFixture(t)
		sample := fixtureSample()
		sample.Containers[0].Health = "unhealthy"
		runUnhealthy(t, s, host, now, sample, 0, 10)
		stopped := fixtureSample()
		stopped.Containers[0].State = "exited"
		runUnhealthy(t, s, host, now, stopped, 11)
		runUnhealthy(t, s, host, now, fixtureSample(), 12)
		require.Len(t, notices(t, s), 1)
	})
}
