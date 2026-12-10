// Source: docklet-next/docs/design/images-updates-identity.md
// Revision: fcf8c8d3a079154c299912a7e22e0e903e5e4e38
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Acknowledge only native previews satisfied by a local pull; project-scoped acknowledgement of verified installed stack images.

package imageupdate

import (
	"context"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	"gorm.io/gorm"
	"time"
)

type pullAcknowledgement struct {
	record                    ImageUpdateRecord
	platform, current, latest string
}

func (s *ImageUpdateService) MarkImageRefUpToDateAfterPull(ctx context.Context, ref string) error {
	if s.db == nil {
		return nil
	}
	_, tag, repositories, ok := imageref.ParseUpdateLookup(ref)
	if !ok {
		return nil
	}
	var records []ImageUpdateRecord
	if err := s.db.WithContext(ctx).Where("tag = ? AND repository IN ?", tag, repositoryCandidatesSliceInternal(repositories)).Find(&records).Error; err != nil {
		return err
	}
	native := false
	ready := []pullAcknowledgement{}
	for _, record := range records {
		info := record.UpdateInfo()
		if info.Platform == "" {
			continue
		}
		native = true
		ack, ok, err := s.pulledAcknowledgementInternal(ctx, record, ref)
		if err != nil {
			return err
		}
		if ok {
			ready = append(ready, ack)
		}
	}
	if !native {
		return s.markLegacyImageRefAfterPull(ctx, ref)
	}
	return s.writePullAcknowledgementsInternal(ctx, ready, tag)
}

// InstalledImage is the verified image a stack service runs: its local image ID
// and, on the containerd store, its platform manifest digest. PolicyKey,
// Repository and Tag describe the deployed definition; an acknowledgement
// stores them, so a version update reads as the new reference.
type InstalledImage struct{ ImageID, Digest, PolicyKey, Repository, Tag string }

// MarkProjectServicesInstalled stamps the images a verified stack lifecycle
// observed running (running), then acknowledges the checks of the installed
// services whose candidate is that image. Stamp and acknowledgement share the
// project lock with SaveProjectChecks, so a check observed before the stamp
// cannot replace the acknowledgement; a check saved before it is acknowledged too.
func (s *ImageUpdateService) MarkProjectServicesInstalled(ctx context.Context, projectID string, running, installed map[string]InstalledImage) error {
	if s == nil {
		return nil
	}
	p := s.projectInstallsInternal(projectID)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stampInternal(running)
	if s.db == nil || len(installed) == 0 {
		return nil
	}
	ids := make([]string, 0, len(installed))
	for service := range installed {
		ids = append(ids, "project::"+projectID+"::"+service)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var records []ImageUpdateRecord
		if err := tx.Where("id IN ? AND project_id = ?", ids, projectID).Find(&records).Error; err != nil {
			return err
		}
		for _, record := range records {
			if record.Platform == nil || record.CurrentDigest == nil || record.LatestDigest == nil || record.LastError != nil {
				continue
			}
			observed, err := identity.DecodeObservation(*record.Platform, *record.CurrentDigest, *record.LatestDigest)
			if err != nil {
				continue
			}
			// The stored key is the image ID on the classic store and the platform manifest on containerd.
			image := installed[record.ServiceName]
			key := image.ImageID
			if observed.SharedIndex() {
				key = image.Digest
			}
			if key == "" || key != *record.LatestDigest {
				continue
			}
			acknowledged := map[string]any{"has_update": false, "latest_manifest": nil, "current_digest": key, "current_version": gorm.Expr("COALESCE(latest_version, current_version)"), "current_created": record.LatestCreated, "check_time": time.Now().UTC()}
			// A version update changed the definition's tag; the row now describes it.
			if image.PolicyKey != "" {
				acknowledged["policy_key"] = image.PolicyKey
			}
			if image.Repository != "" && image.Tag != "" {
				acknowledged["repository"], acknowledged["tag"] = image.Repository, image.Tag
			}
			if err := tx.Model(&ImageUpdateRecord{}).Where("id = ? AND latest_digest = ?", record.ID, key).Updates(acknowledged).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// pulledAcknowledgementInternal reports whether ref's local image is the row's
// candidate at the row's platform.
func (s *ImageUpdateService) pulledAcknowledgementInternal(ctx context.Context, record ImageUpdateRecord, ref string) (pullAcknowledgement, bool, error) {
	info := record.UpdateInfo()
	if info.Error != "" {
		return pullAcknowledgement{}, false, nil
	}
	local, err := s.ResolveLocal(ctx, ref, info.Platform)
	if err != nil {
		return pullAcknowledgement{}, false, err
	}
	if local.Key.String() != info.LatestDigest {
		return pullAcknowledgement{}, false, nil
	}
	// A newly pulled local ID cannot acknowledge a still-running older consumer.
	if record.ContainerID != "" && record.ImageID != local.ID.String() {
		return pullAcknowledgement{}, false, nil
	}
	p, current, latest := local.CurrentObservation().Storage()
	return pullAcknowledgement{record, p, current, latest}, true, nil
}

func (s *ImageUpdateService) writePullAcknowledgementsInternal(ctx context.Context, ready []pullAcknowledgement, tag string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, ack := range ready {
			record := ack.record
			// A later check may replace this preview while Docker reads are in flight.
			if err := tx.Model(&ImageUpdateRecord{}).Where(map[string]any{"id": record.ID, "check_time": record.CheckTime, "policy_key": record.PolicyKey, "latest_digest": record.LatestDigest, "latest_version": record.LatestVersion, "current_digest": record.CurrentDigest, "last_error": record.LastError, "has_update": record.HasUpdate}).Updates(map[string]any{"has_update": false, "latest_manifest": nil, "platform": ack.platform, "current_digest": ack.current, "latest_digest": ack.latest, "current_version": tag, "latest_version": tag, "current_created": record.LatestCreated, "check_time": time.Now().UTC()}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
