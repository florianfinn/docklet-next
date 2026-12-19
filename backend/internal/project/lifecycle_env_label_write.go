// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 revision-checked env-write label write on the host holding the project.

package project

import (
	"bytes"
	"context"
	"errors"
	"os"
	"regexp"
	"slices"

	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"go.getarcane.app/acfs"
	acfstypes "go.getarcane.app/acfs/types"
)

// envWriteSplice is the byte editor; fault tests replace it to prove the verification.
var envWriteSplice = editEnvWriteGroup

var envWriteRevisionPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func envWriteUnsupported() error { return imageDTO.Failure("compose.label-edit-unsupported", 422) }

// SetEnvWriteLabel switches the env-write label of every named service in the primary
// Compose file, all or none. The saved revision is compared under contentMu, the fence
// of the editor save, lifecycleWrite and the pin write, just before the write.
func (s *ProjectService) SetEnvWriteLabel(ctx context.Context, id string, request dto.EnvWriteRequest, actor user.Actor) error {
	if actor.ID == "" || actor.ID == user.SystemUser.ID || !envWriteRevisionPattern.MatchString(request.ExpectedRevision) || len(request.Services) == 0 || len(request.Services) > 256 {
		return lifecycleFailure("update.invalid-target")
	}
	for i, service := range request.Services {
		if service == "" || len(service) > 128 || slices.Contains(request.Services[:i], service) {
			return lifecycleFailure("update.invalid-target")
		}
	}
	p, err := s.GetProjectFromDatabaseByID(ctx, id)
	if err != nil || p == nil {
		return lifecycleFailure("update.target-not-found")
	}
	s.contentMu.Lock()
	defer s.contentMu.Unlock()
	snapshot, err := s.lifecycleInputs(ctx, p)
	if err != nil {
		var problem *imageDTO.OperationError
		if errors.As(err, &problem) && problem.Problem.Binding != nil {
			return envWriteUnsupported()
		}
		return err
	}
	if snapshot.SavedRevision != request.ExpectedRevision {
		return imageDTO.Failure("compose.revision-conflict", 409)
	}
	if _, err := lifecyclePrimaryDocument(snapshot); err != nil {
		return envWriteUnsupported()
	}
	all := snapshot.Model.AllServices()
	for _, service := range request.Services {
		if _, ok := all[service]; !ok {
			return envWriteUnsupported()
		}
	}
	primary := lifecyclePrimaryPath(snapshot)
	index := slices.IndexFunc(snapshot.Files, func(f life.File) bool { return f.Path == primary && f.Present })
	if index < 0 {
		return envWriteUnsupported()
	}
	before := snapshot.Files[index].Content
	after, ok := envWriteSplice(before, request.Services, request.Enabled)
	if !ok {
		return envWriteUnsupported()
	}
	if bytes.Equal(before, after) {
		return nil
	}
	if !verifyEnvWriteTree(before, after, request.Services, request.Enabled) || !verifyEnvWriteModel(snapshot, index, after, request.Services, request.Enabled, s.lifecycleEnvAutoInject(ctx)) {
		return envWriteUnsupported()
	}
	entry, err := (acfs.Root{Path: p.Path}).Stat(ctx, "/"+primary, acfstypes.StatOptions{})
	if err != nil || entry.IsSymlink || entry.IsDirectory {
		return lifecycleFailure("update.target-changed")
	}
	if err := lifecycleWriteFile(ctx, p.Path, "/"+primary, after, acfs.WriteOptions{Mode: os.FileMode(entry.UnixMode).Perm(), InPlace: true}); err != nil {
		return lifecycleFailure("update.persistence-failed")
	}
	s.invalidateProjectCaches(p.ID)
	s.logProjectEvent(ctx, event.EventTypeProjectUpdate, p.ID, p.Name, actor, database.JSON{"action": "env_write_label", "enabled": request.Enabled, "services": request.Services, "expectedRevision": request.ExpectedRevision}, "could not record env-write label edit")
	return nil
}

// verifyEnvWriteModel renders the saved and the edited snapshot privately (all profiles)
// and accepts only when the effective models differ in the env-write label alone.
func verifyEnvWriteModel(snapshot *life.Snapshot, index int, after []byte, services []string, allow, inject bool) bool {
	edited := *snapshot
	edited.Files = slices.Clone(snapshot.Files)
	edited.Files[index].Content = after
	original, err := renderEnvSnapshot(snapshot, inject)
	if err != nil {
		return false
	}
	desired, err := renderEnvSnapshot(&edited, inject)
	if err != nil {
		return false
	}
	for _, name := range services {
		for _, models := range [][2]compose.Services{{original.Services, desired.Services}, {original.DisabledServices, desired.DisabledServices}} {
			old, okOld := models[0][name]
			svc, okNew := models[1][name]
			if okOld != okNew || !okOld {
				continue
			}
			if (svc.Labels[envWriteLabel] == "true") != allow {
				return false
			}
			labels := compose.Labels{}
			for key, value := range svc.Labels {
				if key != envWriteLabel {
					labels[key] = value
				}
			}
			if value, ok := old.Labels[envWriteLabel]; ok {
				labels[envWriteLabel] = value
			}
			if len(labels) == 0 && old.Labels == nil {
				labels = nil
			}
			svc.Labels = labels
			models[1][name] = svc
		}
	}
	return life.Hash(original) == life.Hash(desired) && life.Hash(original.DisabledServices) == life.Hash(desired.DisabledServices)
}
