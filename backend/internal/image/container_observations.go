// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Extracts Docklet's container observation lookup and retains checked-local results across tag moves.

// The extracted lookup retains its adopted source notice.
// Source: getarcaneapp/arcane/backend/internal/image/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; scoped container update projection.

package image

import (
	"context"
	"fmt"
	"strings"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	"github.com/moby/moby/api/types/container"
	"go.getarcane.app/updater"
	"go.getarcane.app/updater/pkg/utils/tagpolicy"
)

// GetUpdateInfoByContainers resolves checked-local results by running image
// identity, including Docker's image-ID spelling after a tag moves. Registry
// observations retain their reference, identity and policy checks.
func (s *ImageService) GetUpdateInfoByContainers(ctx context.Context, containers []container.Summary) (map[string]*imagetypes.UpdateInfo, error) {
	result := make(map[string]*imagetypes.UpdateInfo)
	if s.db == nil || len(containers) == 0 {
		return result, nil
	}
	live := make(map[string]container.Summary, len(containers))
	ids, imageIDs := []string{}, []string{}
	digest := map[string]bool{}
	for _, cnt := range containers {
		if cnt.ID == "" || imageref.IsUpdateCheckDisabled(cnt.Labels) {
			continue
		}
		live[cnt.ID] = cnt
		ids = append(ids, cnt.ID)
		policy, err := tagpolicy.Resolve(cnt.Image, updater.DefaultLabelPolicy().TagPolicy(cnt.Labels))
		if err == nil && policy.Strategy == "digest" {
			digest[cnt.ID] = true
			if strings.TrimSpace(cnt.ImageID) != "" {
				imageIDs = append(imageIDs, cnt.ImageID)
			}
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	var records []imageupdate.ImageUpdateRecord
	if err := s.db.WithContext(ctx).Where("container_id IN ?", ids).Find(&records).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch container update records: %w", err)
	}
	for i := range records {
		record := &records[i]
		cnt := live[record.ContainerID]
		if record.UpdateType == imageupdate.UpdateTypeLocal && record.LastError == nil {
			if record.ID == "container::"+cnt.ID && cnt.ImageID != "" && record.ImageID == cnt.ImageID {
				if cnt.Image == cnt.ImageID {
					// Docker lists the running ID as the reference after the tag moves.
					// Project that spelling so list consumers still match the observation.
					info := record.UpdateInfo()
					info.ImageRef = cnt.Image
					result[cnt.ID] = info
				} else if record.PolicyKey == imageref.UpdatePolicyKey(cnt.Image, cnt.Labels) {
					result[cnt.ID] = record.UpdateInfo()
				}
			}
			continue
		}
		if record.PolicyKey == imageref.UpdatePolicyKey(cnt.Image, cnt.Labels) && (!digest[cnt.ID] || (record.ID == "container::"+cnt.ID && cnt.ImageID != "" && record.ImageID == cnt.ImageID && imageupdate.SameUpdateReference(record.Repository+":"+record.Tag, cnt.Image))) {
			result[cnt.ID] = record.UpdateInfo()
		}
	}
	byImage, err := imageupdate.ImageRecords(s.db.WithContext(ctx), imageIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch update records: %w", err)
	}
	for id := range digest {
		cnt := live[id]
		if result[id] == nil {
			if record := byImage[cnt.ImageID]; record != nil && imageupdate.SameUpdateReference(record.Repository+":"+record.Tag, cnt.Image) {
				result[id] = imageupdate.ScopeSharedObservation(record, cnt.ImageManifestDescriptor)
			}
		}
	}
	return result, nil
}
