// Source: docklet-next/issues/604
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original operation entry and checked-local consumer persistence; #747 reuses a pass-shared container list.

package imageupdate

import (
	"context"

	"github.com/florianfinn/docklet-next/backend/internal/image/guard"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	checkDTO "github.com/florianfinn/docklet-next/types/imageupdate"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *ImageUpdateService) BeginCheck(ctx context.Context) context.Context {
	if c, err := s.dockerClientInternal(ctx); err == nil {
		return identity.BeginOperation(ctx, c)
	}
	return ctx
}

// ReadLocalUpdateInfo observes local provenance without reading a registry.
func (s *ImageUpdateService) ReadLocalUpdateInfo(ctx context.Context, ref string) (*checkDTO.Response, error) {
	if err := guard.ValidateReference(ref); err != nil {
		return nil, err
	}
	return s.readImageObservationAt(ctx, ref, "", nil, true)
}

func (s *ImageUpdateService) saveLocalObservation(ctx context.Context, c *client.Client, ref string, record ImageUpdateRecord) error {
	listed, err := identity.ListContainers(ctx, c)
	if err != nil {
		// The inspected image is proven local; consumers stay as they were until they can be enumerated.
		if e := s.db.WithContext(ctx).Save(&record).Error; e != nil {
			return imageDTO.Failure("update.persistence-failed", 500)
		}
		return nil
	}
	consumers := make([]ImageUpdateRecord, 0, len(listed.Items))
	for _, item := range listed.Items {
		if item.ID == "" || item.ImageID != record.ImageID || !SameUpdateReference(ref, item.Image) || imageref.IsUpdateCheckDisabled(item.Labels) {
			continue
		}
		consumers = append(consumers, ImageUpdateRecord{
			ID: "container::" + item.ID, ContainerID: item.ID, ImageID: item.ImageID,
			Repository: record.Repository, Tag: record.Tag, PolicyKey: imageref.UpdatePolicyKey(item.Image, item.Labels),
			CheckTime: record.CheckTime, UpdateType: UpdateTypeLocal, AuthMethod: record.AuthMethod,
		})
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&record).Error; err != nil {
			return err
		}
		rows := func() *gorm.DB {
			return tx.Model(&ImageUpdateRecord{}).Where("repository = ? AND tag = ? AND container_id <> ''", record.Repository, record.Tag)
		}
		clear := map[string]any{"platform": nil, "has_update": false, "check_time": record.CheckTime, "current_created": nil, "latest_created": nil, "latest_manifest": nil, "current_digest": nil, "latest_digest": nil, "latest_version": nil}
		clear["last_error"] = imageDTO.Failure("update.check-unavailable", 503).Error()
		// A checked-local observation belongs to the running image, even after the tag moves.
		if err := rows().Where("(image_id <> ? OR image_id IS NULL) AND (COALESCE(update_type, '') <> ? OR last_error IS NOT NULL)", record.ImageID, UpdateTypeLocal).Updates(clear).Error; err != nil {
			return err
		}
		clear["last_error"], clear["update_type"] = nil, UpdateTypeLocal
		if err := rows().Where("image_id = ?", record.ImageID).Updates(clear).Error; err != nil {
			return err
		}

		if len(consumers) == 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(consumers, 100).Error
	})
	if err != nil {
		return imageDTO.Failure("update.persistence-failed", 500)
	}
	return nil
}

// ServiceRegistrySource adds repository evidence only on provenance-aware daemons.
func ServiceRegistrySource(ctx context.Context, c *client.Client, img image.InspectResponse, ref string) bool {
	evidence := !identity.ProvenanceRequired(ctx, c) || repositoryEvidence(ref, img.RepoDigests)
	return identity.RegistrySource(ctx, c, img, evidence)
}
