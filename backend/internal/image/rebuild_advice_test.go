// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original rebuild advice decorator regressions.

package image

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/query"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	"github.com/stretchr/testify/require"
)

var adviceScan = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

func adviceService(evidence map[string]query.RebuildEvidence, err error) *ImageService {
	s := &ImageService{}
	s.rebuildEvidence = func(context.Context, []string) (map[string]query.RebuildEvidence, error) { return evidence, err }
	s.imageCreated = func(context.Context, string) *time.Time { return new(adviceScan.Add(-time.Hour)) }
	return s
}

func TestRebuildAdviceOnlyOnLocalResults(t *testing.T) {
	s := adviceService(map[string]query.RebuildEvidence{"img": {Count: 3, HighestSeverity: "CRITICAL", KnownExploited: true, CompletedAt: adviceScan}}, nil)
	for _, state := range []string{"version", "rebuild", "current", "error", "unchecked", "unknown"} {
		info := &imagetypes.UpdateInfo{State: state}
		s.AttachRebuildAdvice(t.Context(), []RebuildAdviceTarget{{Info: &info, ImageID: "img"}})
		require.Nil(t, info.RebuildAdvice, state)
	}
	info := &imagetypes.UpdateInfo{State: "local"}
	s.AttachRebuildAdvice(t.Context(), []RebuildAdviceTarget{{Info: &info, ImageID: "img"}})
	require.Equal(t, &imagetypes.RebuildAdvice{ImageID: "img", FindingCount: 3, HighestSeverity: "CRITICAL", KnownExploited: true, ScannedAt: adviceScan, ImageCreated: new(adviceScan.Add(-time.Hour))}, info.RebuildAdvice)
	require.False(t, info.HasUpdate, "advice is never an update")
}

func TestRebuildAdviceCopiesSharedResults(t *testing.T) {
	s := adviceService(map[string]query.RebuildEvidence{"old": {Count: 1, HighestSeverity: "HIGH", CompletedAt: adviceScan}}, nil)
	shared := &imagetypes.UpdateInfo{State: "local"}
	first, second := shared, shared
	// One shared observation serves a container on the scanned old image and an image
	// row of the rebuilt new image ID without a scan.
	s.AttachRebuildAdvice(t.Context(), []RebuildAdviceTarget{{Info: &first, ImageID: "old"}, {Info: &second, ImageID: "new"}})
	require.NotNil(t, first.RebuildAdvice)
	require.Nil(t, second.RebuildAdvice, "the new image ID has no scan")
	require.Nil(t, shared.RebuildAdvice, "the shared source is never written")
	require.Same(t, shared, second)
}

func TestRebuildAdviceConcurrentReadersShareNoWrites(t *testing.T) {
	s := adviceService(map[string]query.RebuildEvidence{"img": {Count: 1, HighestSeverity: "HIGH", CompletedAt: adviceScan}}, nil)
	shared := &imagetypes.UpdateInfo{State: "local"}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			info := shared
			s.AttachRebuildAdvice(context.Background(), []RebuildAdviceTarget{{Info: &info, ImageID: "img"}})
			require.NotNil(t, info.RebuildAdvice)
		})
	}
	wg.Wait()
	require.Nil(t, shared.RebuildAdvice)
}

func TestRebuildAdviceFailureAndDelayLeaveTheEnvelope(t *testing.T) {
	info := &imagetypes.UpdateInfo{State: "local"}
	adviceService(nil, errors.New("database locked")).AttachRebuildAdvice(t.Context(), []RebuildAdviceTarget{{Info: &info, ImageID: "img"}})
	require.Nil(t, info.RebuildAdvice)

	slow := &ImageService{}
	slow.rebuildEvidence = func(ctx context.Context, _ []string) (map[string]query.RebuildEvidence, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	started := time.Now()
	slow.AttachRebuildAdvice(t.Context(), []RebuildAdviceTarget{{Info: &info, ImageID: "img"}})
	require.Less(t, time.Since(started), rebuildAdviceBound+time.Second, "a slow evidence read is bounded")
	require.Nil(t, info.RebuildAdvice)
}

func TestRebuildAdviceHiddenFromCallersWithoutVulnerabilityRead(t *testing.T) {
	s := adviceService(map[string]query.RebuildEvidence{"img": {Count: 1, HighestSeverity: "HIGH", CompletedAt: adviceScan}}, nil)
	info := &imagetypes.UpdateInfo{State: "local"}
	s.AttachRebuildAdvice(authz.WithVulnerabilitiesHidden(t.Context()), []RebuildAdviceTarget{{Info: &info, ImageID: "img"}})
	require.Nil(t, info.RebuildAdvice)
}

func TestRebuildAdviceRequiresTheScannedPlatform(t *testing.T) {
	s := adviceService(map[string]query.RebuildEvidence{"img": {Count: 1, HighestSeverity: "HIGH", CompletedAt: adviceScan, CompletedPlatform: "linux/amd64"}}, nil)
	arm := &imagetypes.UpdateInfo{State: "local"}
	amd := &imagetypes.UpdateInfo{State: "local"}
	unknown := &imagetypes.UpdateInfo{State: "local"}
	legacy := &imagetypes.UpdateInfo{State: "local"}
	s.rebuildEvidence = func(context.Context, []string) (map[string]query.RebuildEvidence, error) {
		return map[string]query.RebuildEvidence{"img": {Count: 1, HighestSeverity: "HIGH", CompletedAt: adviceScan, CompletedPlatform: "linux/amd64"}, "old": {Count: 1, HighestSeverity: "HIGH", CompletedAt: adviceScan}}, nil
	}
	s.AttachRebuildAdvice(t.Context(), []RebuildAdviceTarget{{Info: &arm, ImageID: "img", Platform: "linux/arm64"}, {Info: &amd, ImageID: "img", Platform: "linux/amd64"}, {Info: &unknown, ImageID: "img"}, {Info: &legacy, ImageID: "old", Platform: "linux/amd64"}})
	require.Nil(t, arm.RebuildAdvice, "another platform's findings are not this container's")
	require.NotNil(t, amd.RebuildAdvice)
	require.NotNil(t, unknown.RebuildAdvice)
	require.Nil(t, legacy.RebuildAdvice, "a scan without a recorded platform does not prove a known platform")
}
