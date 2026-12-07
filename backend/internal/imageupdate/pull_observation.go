// Source: docklet-next/docs/design/images-updates-identity.md
// Revision: fcf8c8d3a079154c299912a7e22e0e903e5e4e38
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Acknowledge only native previews satisfied by a local pull; project-scoped acknowledgement of installed stack services.

package imageupdate

import (
	"context"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	"gorm.io/gorm"
	"slices"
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

// MarkProjectServicesInstalled acknowledges only the named project's service
// checks (service → installed reference) whose candidate the reference now
// resolves to locally. Unresolvable rows are skipped; other rows stay untouched.
func (s *ImageUpdateService) MarkProjectServicesInstalled(ctx context.Context, projectID string, services map[string]string) error {
	if s.db == nil || len(services) == 0 {
		return nil
	}
	ids := make([]string, 0, len(services))
	for service := range services {
		ids = append(ids, "project::"+projectID+"::"+service)
	}
	var records []ImageUpdateRecord
	if err := s.db.WithContext(ctx).Where("id IN ? AND project_id = ?", ids, projectID).Find(&records).Error; err != nil {
		return err
	}
	ready := map[string][]pullAcknowledgement{}
	for _, record := range records {
		ref := services[record.ServiceName]
		_, tag, repositories, ok := imageref.ParseUpdateLookup(ref)
		if !ok || record.Tag != tag || !slices.Contains(repositoryCandidatesSliceInternal(repositories), record.Repository) || record.UpdateInfo().Platform == "" {
			continue
		}
		ack, ok, err := s.pulledAcknowledgementInternal(ctx, record, ref)
		if err != nil || !ok {
			continue
		}
		ready[tag] = append(ready[tag], ack)
	}
	for tag, acks := range ready {
		if err := s.writePullAcknowledgementsInternal(ctx, acks, tag); err != nil {
			return err
		}
	}
	return nil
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
