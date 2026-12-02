// Source: docklet-next/docs/design/update-policies.md
// Revision: cdfe93c3dd2557cb21586ae542ebc05cae9bc0af
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Configured-service policy checks retain comparable platform candidate digests.

package updater

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
)

func (s *UpdaterService) enrichPolicyObservation(ctx context.Context, ref, target, platform, project string, record *imageupdate.ImageUpdateRecord) {
	fail := func() {
		record.HasUpdate = false
		record.Platform = nil
		record.LatestManifest = nil
		record.LastError = new(imageDTO.Failure("update.check-unavailable", 503).Error())
	}
	if s.deps.ImageUpdates == nil {
		fail()
		return
	}
	observed, err := s.deps.ImageUpdates.NativeServiceObservation(ctx, ref, target, platform, project, record.ServiceName)
	if errors.Is(err, imageupdate.ErrLocalImage) {
		record.HasUpdate, record.UpdateType, record.LastError = false, imageupdate.UpdateTypeLocal, nil
		record.Platform, record.CurrentDigest, record.LatestDigest = nil, nil, nil
		record.CurrentCreated, record.LatestCreated, record.LatestManifest = nil, nil, nil
		return
	}
	if err != nil {
		// The persisted reason stays neutral; the log keeps the cause for diagnosis.
		slog.WarnContext(ctx, "Native update observation failed", "image", ref, "target", target, "project", project, "service", record.ServiceName, "elapsed", time.Since(record.CheckTime).String(), "code", imageDTO.Neutral(err, "", 0).Problem.Code, "error", err)
		fail()
		return
	}
	record.SetNativeObservation(observed.Observation)
	record.CurrentCreated, record.LatestCreated = observed.CurrentCreated, observed.LatestCreated
	record.LatestManifest = new(observed.LatestManifest)
	record.HasUpdate = record.UpdateInfo().HasUpdate
}
