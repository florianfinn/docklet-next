// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original exclusion between container runs and volume work that needs stopped containers.

package backup

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"

	"github.com/florianfinn/docklet-next/backend/internal/volume/bindpath"
	dto "github.com/florianfinn/docklet-next/types/backup"
	"github.com/florianfinn/docklet-next/types/volume"
)

// runHolds keeps two kinds of work on this host apart: runs that can start containers, and restores
// or backups that stopped them. It lives in memory, so nothing stays held after a crash.
type runHolds struct {
	mu        sync.Mutex
	next      int
	runs      map[int][]string
	exclusive map[int]string
}

// sameVolume also finds bind mounts whose folders contain each other.
func sameVolume(a, b string) bool {
	return a == b || volume.IsBindKey(a) && volume.IsBindKey(b) && bindpath.Overlap(volume.DisplayName(a), volume.DisplayName(b))
}

func (h *runHolds) add(register func(id int), remove func(id int)) func() {
	h.next++
	id := h.next
	register(id)
	return sync.OnceFunc(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		remove(id)
	})
}

// claim registers exclusive work unless a run uses the volume.
func (h *runHolds) claim(name string) (release func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, keys := range h.runs {
		if slices.ContainsFunc(keys, func(key string) bool { return sameVolume(key, name) }) {
			return nil, false
		}
	}
	return h.add(func(id int) {
		if h.exclusive == nil {
			h.exclusive = map[int]string{}
		}
		h.exclusive[id] = name
	}, func(id int) { delete(h.exclusive, id) }), true
}

// run registers the volumes of a container run unless exclusive work owns one of them.
func (h *runHolds) run(keys []string) (release func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for name := range maps.Values(h.exclusive) {
		if slices.ContainsFunc(keys, func(key string) bool { return sameVolume(key, name) }) {
			return nil, false
		}
	}
	return h.add(func(id int) {
		if h.runs == nil {
			h.runs = map[int][]string{}
		}
		h.runs[id] = keys
	}, func(id int) { delete(h.runs, id) }), true
}

// HoldForRun registers a run that can start containers with these volumes. ok is false while a
// restore, a backup with stopped containers or an unconfirmed writer owns one of them.
func (s *Service) HoldForRun(keys []string) (release func(), ok bool) {
	release, ok = s.holds.run(keys)
	if !ok {
		return nil, false
	}
	// Exclusive work sets its fence before it releases its claim, so this order misses none.
	if s.anyWriterFenced(keys) {
		release()
		return nil, false
	}
	return release, true
}

func (s *Service) anyWriterFenced(keys []string) bool {
	s.fenceMu.Lock()
	defer s.fenceMu.Unlock()
	for name, fenced := range s.writerFences {
		if fenced && slices.ContainsFunc(keys, func(key string) bool { return sameVolume(key, name) }) {
			return true
		}
	}
	return false
}

// claimExclusive makes the operation exclusive until its ownership ends.
func (s *Service) claimExclusive(owner *operationOwnership, name string) error {
	release, err := s.holds.claimed(name)
	if err != nil {
		return err
	}
	unlock := owner.release
	owner.release = sync.OnceFunc(func() {
		release()
		unlock()
	})
	return nil
}

// claimed is claim with the refusal that people and schedules see.
func (h *runHolds) claimed(name string) (func(), error) {
	release, ok := h.claim(name)
	if !ok {
		return nil, dto.NewProblem(409, "volume.workspace-busy", nil)
	}
	return release, nil
}

// acquireBackup owns the volume for one backup. A person hears at once that a run uses the volume of
// a backup that stops containers; a schedule has waited before.
func (s *Service) acquireBackup(ctx context.Context, name, trigger string, plan backupPlanInternal) (*operationOwnership, error) {
	_, owner, err := s.acquireOperation(ctx, name, "")
	if err != nil || !plan.stopContainers || trigger != dto.VolumeBackupTriggerManual {
		return owner, err
	}
	if err = s.claimExclusive(owner, name); err != nil {
		owner.Release(ctx)
		return nil, err
	}
	return owner, nil
}

// StoppedByBackup reports a container that an unfinished backup or restore stopped and starts again.
func (s *Service) StoppedByBackup(ctx context.Context, id string) (bool, error) {
	var recorded []string
	for table, open := range map[string]string{"volume_backups": "status = 'running'", "volume_restore_runs": "status = 'running' OR pending_restart"} {
		var rows []string
		if err := s.deps.DB.WithContext(ctx).Table(table).Where("stopped_containers IS NOT NULL").Where(open).Pluck("stopped_containers", &rows).Error; err != nil {
			return true, err
		}
		recorded = append(recorded, rows...)
	}
	for _, row := range recorded {
		var stopped []volume.StoppedContainer
		if err := json.Unmarshal([]byte(row), &stopped); err != nil {
			return true, err
		}
		if slices.ContainsFunc(stopped, func(c volume.StoppedContainer) bool { return c.ID == id }) {
			return true, nil
		}
	}
	return false, nil
}
