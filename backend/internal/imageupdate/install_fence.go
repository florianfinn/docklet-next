// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 8ae3c7ebff23ff3a66ff61ced6190b4097ed438b
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original install fence for stack update checks that overlap a verified stack lifecycle.

package imageupdate

import (
	"context"
	"errors"
	"sync"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	"gorm.io/gorm"
)

// InstallFence is a stack check's view of the project's install counter, taken
// before its first Docker read.
type InstallFence struct{ gen uint64 }

// projectInstalls holds the per-service install stamps of one project. Its
// mutex serialises stamps and check saves; it covers SQLite work only.
type projectInstalls struct {
	mu       sync.Mutex
	counter  uint64
	services map[string]serviceInstall
}

type serviceInstall struct {
	gen   uint64
	image InstalledImage
}

// afterInstallFenceCompare runs in tests between the fence decision and the
// save transaction, while the project lock is held.
var afterInstallFenceCompare func()

// installRegistries holds each ImageUpdateService's project stamps beside the
// adopted service struct; production builds one service per process.
var installRegistries sync.Map

type installRegistry struct {
	mu       sync.Mutex
	projects map[string]*projectInstalls
}

func (s *ImageUpdateService) projectInstallsInternal(projectID string) *projectInstalls {
	value, _ := installRegistries.LoadOrStore(s, &installRegistry{projects: map[string]*projectInstalls{}})
	registry := value.(*installRegistry)
	registry.mu.Lock()
	defer registry.mu.Unlock()
	p := registry.projects[projectID]
	if p == nil {
		p = &projectInstalls{services: map[string]serviceInstall{}}
		registry.projects[projectID] = p
	}
	return p
}

// ProjectInstallFence returns the fence a stack check carries to SaveProjectChecks.
func (s *ImageUpdateService) ProjectInstallFence(projectID string) InstallFence {
	p := s.projectInstallsInternal(projectID)
	p.mu.Lock()
	defer p.mu.Unlock()
	return InstallFence{gen: p.counter}
}

// stampInternal records the images a verified lifecycle observed running. The
// caller holds p.mu. Services outside running keep their earlier stamps.
func (p *projectInstalls) stampInternal(running map[string]InstalledImage) {
	if len(running) == 0 {
		return
	}
	p.counter++
	for service, image := range running {
		p.services[service] = serviceInstall{gen: p.counter, image: image}
	}
}

// fencedInternal reports whether record was observed before a newer stamp of
// its service and did not see the stamped image. The key is chosen like the
// acknowledgement chooses it; rows without a valid observation are fenced too.
func (p *projectInstalls) fencedInternal(fence InstallFence, record ImageUpdateRecord) bool {
	stamp, ok := p.services[record.ServiceName]
	if !ok || stamp.gen <= fence.gen {
		return false
	}
	if record.Platform == nil || record.CurrentDigest == nil || record.LatestDigest == nil {
		return true
	}
	observed, err := identity.DecodeObservation(*record.Platform, *record.CurrentDigest, *record.LatestDigest)
	if err != nil {
		return true
	}
	key := stamp.image.ImageID
	if observed.SharedIndex() {
		key = stamp.image.Digest
	}
	return key == "" || *record.CurrentDigest != key
}

// SaveProjectChecks replaces a project's stored service checks with records,
// except services whose record the install fence rejects: their stored row
// stays. It returns the stored rows of the records' services.
func (s *ImageUpdateService) SaveProjectChecks(ctx context.Context, projectID string, fence InstallFence, records []ImageUpdateRecord) ([]ImageUpdateRecord, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("image update store unavailable")
	}
	p := s.projectInstallsInternal(projectID)
	p.mu.Lock()
	defer p.mu.Unlock()
	saved := make([]ImageUpdateRecord, 0, len(records))
	kept := []string{}
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
		if p.fencedInternal(fence, record) {
			kept = append(kept, record.ID)
			continue
		}
		saved = append(saved, record)
	}
	if afterInstallFenceCompare != nil {
		afterInstallFenceCompare()
	}
	var stored []ImageUpdateRecord
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		remove := tx.Where("project_id = ?", projectID)
		if len(kept) > 0 {
			remove = remove.Where("id NOT IN ?", kept)
		}
		if err := remove.Delete(&ImageUpdateRecord{}).Error; err != nil {
			return err
		}
		if len(saved) > 0 {
			if err := tx.Create(&saved).Error; err != nil {
				return err
			}
		}
		if len(ids) == 0 {
			return nil
		}
		return tx.Where("project_id = ? AND id IN ?", projectID, ids).Find(&stored).Error
	})
	if err != nil {
		return nil, err
	}
	byID := make(map[string]ImageUpdateRecord, len(stored))
	for _, record := range stored {
		byID[record.ID] = record
	}
	effective := make([]ImageUpdateRecord, 0, len(stored))
	for _, id := range ids {
		if record, ok := byID[id]; ok {
			effective = append(effective, record)
		}
	}
	return effective, nil
}
