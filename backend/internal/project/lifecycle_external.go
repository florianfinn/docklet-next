// Source: docklet-next/docs/design/stack-env-and-peers.md
// Revision: be6efa6e1470df78a90c7d485bc781be1206737a
// Retrieved: 2026-11-21
// License: Apache-2.0
// Deviations: Immutable lifecycle external dependency barriers; M34 #548. Files beside the stack inside the projects directory are hash-only inputs.

package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"go.getarcane.app/acfs"
)

// lifecyclePathWithin reports whether the cleaned path is base or lies below it.
func lifecyclePathWithin(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../") && !filepath.IsAbs(rel)
}

// lifecycleResolvesOutside reports whether an existing path, resolved as the OS
// opens it, lies outside the resolved directory dir.
func lifecycleResolvesOutside(dir, path string) bool {
	real, err := filepath.EvalSymlinks(path)
	return err == nil && !lifecyclePathWithin(dir, real)
}

// lifecycleResolvesInside reports whether an existing path resolves inside the
// resolved directory dir.
func lifecycleResolvesInside(dir, path string) bool {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(path)
	return err == nil && lifecyclePathWithin(realDir, real)
}

// lifecycleInputBudget bounds the bytes one lifecycle capture reads.
const lifecycleInputBudget = 4 << 20

// lifecycleOutsideInput hashes a file beside the stack directory, streamed and
// within limit. It resolves links as the OS (and so Compose) does and reads that
// resolved file inside root; only a path with nothing at it counts as absent.
func lifecycleOutsideInput(ctx context.Context, root, path string, limit int64) (life.ExternalInput, int64, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return life.ExternalInput{}, 0, lifecycleUnreadable("projects-directory", "")
	}
	real, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) && (lifecyclePathWithin(root, path) || lifecyclePathWithin(realRoot, path)) {
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			// An optional env file may be absent; an empty hash records that, so a
			// file that appears later reads as a change. Compose refuses a required one.
			return life.ExternalInput{Path: path}, 0, nil
		}
	}
	if err != nil || !lifecyclePathWithin(realRoot, real) {
		return life.ExternalInput{}, 0, outsideFailure("")
	}
	rel, _ := filepath.Rel(realRoot, real)
	reader, _, err := (acfs.Root{Path: realRoot}).OpenRead(ctx, "/"+filepath.ToSlash(rel), limit+1)
	if err != nil {
		return life.ExternalInput{}, 0, lifecycleUnreadable("beside-stack", filepath.ToSlash(rel))
	}
	defer func() { _ = reader.Close() }()
	hash := sha256.New()
	size, err := io.Copy(hash, reader)
	if err != nil {
		return life.ExternalInput{}, 0, lifecycleUnreadable("beside-stack", filepath.ToSlash(rel))
	}
	if size > limit {
		return life.ExternalInput{}, 0, lifecycleFailure("update.snapshot-unavailable")
	}
	return life.ExternalInput{Path: path, SHA256: hex.EncodeToString(hash.Sum(nil))}, size, nil
}

func lifecycleSavedRevision(snapshot *life.Snapshot) string {
	if len(snapshot.Outside) > 0 {
		return life.Hash([]any{snapshot.Files, snapshot.Model, snapshot.External, snapshot.Outside})
	}
	if len(snapshot.External) > 0 {
		return life.Hash([]any{snapshot.Files, snapshot.Model, snapshot.External})
	}
	return life.Hash([]any{snapshot.Files, snapshot.Model})
}
func lifecycleExternalEqual(a, b *life.Snapshot) bool {
	return slices.Equal(a.External, b.External) && slices.Equal(a.Outside, b.Outside)
}

// lifecycleSourceExternalEqual accepts a source read after a failed attempt:
// recorded inputs never move, while the beside-stack list follows the Compose
// file on disk, which is the saved or the intended one.
func lifecycleSourceExternalEqual(saved, intended, source *life.Snapshot) bool {
	return slices.Equal(saved.External, source.External) &&
		(slices.Equal(saved.Outside, source.Outside) || intended != nil && slices.Equal(intended.Outside, source.Outside))
}

func (s *ProjectService) checkLifecycleExternal(ctx context.Context, snapshots ...*life.Snapshot) error {
	for _, snapshot := range snapshots {
		if snapshot == nil || snapshot.Model == nil {
			return lifecycleFailure("update.target-changed")
		}
		root, err := s.GetProjectsDirectory(ctx)
		if err != nil {
			return lifecycleUnreadable("projects-directory", "")
		}
		// Beside-stack files are never restored, so their current bytes must still match.
		// A file Docklet cannot read is named; changed, missing or moved files are a change.
		for _, want := range snapshot.Outside {
			got, _, err := lifecycleOutsideInput(ctx, root, want.Path, lifecycleInputBudget)
			if lifecycleUnreadableProblem(err) {
				return err
			}
			if err != nil || got != want {
				return lifecycleFailure("update.target-changed")
			}
		}
		stack := projects.ModelStackRoot(snapshot.Model)
		input, err := projects.FreshComposeInputs(s.composeInputContext(ctx), root, stack, false)
		if err != nil {
			if len(snapshot.External) == 0 && (input == nil || input.State == "none") {
				continue
			}
			if input != nil && input.State == "invalid" {
				if unreadable := lifecycleRecordedUnreadable(root, stack, snapshot.External); unreadable != nil {
					return unreadable
				}
			}
			return lifecycleFailure("update.target-changed")
		}
		current := make([]life.ExternalInput, 0, len(input.External))
		for _, entry := range input.External {
			current = append(current, life.ExternalInput{Path: entry.Path, SHA256: entry.SHA256})
		}
		if !slices.Equal(current, snapshot.External) {
			return lifecycleFailure("update.target-changed")
		}
	}
	return nil
}

// lifecycleUnreadable is update.snapshot-unavailable naming the input it could not read.
func lifecycleUnreadable(kind, file string) error {
	problem := imageDTO.Failure("update.snapshot-unavailable", 409)
	problem.Problem.Unreadable = imageDTO.SafeUnreadable(problem.Problem.Code, &imageDTO.Unreadable{Kind: kind, File: file})
	return problem
}

// lifecycleLoadFailure is the refusal for a Compose load error. A file inside the
// projects directory Docklet may not read (an env_file) is named: inside the stack as
// an env file of this stack, stack-relative; beside it relative to the projects directory.
func lifecycleLoadFailure(root, stack string, err error) error {
	pathErr, ok := errors.AsType[*fs.PathError](err)
	if !ok || !errors.Is(pathErr.Err, fs.ErrPermission) {
		return lifecycleFailure("update.snapshot-unavailable")
	}
	if lifecyclePathWithin(stack, pathErr.Path) {
		rel, _ := filepath.Rel(stack, pathErr.Path)
		return lifecycleUnreadable("recorded-input", filepath.ToSlash(rel))
	}
	if lifecyclePathWithin(root, pathErr.Path) {
		rel, _ := filepath.Rel(root, pathErr.Path)
		return lifecycleUnreadable("beside-stack", filepath.ToSlash(rel))
	}
	return lifecycleFailure("update.snapshot-unavailable")
}

func lifecycleUnreadableProblem(err error) bool {
	problem, ok := errors.AsType[*imageDTO.OperationError](err)
	return ok && problem.Problem.Unreadable != nil
}

// lifecycleRecordedUnreadable names the first recorded --env-file that still exists
// inside the projects directory but cannot be opened or read. Missing inputs and
// inputs outside the projects directory stay a change, so it returns nil for them.
func lifecycleRecordedUnreadable(root, stack string, recorded []life.ExternalInput) error {
	for _, entry := range recorded {
		if !filepath.IsAbs(entry.Path) || !lifecyclePathWithin(root, entry.Path) {
			continue
		}
		file, err := os.Open(entry.Path)
		if err == nil {
			_, err = io.Copy(io.Discard, io.LimitReader(file, lifecycleInputBudget))
			_ = file.Close()
		}
		if err == nil || errors.Is(err, os.ErrNotExist) {
			continue
		}
		base := root
		if lifecyclePathWithin(stack, entry.Path) {
			base = stack
		}
		rel, _ := filepath.Rel(base, entry.Path)
		return lifecycleUnreadable("recorded-input", filepath.ToSlash(rel))
	}
	return nil
}

func (s *ProjectService) checkIntentExternal(ctx context.Context, id, registration string, intent *dto.LifecycleIntent) error {
	if intent == nil {
		return nil
	}
	if intent.Request.PointID != "" {
		_, saved, err := s.lifecycleStore().Point(ctx, intent.Request.PointID)
		if err == nil {
			return s.checkLifecycleExternal(ctx, saved)
		}
	} else {
		saved, _, err := s.lifecycleStore().Baseline(ctx, &life.Snapshot{TargetID: id, TargetIdentity: intent.TargetIdentity, RegistrationID: registration})
		if err == nil {
			return s.checkLifecycleExternal(ctx, saved)
		}
	}
	return nil
}
