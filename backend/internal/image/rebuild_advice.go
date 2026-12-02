// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original rebuild advice decorator for inventory envelopes.

package image

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/query"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
)

// rebuildAdviceHooks replace the live evidence and image readers in tests only.
type rebuildAdviceHooks struct {
	rebuildEvidence func(context.Context, []string) (map[string]query.RebuildEvidence, error)
	imageCreated    func(context.Context, string) *time.Time
}

// rebuildAdviceBound keeps advice from delaying inventory beyond this read.
const rebuildAdviceBound = 2 * time.Second

// RebuildAdviceTarget is one serialised update result and the image it describes.
// A known Platform must match the scan's recorded platform (a scan without one does
// not qualify); Created may be preset.
type RebuildAdviceTarget struct {
	Info     **imagetypes.UpdateInfo
	ImageID  string
	Platform string
	Created  *time.Time
}

// AttachRebuildAdvice runs last on an inventory envelope: each local result whose
// image has qualifying scan evidence is replaced by a copy carrying the advice.
// It never writes into a result it did not copy, and a failing or slow evidence read
// leaves the envelope as it was.
func (s *ImageService) AttachRebuildAdvice(ctx context.Context, targets []RebuildAdviceTarget) {
	if len(targets) == 0 || authz.VulnerabilitiesHidden(ctx) {
		return
	}
	read := s.rebuildEvidence
	if read == nil && s.vulnerabilityService != nil {
		read = s.vulnerabilityService.RebuildEvidence
	}
	if read == nil {
		return
	}
	eligible := targets[:0:0]
	ids := []string{}
	for _, target := range targets {
		if target.Info == nil || *target.Info == nil || (*target.Info).State != "local" || target.ImageID == "" {
			continue
		}
		eligible = append(eligible, target)
		if !slices.Contains(ids, target.ImageID) {
			ids = append(ids, target.ImageID)
		}
	}
	if len(eligible) == 0 {
		return
	}
	bounded, cancel := context.WithTimeout(ctx, rebuildAdviceBound)
	defer cancel()
	evidence, err := read(bounded, ids)
	if err != nil {
		// The error text may carry database or path details; log a stable message only.
		slog.WarnContext(ctx, "rebuild advice unavailable")
		return
	}
	created := map[string]*time.Time{}
	for _, target := range eligible {
		found, ok := evidence[target.ImageID]
		if !ok || found.Count < 1 || (target.Platform != "" && !imageupdate.SamePlatform(target.Platform, found.CompletedPlatform)) {
			continue
		}
		when := target.Created
		if when == nil {
			if cached, seen := created[target.ImageID]; seen {
				when = cached
			} else {
				when = s.imageCreatedInternal(bounded, target.ImageID)
				created[target.ImageID] = when
			}
		}
		copied := **target.Info
		copied.RebuildAdvice = &imagetypes.RebuildAdvice{
			ImageID:         target.ImageID,
			FindingCount:    found.Count,
			HighestSeverity: found.HighestSeverity,
			KnownExploited:  found.KnownExploited,
			ScannedAt:       found.CompletedAt.UTC(),
			ImageCreated:    when,
		}
		*target.Info = &copied
	}
}

func (s *ImageService) imageCreatedInternal(ctx context.Context, imageID string) *time.Time {
	if s.imageCreated != nil {
		return s.imageCreated(ctx, imageID)
	}
	if s.dockerService == nil {
		return nil
	}
	cli, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return nil
	}
	inspected, err := cli.ImageInspect(ctx, imageID)
	if err != nil {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, inspected.Created)
	if err != nil || parsed.IsZero() {
		return nil
	}
	return new(parsed.UTC())
}

// WithRebuildAdviceReaders replaces the evidence and image readers; other packages'
// tests use it to drive real envelope producers without a scanner database.
func (s *ImageService) WithRebuildAdviceReaders(evidence func(context.Context, []string) (map[string]query.RebuildEvidence, error), created func(context.Context, string) *time.Time) *ImageService {
	s.rebuildEvidence, s.imageCreated = evidence, created
	return s
}
