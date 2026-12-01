// Source: docklet-next/issues/604
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original operation entry and checked-local consumer persistence.

package imageupdate

import (
	"context"
	"github.com/distribution/reference"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	checkDTO "github.com/florianfinn/docklet-next/types/imageupdate"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"gorm.io/gorm"
)

func (s *ImageUpdateService) BeginCheck(ctx context.Context) context.Context {
	if c, err := s.dockerClientInternal(ctx); err == nil {
		return identity.BeginOperation(ctx, c)
	}
	return ctx
}

func (s *ImageUpdateService) saveLocalConsumerObservations(ctx context.Context, ref, inspectedID string, result *checkDTO.Response) error {
	if s.db == nil {
		return nil
	}
	if inspectedID == "" {
		return s.invalidateConsumerObservations(ctx, ref, result)
	}
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return err
	}
	tagged, ok := reference.TagNameOnly(named).(reference.Tagged)
	if !ok {
		return nil
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		rows := tx.Model(&ImageUpdateRecord{}).Where("repository=? AND tag=? AND container_id <> ''", reference.TrimNamed(named).String(), tagged.Tag())
		clear := map[string]any{"platform": nil, "has_update": false, "check_time": result.CheckTime, "current_created": nil, "latest_created": nil, "latest_manifest": nil, "current_digest": nil, "latest_digest": nil, "latest_version": nil}
		clear["last_error"] = imageDTO.Failure("update.check-unavailable", 503).Error()
		if err := rows.Where("image_id <> ? OR image_id IS NULL", inspectedID).Updates(clear).Error; err != nil {
			return err
		}
		clear["last_error"], clear["update_type"] = nil, UpdateTypeLocal
		return tx.Model(&ImageUpdateRecord{}).Where("repository=? AND tag=? AND container_id <> '' AND image_id=?", reference.TrimNamed(named).String(), tagged.Tag(), inspectedID).Updates(clear).Error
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
