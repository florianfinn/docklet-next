// Source: docklet-next/issues/315
// Revision: 1e13c0e4d6fc576a464fa92b145063016c27a1c2
// Retrieved: 2026-10-30
// License: Apache-2.0
// Deviations: Original durable recreate effects and exact-identity startup compensation; M18 standalone image update and restore safety; a foreign claim on only the reserved new name compensates.

package container

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/recreatenet"
	dto "github.com/florianfinn/docklet-next/types/container"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	updaterDTO "github.com/florianfinn/docklet-next/types/updater"
	dockercontainer "github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"go.getarcane.app/docker/compat"
	"go.getarcane.app/docker/types"
)

// recreateEffectTimeout bounds the detached effect and compensation sequence.
const recreateEffectTimeout = 5 * time.Minute

type recreateUncertain struct{ cause error }

func (e *recreateUncertain) Error() string          { return "container.recreate-ambiguous" }
func (e *recreateUncertain) RuntimeUncertain() bool { return true }
func (e *recreateUncertain) Unwrap() error          { return e.cause }
func (s *ContainerService) saveRecreate(ctx context.Context, j *RecreateJournal, phase string) error {
	j.Phase, j.UpdatedAt = phase, time.Now().UTC()
	if s.operations == nil || s.operations.db == nil {
		return &recreateUncertain{cause: errors.New("recreate journal unavailable")}
	}
	if err := s.operations.db.WithContext(ctx).Save(j).Error; err != nil {
		return &recreateUncertain{cause: err}
	}
	publishRecreateStep(ctx, phase)
	return nil
}

// recreateSteps names the run steps shown for committed journal phases; the
// journal stays the recovery record. Startup recovery has no progress writer.
var recreateSteps = map[string]string{
	"intent-rename": "Renaming container", "intent-create": "Creating replacement",
	"intent-start": "Starting replacement", "intent-remove-old": "Removing previous container",
	"comp-remove-new": "Restoring previous container", "comp-rename-old": "Restoring previous container",
	"comp-start-old": "Restoring previous container",
}

func publishRecreateStep(ctx context.Context, phase string) {
	step, ok := recreateSteps[phase]
	writer, _ := ctx.Value(types.ProgressWriterKey{}).(io.Writer)
	if !ok || writer == nil {
		return
	}
	frame, _ := json.Marshal(map[string]string{"step": step})
	_, _ = writer.Write(append(frame, '\n'))
}
func (s *ContainerService) recreateDurable(ctx context.Context, c *client.Client, old dockercontainer.InspectResponse, name string, config *dockercontainer.Config, host *dockercontainer.HostConfig, networks *network.NetworkingConfig, apiVersion string) (string, error) {
	run := updaterDTO.ExecutionIdentityFromContext(ctx).RunID
	// Cancellation and the run deadline are honoured only before the first
	// journal write; afterwards the sequence and its compensation run detached.
	if err := ctx.Err(); err != nil {
		return "", err
	}
	host, err := recreateVolumeHostConfig(ctx, old, host)
	if err != nil {
		return "", err
	}
	budget := recreateEffectTimeout
	watch := deferredRecreateFrom(ctx)
	if watch != nil {
		budget = observedRecreateBudget
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget)
	defer cancel()
	j := &RecreateJournal{RunID: run, OldID: old.ID, OldName: strings.TrimPrefix(old.Name, "/"), BackupName: strings.TrimPrefix(old.Name, "/") + "-docklet-recreate-" + run, NewName: name, WasRunning: old.State != nil && old.State.Running, AutoRemove: old.HostConfig != nil && old.HostConfig.AutoRemove}
	if expected, ok := ctx.Value(expectedContainerImageKey{}).(string); ok {
		j.ExpectedImageID = &expected
	}
	if err := s.saveRecreate(ctx, j, "intent-rename"); err != nil {
		// No effect ran yet, so this is an ordinary failure. The terminal
		// transaction's journal check still holds the run if the row committed.
		return "", fmt.Errorf("recreate journal: %w", errors.Unwrap(err))
	}
	if observed := observedRecreateFrom(ctx); observed != nil {
		observed.journaled = true
	}
	var tail func() (string, error)
	fail := func(step string, effectErr error) (string, error) {
		if ctx.Err() != nil {
			return "", &recreateUncertain{cause: effectErr}
		}
		recovery, err := s.recoverRecreate(ctx, c, j)
		if errors.Is(err, errObservedContinue) {
			// The errored effect completed in the daemon: continue at started.
			if j.WasRunning {
				if err := s.saveRecreate(ctx, j, "started"); err != nil {
					return "", err
				}
			}
			return tail()
		}
		if err != nil {
			// A failed recovery read is no outcome: the journal stays unresolved and
			// the run stays held for startup recovery.
			return "", &recreateUncertain{cause: err}
		}
		if recovery.Result != nil {
			dto.RecordRecreateResult(ctx, *recovery.Result)
			// A refused replacement is still live; the run keeps its failure.
			if recovery.Code != "" {
				return recovery.Result.NewID, imageDTO.Failure(recovery.Code, 409)
			}
			return recovery.Result.NewID, nil
		}
		return "", dto.RecreateFailure(recovery.Code, step)
	}
	tail = func() (string, error) { return s.recreateTail(ctx, c, j, watch, fail) }
	if _, err := c.ContainerRename(ctx, j.OldID, client.ContainerRenameOptions{NewName: j.BackupName}); err != nil {
		return fail("rename", err)
	}
	if err := s.saveRecreate(ctx, j, "renamed"); err != nil {
		return "", err
	}
	// intent-create covers stopping the original as preparation for create. The
	// observed write after stop preserves the recovery timestamp before creation.
	if j.WasRunning && !j.AutoRemove {
		if err := s.saveRecreate(ctx, j, "intent-create"); err != nil {
			return "", err
		}
		if _, err := c.ContainerStop(ctx, j.OldID, client.ContainerStopOptions{Timeout: new(30)}); err != nil {
			return fail("stop", err)
		}
		if err := s.saveRecreate(ctx, j, "intent-create"); err != nil {
			return "", err
		}
	}
	if err := s.saveRecreate(ctx, j, "intent-create"); err != nil {
		return "", err
	}
	copied := *config
	copied.Labels = maps.Clone(config.Labels)
	if copied.Labels == nil {
		copied.Labels = map[string]string{}
	}
	copied.Labels["io.docklet.run"] = run
	if len(old.ID) >= 12 && copied.Hostname == old.ID[:12] {
		copied.Hostname = ""
	}
	created, err := compat.ContainerCreateWithCompatibilityForAPIVersion(ctx, c, client.ContainerCreateOptions{Config: &copied, HostConfig: recreatenet.Host(host, networks), NetworkingConfig: networks, Name: name}, apiVersion)
	if err != nil {
		return fail("create", err)
	}
	j.NewID = created.ID
	if err := s.saveRecreate(ctx, j, "created"); err != nil {
		return "", err
	}
	if j.WasRunning {
		if err := s.saveRecreate(ctx, j, "intent-start"); err != nil {
			return "", err
		}
		if j.AutoRemove {
			if _, err := c.ContainerStop(ctx, j.OldID, client.ContainerStopOptions{Timeout: new(30)}); err != nil {
				return fail("stop", err)
			}
			if err := s.saveRecreate(ctx, j, "intent-start"); err != nil {
				return "", err
			}
		}
		if _, err := c.ContainerStart(ctx, j.NewID, client.ContainerStartOptions{}); err != nil {
			return fail("start", err)
		}
		if err := s.saveRecreate(ctx, j, "started"); err != nil {
			return "", err
		}
	}
	return tail()
}

// recreateTail removes the original after the replacement is in place. An
// observed update first proves and observes the replacement while the original
// is kept, and compensates instead of removing it on failure.
func (s *ContainerService) recreateTail(ctx context.Context, c *client.Client, j *RecreateJournal, watch *observedRecreate, fail func(string, error) (string, error)) (string, error) {
	if watch != nil {
		if handled, err := s.observeReplacement(ctx, c, j, watch); handled {
			return "", err
		}
	}
	if err := s.saveRecreate(ctx, j, "intent-remove-old"); err != nil {
		return "", err
	}
	if !j.AutoRemove || !j.WasRunning {
		if _, err := c.ContainerRemove(ctx, j.OldID, client.ContainerRemoveOptions{Force: true}); err != nil {
			return fail("remove", err)
		}
	}
	if err := s.saveRecreate(ctx, j, "done"); err != nil {
		return "", err
	}
	if err := s.verifyImageRecreate(ctx, c, j); err != nil {
		// A replacement that runs another image is still the live container;
		// the origin follows it even though the update is refused.
		if refusedReplacement(err) {
			dto.RecordRecreateResult(ctx, *recreateResult(j))
		}
		return j.NewID, err
	}
	result := recreateResult(j)
	dto.RecordRecreateResult(ctx, *result)
	return j.NewID, nil
}
func recreateResult(j *RecreateJournal) *dto.RecreateResult {
	return &dto.RecreateResult{OldID: j.OldID, NewID: j.NewID, OldName: j.OldName, NewName: j.NewName}
}
func recreateInspect(ctx context.Context, c *client.Client, id string) (*dockercontainer.InspectResponse, error) {
	if id == "" {
		return nil, nil
	}
	ctx, cancel := recreateCallContext(ctx)
	defer cancel()
	response, err := compat.ContainerInspectWithCompatibility(ctx, c, id, client.ContainerInspectOptions{})
	if errdefs.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &response.Container, nil
}
func (s *ContainerService) ambiguousRecreate(ctx context.Context, j *RecreateJournal) (dto.RecreateRecovery, error) {
	err := s.saveRecreate(ctx, j, "ambiguous")
	return dto.RecreateRecovery{RunID: j.RunID, Code: "container.recreate-ambiguous"}, err
}
func (s *ContainerService) recoveredRecreate(ctx context.Context, j *RecreateJournal) (dto.RecreateRecovery, error) {
	err := s.saveRecreate(ctx, j, "rolled-back")
	return dto.RecreateRecovery{RunID: j.RunID, Code: "container.recreate-recovered"}, err
}

// Compensation persists each intent, observes exact IDs and tolerates an effect
// already completed by the prior process. It never recreates or pulls an image.
func (s *ContainerService) compensateRecreate(ctx context.Context, c *client.Client, j *RecreateJournal, old, replacement *dockercontainer.InspectResponse) (dto.RecreateRecovery, error) {
	if old == nil {
		return s.ambiguousRecreate(ctx, j)
	}
	if replacement != nil {
		if err := s.saveRecreate(ctx, j, "comp-remove-new"); err != nil {
			return dto.RecreateRecovery{}, err
		}
		if err := recreateCall(ctx, func(ctx context.Context) error {
			_, err := c.ContainerRemove(ctx, replacement.ID, client.ContainerRemoveOptions{Force: true})
			return err
		}); err != nil {
			return s.recreateEffectFailed(ctx, j, err)
		}
		if err := s.saveRecreate(ctx, j, "comp-rename-old"); err != nil {
			return dto.RecreateRecovery{}, err
		}
	}
	if strings.TrimPrefix(old.Name, "/") != j.OldName {
		claimed, err := recreateInspect(ctx, c, j.OldName)
		if err != nil {
			return dto.RecreateRecovery{}, err
		}
		if claimed != nil && claimed.ID != j.OldID {
			return s.ambiguousRecreate(ctx, j)
		}
		if err := s.saveRecreate(ctx, j, "comp-rename-old"); err != nil {
			return dto.RecreateRecovery{}, err
		}
		if err := recreateCall(ctx, func(ctx context.Context) error {
			_, err := c.ContainerRename(ctx, j.OldID, client.ContainerRenameOptions{NewName: j.OldName})
			return err
		}); err != nil {
			return s.recreateEffectFailed(ctx, j, err)
		}
		if err := s.saveRecreate(ctx, j, "comp-start-old"); err != nil {
			return dto.RecreateRecovery{}, err
		}
	}
	if j.WasRunning && (old.State == nil || !old.State.Running) {
		if err := s.saveRecreate(ctx, j, "comp-start-old"); err != nil {
			return dto.RecreateRecovery{}, err
		}
		if err := recreateCall(ctx, func(ctx context.Context) error {
			_, err := c.ContainerStart(ctx, j.OldID, client.ContainerStartOptions{})
			return err
		}); err != nil {
			return s.recreateEffectFailed(ctx, j, err)
		}
		if err := s.saveRecreate(ctx, j, "rolled-back"); err != nil {
			return dto.RecreateRecovery{}, err
		}
	}
	return s.recoveredRecreate(ctx, j)
}
func (s *ContainerService) finishRecoveredRecreate(ctx context.Context, c *client.Client, j *RecreateJournal, old *dockercontainer.InspectResponse) (dto.RecreateRecovery, error) {
	if err := s.saveRecreate(ctx, j, "intent-remove-old"); err != nil {
		return dto.RecreateRecovery{}, err
	}
	if old != nil {
		if err := recreateCall(ctx, func(ctx context.Context) error {
			_, err := c.ContainerRemove(ctx, j.OldID, client.ContainerRemoveOptions{Force: true})
			return err
		}); err != nil {
			return s.recreateEffectFailed(ctx, j, err)
		}
	}
	if err := s.saveRecreate(ctx, j, "done"); err != nil {
		return dto.RecreateRecovery{}, err
	}
	if err := s.verifyImageRecreate(ctx, c, j); err != nil {
		var p *imageDTO.OperationError
		if errors.As(err, &p) && p.Problem.Code == "update.target-changed" {
			recovery := dto.RecreateRecovery{RunID: j.RunID, Code: "update.target-changed"}
			if refusedReplacement(err) {
				recovery.Result = recreateResult(j)
			}
			return recovery, nil
		}
		return dto.RecreateRecovery{}, err
	}
	return dto.RecreateRecovery{RunID: j.RunID, Result: recreateResult(j)}, nil
}
func (s *ContainerService) recoverRecreate(ctx context.Context, c *client.Client, j *RecreateJournal) (dto.RecreateRecovery, error) {
	if j.Phase == "ambiguous" {
		return dto.RecreateRecovery{RunID: j.RunID, Code: "container.recreate-ambiguous"}, nil
	}
	old, err := recreateInspect(ctx, c, j.OldID)
	if err != nil {
		return dto.RecreateRecovery{}, err
	}
	replacement, err := recreateInspect(ctx, c, j.NewID)
	if err != nil {
		return dto.RecreateRecovery{}, err
	}
	// Without an observed create of our own, a foreign container that holds only
	// the reserved new name means our create never happened; compensation never
	// touches it. A foreign claim on the old or backup name stays ambiguous.
	foreignNewNameOnly := func(name string, observed *dockercontainer.InspectResponse) bool {
		return name == j.NewName && j.NewID == "" && j.NewName != j.OldName && j.NewName != j.BackupName &&
			(observed.Config == nil || observed.Config.Labels["io.docklet.run"] != j.RunID)
	}
	if j.NewID == "" && (j.Phase == "intent-create" || j.Phase == "created") {
		candidate, err := recreateInspect(ctx, c, j.NewName)
		if err != nil {
			return dto.RecreateRecovery{}, err
		}
		if candidate != nil && !foreignNewNameOnly(j.NewName, candidate) {
			created, parseErr := time.Parse(time.RFC3339Nano, candidate.Created)
			if candidate.Config == nil || candidate.Config.Labels["io.docklet.run"] != j.RunID || parseErr != nil || created.Before(j.UpdatedAt) {
				return s.ambiguousRecreate(ctx, j)
			}
			replacement = candidate
			j.NewID = candidate.ID
			// Preserve the phase: finding a candidate is evidence, never a create replay.
			if err := s.saveRecreate(ctx, j, j.Phase); err != nil {
				return dto.RecreateRecovery{}, err
			}
		}
	}
	// Missing IDs take precedence over forward/compensation state decisions.
	if old == nil && replacement == nil {
		return s.ambiguousRecreate(ctx, j)
	}
	// The original is expected to be gone only after removal began, or after an
	// AutoRemove original was stopped before the replacement started.
	autoRemoved := j.AutoRemove && (j.Phase == "started" || (j.Phase == "intent-start" && observedRecreateFrom(ctx) != nil))
	if old == nil && j.Phase != "intent-remove-old" && j.Phase != "done" && !autoRemoved {
		return s.ambiguousRecreate(ctx, j)
	}
	if old != nil && (old.ID != j.OldID || (strings.TrimPrefix(old.Name, "/") != j.OldName && strings.TrimPrefix(old.Name, "/") != j.BackupName)) {
		return s.ambiguousRecreate(ctx, j)
	}
	if replacement != nil && (replacement.ID != j.NewID || strings.TrimPrefix(replacement.Name, "/") != j.NewName || replacement.Config == nil || replacement.Config.Labels["io.docklet.run"] != j.RunID) {
		return s.ambiguousRecreate(ctx, j)
	}
	// Every reserved name belongs only to these exact IDs. A foreign claim is
	// ambiguous even when the expected replacement itself still exists, except
	// the new-name-only claim above.
	for _, name := range []string{j.OldName, j.BackupName, j.NewName} {
		observed, err := recreateInspect(ctx, c, name)
		if err != nil {
			return dto.RecreateRecovery{}, err
		}
		if observed != nil && observed.ID != j.OldID && observed.ID != j.NewID && !foreignNewNameOnly(name, observed) {
			return s.ambiguousRecreate(ctx, j)
		}
	}
	if strings.HasPrefix(j.Phase, "comp-") {
		return s.compensateRecreate(ctx, c, j, old, replacement)
	}
	if j.Phase == "rolled-back" {
		return dto.RecreateRecovery{RunID: j.RunID, Code: "container.recreate-recovered"}, nil
	}
	if replacement == nil {
		// A live observed update keeps the original until proof: a vanished
		// replacement compensates instead of finishing or holding.
		if deferredRecreateFrom(ctx) != nil && observedBeforeRemoval(j.Phase) && old != nil {
			return s.compensateRecreate(ctx, c, j, old, nil)
		}
		if j.NewID != "" {
			return s.ambiguousRecreate(ctx, j)
		}
		if j.Phase == "intent-rename" && old != nil && strings.TrimPrefix(old.Name, "/") == j.OldName {
			return s.recoveredRecreate(ctx, j)
		}
		return s.compensateRecreate(ctx, c, j, old, nil)
	}
	// Docker removed a stopped running AutoRemove original; the replacement is
	// the only copy and is kept. A running one is the update's result.
	if old == nil && j.Phase == "intent-start" {
		if replacement.State != nil && replacement.State.Running {
			return s.finishRecoveredRecreate(ctx, c, j, nil)
		}
		if err := s.saveRecreate(ctx, j, "done"); err != nil {
			return dto.RecreateRecovery{}, err
		}
		return dto.RecreateRecovery{RunID: j.RunID, Code: "update.deploy-failed"}, nil
	}
	// A live observed update never finishes here: it proves and observes the
	// replacement first, or compensates a replacement that is not running.
	if deferredRecreateFrom(ctx) != nil && observedBeforeRemoval(j.Phase) {
		if !j.WasRunning || (replacement.State != nil && replacement.State.Running) {
			return dto.RecreateRecovery{}, errObservedContinue
		}
		return s.compensateRecreate(ctx, c, j, old, replacement)
	}
	if !j.WasRunning {
		return s.finishRecoveredRecreate(ctx, c, j, old)
	}
	// After the observed start the replacement is kept as observed, even when a
	// host or daemon restart stopped it. Only intent-start needs a running proof.
	if j.Phase == "started" || j.Phase == "intent-remove-old" || j.Phase == "done" {
		return s.finishRecoveredRecreate(ctx, c, j, old)
	}
	if j.Phase == "intent-start" && replacement.State != nil && replacement.State.Running {
		return s.finishRecoveredRecreate(ctx, c, j, old)
	}
	return s.compensateRecreate(ctx, c, j, old, replacement)
}

func (s *ContainerService) PruneRecreateJournals(ctx context.Context) error {
	if s.operations == nil || s.operations.db == nil {
		return nil
	}
	return s.operations.db.WithContext(ctx).Where("phase IN ('done','rolled-back') AND updated_at<? AND run_id IN (SELECT run_id FROM runtime_receipts WHERE settled_at IS NOT NULL)", time.Now().UTC().Add(-7*24*time.Hour)).Delete(&RecreateJournal{}).Error
}

// Normal and startup success share the same expected-image and name proof.
// A moved tag leaves the observed replacement intact, with no slot owner advance.
func (s *ContainerService) verifyImageRecreate(ctx context.Context, c *client.Client, j *RecreateJournal) error {
	if j.ExpectedImageID == nil {
		return nil
	}
	if _, err := proveImageRecreate(ctx, c, j); err != nil {
		return err
	}
	return s.advancePreviousImage(ctx, j)
}
